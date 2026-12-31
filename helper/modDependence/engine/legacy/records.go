package legacy

// 文件职责：恢复旧会话改变的安装登记、组件元数据及共享引用。
// 使用：与旧文件恢复和迁移标记一起提交；边界：只处理清单明确覆盖的目标和当前主包引用。

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/modownership"
	em "DysonSphereBox/model/environment"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// restoreRecords 职责：按精确目标撤销本次写入的登记，再恢复涉及的组件和主包关系；使用：已预检文件后；边界：不全表清理孤立组件。
func restoreRecords(tx *gorm.DB, row installed.ModInstalledPackage, m manifest, plan recoveryPlan) error {
	if err := checkAmbiguousRows(tx, row, m, plan); err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(plan.targets)) {
		item := plan.targets[key]
		if item.config || len(item.steps) == 0 {
			continue
		}
		if err := restoreTargetRows(tx, row, m, plan.root, item); err != nil {
			return err
		}
	}
	if err := guardLocalRows(tx, plan); err != nil {
		return err
	}
	return restoreComponents(tx, row, m)
}

// checkAmbiguousRows 职责：查找旧记录中没有文件证据的归属；使用：每包恢复前；边界：清单外已经稳定的旧记录原样保留。
func checkAmbiguousRows(tx *gorm.DB, row installed.ModInstalledPackage, m manifest, plan recoveryPlan) error {
	var files []installed.ModInstalledFile
	if err := tx.Where("package_key = ?", row.PackageKey).Find(&files).Error; err != nil {
		return err
	}
	for _, file := range files {
		if plan.targets[paths.NormalizeForCompare(file.TargetPath)] != nil || slices.Contains(m.ReusedComponents, file.ComponentKey) {
			continue
		}
		// 已提交版本的登记不在本次撤销范围，缺少时间时也不把它当作新文件。
		if m.PreviousPackage != nil && (m.StartedAt.IsZero() || file.CreatedAt.Before(m.StartedAt)) {
			continue
		}
		return fmt.Errorf("旧包文件登记缺少对应的写入证据：%s", file.TargetPath)
	}
	return nil
}

// restoreTargetRows 职责：恢复同一物理目标的旧归属且拒绝未登记重叠；使用：本次直接改写的受管路径；边界：原文件记录不授予磁盘写入。
func restoreTargetRows(tx *gorm.DB, row installed.ModInstalledPackage, m manifest, root string, item *targetEvidence) error {
	previous := make(map[string]installed.ModInstalledFile)
	// 同一目标可能在一次会话中多次复制，旧归属只采纳首次出现的会话前记录。
	for _, step := range item.steps {
		for _, old := range step.PreviousRecords {
			if old.PackageKey == row.PackageKey && (m.PreviousPackage == nil || !m.StartedAt.IsZero() && !old.CreatedAt.Before(m.StartedAt)) {
				continue
			}
			if old.PackageKey == "" || !paths.Equal(old.TargetPath, item.path) {
				return fmt.Errorf("旧文件归属快照不匹配：%s", item.path)
			}
			if _, err := checkedTarget(root, old.TargetPath, old.RelativePath); err != nil {
				return err
			}
			if old.PackageKey != row.PackageKey {
				var owner installed.ModInstalledPackage
				if err := tx.Select("install_state").Where("package_key = ?", old.PackageKey).Take(&owner).Error; err != nil {
					return err
				}
				if owner.InstallState != "" && owner.InstallState != "installed" {
					return fmt.Errorf("旧文件归属的另一个包尚未稳定：%s", old.PackageKey)
				}
			}
			if first, ok := previous[old.PackageKey]; ok {
				if first.ComponentKey != old.ComponentKey || !strings.EqualFold(first.Sha256, old.Sha256) {
					return fmt.Errorf("旧文件归属快照不一致：%s", item.path)
				}
				continue
			}
			old.ID = 0
			previous[old.PackageKey] = old
		}
	}

	var current []installed.ModInstalledFile
	if err := tx.Where("lower(target_path) IN ?", paths.ValuesForQuery(item.path)).Find(&current).Error; err != nil {
		return err
	}
	for _, file := range current {
		old, known := previous[file.PackageKey]
		if known && file.ComponentKey == old.ComponentKey && strings.EqualFold(file.Sha256, old.Sha256) &&
			(m.StartedAt.IsZero() || file.CreatedAt.Before(m.StartedAt)) {
			delete(previous, file.PackageKey)
			continue
		}
		if file.PackageKey == row.PackageKey && slices.ContainsFunc(item.steps, func(step fileEvidence) bool {
			return step.ComponentKey == file.ComponentKey && strings.EqualFold(step.Sha256, file.Sha256) &&
				(!step.PendingWrite || step.WrittenID != "") &&
				(m.StartedAt.IsZero() || !file.CreatedAt.Before(m.StartedAt))
		}) {
			if err := tx.Delete(&file).Error; err != nil {
				return err
			}
			continue
		}
		// 匹配原始数据库证据的旧版本登记只由旧主包提交事务迁移。
		if item.removed && matchesRemoved(m, file) {
			continue
		}
		return fmt.Errorf("旧文件目标已被另一记录占用：%s", item.path)
	}
	for _, key := range slices.Sorted(maps.Keys(previous)) {
		old := previous[key]
		if err := tx.Create(&old).Error; err != nil {
			return err
		}
	}
	return nil
}

// matchesRemoved 职责：核对未提交的旧版本记录；使用：保留仍被旧版本引用的登记；边界：比较组件、所有者、目标和摘要。
func matchesRemoved(m manifest, row installed.ModInstalledFile) bool {
	return slices.ContainsFunc(m.RemovedVersionFiles, func(old fileEvidence) bool {
		return old.PackageKey == row.PackageKey && old.ComponentKey == row.ComponentKey &&
			paths.Equal(old.TargetPath, row.TargetPath) && strings.EqualFold(old.BeforeSHA256, row.Sha256)
	})
}

// guardLocalRows 职责：禁止旧包覆盖当前由本机资源使用的路径；使用：实际有磁盘逆操作时；边界：已暂停的本机包由来源备份恢复阶段另行处理。
func guardLocalRows(tx *gorm.DB, plan recoveryPlan) error {
	if len(plan.writes) == 0 {
		return nil
	}
	status, err := modownership.ReadStatus(tx)
	if err != nil {
		return err
	}
	for _, file := range plan.writes {
		var rows []em.EnvSyncedFile
		if err := tx.Where("kind = ? AND lower(target_path) IN ?", "mod", paths.ValuesForQuery(file.path)).Find(&rows).Error; err != nil {
			return err
		}
		for _, local := range rows {
			paused, _ := status.LocalState(local.ItemID)
			if !paused {
				return fmt.Errorf("旧恢复路径仍由本机资源管理：%s", file.path)
			}
		}
	}
	return nil
}

// restoreComponents 职责：还原旧主包组件引用、历史组件字段和受影响的孤立组件；使用：单包事务；边界：其他包的引用不删除。
func restoreComponents(tx *gorm.DB, row installed.ModInstalledPackage, m manifest) error {
	touched := map[string]bool{}
	for _, key := range m.InstalledComponents {
		if strings.TrimSpace(key) == "" {
			return errors.New("旧安装组件缺少标识")
		}
		touched[key] = true
	}
	for _, key := range m.ReusedComponents {
		if strings.TrimSpace(key) == "" {
			return errors.New("旧复用组件缺少标识")
		}
		touched[key] = true
	}
	for _, file := range m.InstalledFiles {
		touched[file.ComponentKey] = true
	}

	oldKeys := map[string]bool{}
	for _, old := range m.PreviousComponents {
		if !touched[old.ComponentKey] || oldKeys[old.ComponentKey] || (!m.StartedAt.IsZero() && old.UpdatedAt.After(m.StartedAt)) {
			return fmt.Errorf("旧组件快照归属或时间无效：%s", old.ComponentKey)
		}
		oldKeys[old.ComponentKey] = true
		old.ID = 0
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "component_key"}}, UpdateAll: true}).Create(&old).Error; err != nil {
			return err
		}
	}
	for _, key := range m.PreviousPackageComponents {
		if key == "" || m.PreviousPackage == nil {
			return errors.New("旧主包组件关联缺少稳定快照")
		}
		relation := installed.ModInstalledPackageComponent{PackageKey: row.PackageKey, ComponentKey: key}
		if err := tx.Where("package_key = ? AND component_key = ?", row.PackageKey, key).FirstOrCreate(&relation).Error; err != nil {
			return err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(touched)) {
		if slices.Contains(m.PreviousPackageComponents, key) {
			continue
		}
		if err := tx.Where("package_key = ? AND component_key = ?", row.PackageKey, key).Delete(&installed.ModInstalledPackageComponent{}).Error; err != nil {
			return err
		}
		if oldKeys[key] || slices.Contains(m.ReusedComponents, key) {
			continue
		}
		if err := removeUnreferenced(tx, row.PackageKey, key); err != nil {
			return err
		}
	}
	return nil
}

// removeUnreferenced 职责：仅删除本次新增且不再被引用的组件；使用：解除旧会话关系之后；边界：共享、旧文件登记或稳定主包都可保有组件。
func removeUnreferenced(tx *gorm.DB, current, key string) error {
	for _, query := range []struct {
		model  any
		filter string
		args   []any
	}{
		{&installed.ModInstalledPackageComponent{}, "component_key = ?", []any{key}},
		{&installed.ModInstalledFile{}, "component_key = ? OR (component_key = '' AND package_key = ?)", []any{key, key}},
		{&installed.ModInstalledPackage{}, "package_key = ? AND package_key <> ? AND (install_state IS NULL OR install_state = '' OR install_state = 'installed')", []any{key, current}},
	} {
		var count int64
		if err := tx.Model(query.model).Where(query.filter, query.args...).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return nil
		}
	}
	return tx.Where("component_key = ?", key).Delete(&installed.ModInstalledComponent{}).Error
}
