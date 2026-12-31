package legacy

// 文件职责：隔离格式损坏且证据表明没有实际写入的旧安装会话。
// 使用：恢复旧进度与冲突记录时；边界：原始记录随失败任务原子归档，不读取或删除任何实体文件。

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/modownership"
	em "DysonSphereBox/model/environment"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// errInvalidContinuation 职责：标记不可继续的旧冲突；使用：允许调用方核实能否隔离；边界：数据库和暂态磁盘错误不属于此类。
var errInvalidContinuation = errors.New("旧安装冲突证据无效")

// 职责：说明旧冲突已安全收束；使用：失败任务和原始记录归档；边界：只有已验证回滚或无写入时采用。
const archivedProgressMessage = "旧安装进度或冲突无法继续，原始记录已保留，可重新发起安装"

// noWriteManifest 职责：确认旧清单只有计划或进度信息；使用：隔离前调用；边界：语法损坏、未知字段或任何非空事务证据都需要人工核验。
func noWriteManifest(raw datatypes.JSON) bool {
	fields, err := manifestFields(raw)
	if err != nil {
		return false
	}
	for key, value := range fields {
		switch key {
		case "conflict", "decisions", "confirmedfiles", "forcerootreinstall", "startedat", "plannedcomponents", "resolveddependencies", "plannedtargetdirs", "cleanedat", "legacyfilesrestoredat", "legacyprogressarchivedat":
			continue
		case "installedcomponents", "reusedcomponents", "installedfiles", "untrackedfiles", "removedversionfiles", "versionreplacements", "previouscomponents", "previouspackagecomponents":
			var list []json.RawMessage
			if err := json.Unmarshal(value, &list); err != nil || len(list) != 0 {
				return false
			}
		case "previouspackage":
			if !bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// isolateProgress 职责：归档原记录并释放未写入的旧安装占位；使用：清单或冲突格式损坏后；边界：登记与备份的交叉证据优先，整个动作随事务提交或撤销。
func isolateProgress(db *gorm.DB, row installed.ModInstalledPackage, cause error) error {
	if !noWriteManifest(row.InstallManifest) {
		return cause
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := checkUnownedComponents(tx, row.PackageKey); err != nil {
			return err
		}
		if err := archiveProgress(tx, row); err != nil {
			return err
		}
		intent, snapshot := archivedProgress(row)
		return finishMigration(tx, row, manifest{}, intent, snapshot)
	})
	if err != nil {
		return errors.Join(cause, err)
	}
	return nil
}

// archiveProgress 职责：按原始字节保存旧记录；使用：与释放会话或恢复阶段标记同事务；边界：损坏 JSON 不参与再序列化。
func archiveProgress(tx *gorm.DB, row installed.ModInstalledPackage) error {
	copy := row
	copy.Raw, copy.InstallManifest, copy.Tags, copy.GameVersions = nil, nil, nil, nil
	evidence, err := json.Marshal(struct {
		Record                        installed.ModInstalledPackage
		Raw, Manifest, Tags, Versions []byte
	}{copy, row.Raw, row.InstallManifest, row.Tags, row.GameVersions})
	if err != nil {
		return err
	}
	return tx.Create(&em.EnvOperation{
		Operation: "legacy_mod_install_archive", Kind: "mod", Status: "archived",
		ItemID: row.PackageKey, Message: archivedProgressMessage, DetailJSON: datatypes.JSON(evidence),
	}).Error
}

// archivedProgress 职责：构造可重新开始的失败快照；使用：旧冲突无法继续且已经过恢复核验；边界：不复制原始冲突或覆盖决定。
func archivedProgress(row installed.ModInstalledPackage) (task.Intent, contract.InstallProgressSnapshot) {
	intent := task.Intent{Pack: api.RemoteModPackageDTO{Key: row.PackageKey}}
	snapshot := contract.InstallProgressSnapshot{
		PackageKey: row.PackageKey, Stage: "failed", State: "failed", Status: archivedProgressMessage, Message: archivedProgressMessage,
		ErrorMessage: archivedProgressMessage, Percent: min(max(row.InstallProgress, 0), 100), UpdatedAt: row.UpdatedAt,
	}
	return intent, snapshot
}

// checkUnownedComponents 职责：确认进度主包的键没有安装组件登记；使用：离线迁移和坏进度归档事务；边界：同时检查其它包对同键组件的引用和文件，主包侧及来源日志由 finishMigration 核查。
func checkUnownedComponents(tx *gorm.DB, key string) error {
	for _, table := range []any{&installed.ModInstalledComponent{}, &installed.ModInstalledPackageComponent{}, &installed.ModInstalledFile{}} {
		var count int64
		if err := tx.Model(table).Where("component_key = ?", key).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errors.New("旧主包仍有组件归属记录")
		}
	}
	return nil
}

// UnresolvedOwnership 职责：收集仍待恢复的旧会话身份和目标；使用：逐条筛选来源日志；边界：不读取文件，不从损坏日志推断安全写入范围。
func UnresolvedOwnership(db *gorm.DB) (modownership.RecoveryProtection, error) {
	var scope modownership.RecoveryProtection
	if db == nil {
		return scope, errors.New("模组数据库尚未就绪")
	}
	var rows []installed.ModInstalledPackage
	if err := db.Select("package_key", "install_manifest").Where("install_state IN ?", oldStates).Find(&rows).Error; err != nil {
		return scope, err
	}
	for _, row := range rows {
		scope.PackageKeys = append(scope.PackageKeys, row.PackageKey)
		m, err := readManifest(row.InstallManifest)
		if err != nil || strings.TrimSpace(row.PackageKey) == "" {
			scope.UnknownWrites = true
			continue
		}
		scope.PackageKeys = append(scope.PackageKeys, m.InstalledComponents...)
		scope.PackageKeys = append(scope.PackageKeys, m.ReusedComponents...)
		scope.PackageKeys = append(scope.PackageKeys, m.PreviousPackageComponents...)
		for _, pair := range m.VersionReplacements {
			scope.PackageKeys = append(scope.PackageKeys, pair.OldComponentKey, pair.NewComponentKey)
		}
		for _, files := range [][]fileEvidence{m.InstalledFiles, m.UntrackedFiles, m.RemovedVersionFiles} {
			for _, f := range files {
				scope.PackageKeys = append(scope.PackageKeys, f.PackageKey, f.ComponentKey)
				addProtectedPath(&scope, f.TargetPath)
				if f.BackupPath != "" {
					addProtectedPath(&scope, f.BackupPath)
				}
				for _, old := range f.PreviousRecords {
					scope.PackageKeys = append(scope.PackageKeys, old.PackageKey, old.ComponentKey)
					addProtectedPath(&scope, old.TargetPath)
				}
			}
		}
	}
	if len(rows) > 0 {
		// 遗留登记可能比旧清单多一条写入，现存文件位置仍应受保护。
		oldKeys := db.Model(&installed.ModInstalledPackage{}).Select("package_key").Where("install_state IN ?", oldStates)
		linked := db.Model(&installed.ModInstalledPackageComponent{}).Select("component_key").Where("package_key IN (?)", oldKeys)
		var files []installed.ModInstalledFile
		if err := db.Select("component_key", "target_path").Where("package_key IN (?) OR component_key IN (?)", oldKeys, linked).Find(&files).Error; err != nil {
			return scope, err
		}
		for _, file := range files {
			scope.PackageKeys = append(scope.PackageKeys, file.ComponentKey)
			addProtectedPath(&scope, file.TargetPath)
		}
	}
	return scope, nil
}

// addProtectedPath 职责：登记可核对的旧路径；使用：补齐来源恢复保护；边界：缺失或非规范路径不作为独立范围的凭据。
func addProtectedPath(scope *modownership.RecoveryProtection, path string) {
	if _, err := declaredConflictRoot(contract.InstallConflictDTO{TargetPath: path}); err != nil {
		scope.UnknownWrites = true
		return
	}
	scope.Paths = append(scope.Paths, path)
}

// unresolvedWrites 职责：登记无法恢复的较新旧会话占用范围；使用：逐包逆序恢复；边界：只用明确的目标路径和组件标识，不从路径前缀推断归属。
type unresolvedWrites struct {
	// targets 职责：保护已知文件目标；使用：拦截后续重叠记录；边界：值是用于反馈的记录编号。
	targets map[string]uint
	// components 职责：保护已知共享组件；使用：拦截组件登记回滚；边界：旧会话未写入的计划组件不参与。
	components map[string]uint
}

// inspect 职责：读取或登记旧清单中的写入范围；使用：恢复前检查较新失败项，恢复失败后记录本项；边界：不读取文件或删除数据。
func (scope unresolvedWrites) inspect(m manifest, recordID uint) error {
	for _, files := range [][]fileEvidence{m.InstalledFiles, m.UntrackedFiles, m.RemovedVersionFiles} {
		for _, file := range files {
			if !filepath.IsAbs(file.TargetPath) {
				continue
			}
			key := paths.NormalizeForCompare(file.TargetPath)
			if recordID != 0 {
				if scope.targets[key] == 0 {
					scope.targets[key] = recordID
				}
			} else if earlier := scope.targets[key]; earlier != 0 {
				return fmt.Errorf("文件目标 %s 与待恢复的较新记录 %d 交叉", file.TargetPath, earlier)
			}
		}
	}
	for _, key := range m.InstalledComponents {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if recordID != 0 {
			if scope.components[key] == 0 {
				scope.components[key] = recordID
			}
		} else if earlier := scope.components[key]; earlier != 0 {
			return fmt.Errorf("组件 %s 与待恢复的较新记录 %d 交叉", key, earlier)
		}
	}
	return nil
}

// sessionHasOwnership 职责：核对单个旧会话的来源切换证据；使用：框架写入暂缓时；边界：无法读取日志时不授权旧会话修改游戏。
func sessionHasOwnership(db *gorm.DB, key string) (bool, error) {
	status, err := modownership.ReadStatus(db)
	if err != nil {
		return false, err
	}
	return status.HasPackage(key), nil
}
