package registry

// 文件职责：在调用方提供的事务内提交已经计算好的安装登记差异。
// 使用：归属层完成文件变更后调用安装或卸载计划的 Save。
// 边界：不访问全局数据库、不执行磁盘操作、不发进度或日志。

import (
	"fmt"
	"slices"

	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// changes 职责：保存按模型划分的稳定登记差异；使用：计划提交；边界：删除范围仅含本次受影响的记录。
type changes struct {
	// removePackages 保存被替换或卸载的根包键。
	removePackages []string
	// removeComponents 保存被替换或失去最后引用的组件键。
	removeComponents []string
	// removeLinks 保存已不需要的关联行 ID。
	removeLinks []uint
	// removeFiles 保存退役或被覆盖的文件登记 ID。
	removeFiles []uint
	// packages 保存新建或刷新后的稳定根包记录。
	packages []installed.ModInstalledPackage
	// components 保存新建或刷新的组件记录。
	components []installed.ModInstalledComponent
	// recoveredComponents 保存只需补齐直接依赖清单的组件，不改变安装时序。
	recoveredComponents []installed.ModInstalledComponent
	// links 保存新增引用。
	links []installed.ModInstalledPackageComponent
	// files 保存已确认写入或转移归属的文件行，已有行保留 ID。
	files []installed.ModInstalledFile
}

// save 职责：按固定顺序持久化差异；使用：计划 Save；边界：中途失败由调用方回滚事务。
func (c changes) save(tx *gorm.DB) error {
	if tx == nil {
		return fmt.Errorf("安装登记需要事务句柄")
	}
	if err := deleteRows(tx, "id", c.removeFiles, &installed.ModInstalledFile{}); err != nil {
		return err
	}
	if err := deleteRows(tx, "id", c.removeLinks, &installed.ModInstalledPackageComponent{}); err != nil {
		return err
	}
	if err := deleteRows(tx, "component_key", c.removeComponents, &installed.ModInstalledComponent{}); err != nil {
		return err
	}
	if err := deleteRows(tx, "package_key", c.removePackages, &installed.ModInstalledPackage{}); err != nil {
		return err
	}
	packageWriter := tx.Omit("InstallStage", "InstallStatus", "InstallProgress", "ErrorMessage", "CurrentSpeed")
	if err := upsertRows(packageWriter, "package_key", c.packages); err != nil {
		return err
	}
	if err := upsertRows(tx, "component_key", c.components); err != nil {
		return err
	}
	for _, row := range c.recoveredComponents {
		result := tx.Model(&installed.ModInstalledComponent{}).
			Where("id = ? AND component_key = ?", row.ID, row.ComponentKey).UpdateColumn("raw", row.Raw)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("待补齐依赖清单的组件登记已变化：%s", row.ComponentKey)
		}
	}
	if len(c.links) > 0 {
		if err := tx.CreateInBatches(&c.links, 100).Error; err != nil {
			return err
		}
	}
	return upsertRows(tx, "id", c.files)
}

// deleteRows 职责：按已提取键分批删除；使用：计划提交；边界：空集合不发送删除。
func deleteRows[T uint | string](tx *gorm.DB, column string, keys []T, model interface{}) error {
	for batch := range slices.Chunk(keys, 200) {
		if err := tx.Where(column+" IN ?", batch).Delete(model).Error; err != nil {
			return err
		}
	}
	return nil
}

// upsertRows 职责：分批保存同种登记；使用：计划提交；边界：没有记录时不发送 SQL。
func upsertRows[T any](tx *gorm.DB, key string, rows []T) error {
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: key}}, UpdateAll: true}).
		CreateInBatches(&rows, 30).Error
}
