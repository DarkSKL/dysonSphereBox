package environment

// 文件职责：衔接市场导入与环境操作记录、索引发布和失败撤回。
// 使用：市场服务在既有写入许可下调用。
// 边界：保持原索引事务与发布先后顺序，回滚由原流程负责。

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"DysonSphereBox/constant/logging"
	"DysonSphereBox/core/diagnostics"
	environmentHelper "DysonSphereBox/helper/environment"

	"gorm.io/gorm"
)

// RecordMarketImport 职责：记录市场排他发布并校验资源可被环境服务读取；使用：市场事务传入已预检的发布回调。
// 边界：发布者负责文件所有权和失败回滚；只记录类型和数量，不记录正文或临时路径。
func RecordMarketImport(service *EnvironmentManagerService, kind string, inline bool, message string, publish func() error) (EnvironmentOperationResult, error) {
	if kind == "mod" && !service.modImportLocked {
		return EnvironmentOperationResult{}, fmt.Errorf("市场模组导入未持有写入锁")
	}
	operation := "import"
	if inline {
		operation = "quick_import"
	}
	return service.runRecordedEnvironmentOperation(operation, kind, "", map[string]interface{}{"source": "market"}, func() (EnvironmentOperationResult, error) {
		if err := publish(); err != nil {
			return EnvironmentOperationResult{}, err
		}
		result := EnvironmentOperationResult{Message: message}
		var err error
		switch kind {
		case "mod":
			result.Mods, err = service.ListMods("")
		case "blueprint":
			_, err = service.ListBlueprints("", "")
		case "save":
			result.Saves, err = service.ListSaves("")
		}
		return result, err
	})
}

// IndexMarketImport 职责：登记本次资源并完成市场索引发布；使用：市场已在事务外复核目标后。
// 边界：有环境索引的类型只登记本次目标，发布失败回滚 SQLite；发布回调只写文件，不得访问数据库。
func IndexMarketImport(service *EnvironmentManagerService, kind, target string, result EnvironmentOperationResult, publish func() error) error {
	name := filepath.Base(target)
	switch kind {
	case "mod":
		return service.upsertScannedModItemsWithPublish(result.Mods, []environmentHelper.ImportedModDirectory{{Name: name, Created: true}}, publish)
	case "save":
		for _, item := range result.Saves {
			if strings.EqualFold(item.RelativePath, name) {
				return service.indexSavesInRoot([]EnvironmentSaveItem{item}, filepath.Dir(target), publish)
			}
		}
		return fmt.Errorf("无法确认导入的存档，已停止写入索引: %s", name)
	default:
		return publish()
	}
}

// writeEnvironmentIndex 职责：协调环境索引与文件发布；使用：存档和模组索引；边界：市场发布回调不读库，普通索引继续使用 GORM 事务。
// 逻辑流：保留同一连接 => 写索引 => 发布市场文件 => 提交；失败时在归还连接前显式回滚。
func (*EnvironmentManagerService) writeEnvironmentIndex(db *gorm.DB, write func(*gorm.DB) error, publish func() error) error {
	if db == nil {
		return fmt.Errorf("database is not initialized")
	}
	if publish == nil {
		return db.Transaction(write)
	}
	return db.Connection(func(conn *gorm.DB) (err error) {
		tx := conn.Session(&gorm.Session{SkipDefaultTransaction: true})
		if err := tx.Exec("BEGIN").Error; err != nil {
			return err
		}
		committed := false
		defer func() {
			if !committed {
				// SQLite 拒绝 COMMIT 后可能仍保留活动事务，必须用同一连接回滚。
				err = errors.Join(err, tx.Exec("ROLLBACK").Error)
			}
		}()
		if err := write(tx); err != nil {
			return err
		}
		if err := publish(); err != nil {
			return err
		}
		if err := tx.Exec("COMMIT").Error; err != nil {
			return err
		}
		committed = true
		return nil
	})
}

// RecordMarketImportRollback 职责：在市场撤回已发布的资源后同步环境操作结果；使用：市场索引未提交且外层已尝试回滚。
// 边界：只更新本次操作记录，记录失败不遮盖导入或回滚错误。
func RecordMarketImportRollback(service *EnvironmentManagerService, operationID uint, cause, restoreErr error) error {
	message := "市场导入失败，已撤回本次写入"
	if restoreErr != nil {
		message = "市场导入失败，未能完整回滚"
	}
	err := service.finishEnvironmentOperation(operationID, envOperationStatusFailed, message, operationDetailPayload{
		Plan:    map[string]interface{}{"source": "market"},
		Failure: map[string]interface{}{"message": cause.Error()},
	})
	if err != nil {
		diagnostics.Default.Record(logging.Entry{
			Action: message, Level: logging.Error, Source: "backend.environment",
			Namespace: "environment.resource.import", Handler: logging.System, OperationID: fmt.Sprintf("environment-%d", operationID),
			Data: map[string]interface{}{"error": cause.Error(), "recordError": err.Error()},
		})
	}
	return err
}
