package repair

// 文件职责：验证历史裸露文件的唯一稳定归属并更新其登记。
// 使用：受控移动的同一事务；边界：其它包、本机资源和错误状态都不能授权移动。

import (
	"errors"

	"DysonSphereBox/helper/modDependence/engine/paths"
	legacyPlan "DysonSphereBox/helper/modDependence/installer/migration/legacy/plan"
	"DysonSphereBox/helper/modDependence/modownership"
	em "DysonSphereBox/model/environment"
	modDependenceModel "DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// availableForRepair 职责：检查独占归属与暂停状态；使用：物理迁移前；边界：共享路径、未完成主包及已有目标只保留现场。
func availableForRepair(tx *gorm.DB, item legacyPlan.ScopedFileRepairPlan) (bool, error) {
	status, err := modownership.ReadStatus(tx)
	if err != nil {
		return false, err
	}
	if status.PausedPackage(item.Record.PackageKey) || status.PausedPackage(item.Record.ComponentKey) {
		return false, nil
	}
	var pkg modDependenceModel.ModInstalledPackage
	err = tx.Where("package_key = ?", item.Record.PackageKey).Take(&pkg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if pkg.InstallState != "" && pkg.InstallState != "installed" {
		return false, nil
	}
	targets := append(paths.ValuesForQuery(item.CurrentPath), paths.ValuesForQuery(item.NextPath)...)
	var registry []modDependenceModel.ModInstalledFile
	if err := tx.Where("lower(target_path) IN ?", targets).Find(&registry).Error; err != nil {
		return false, err
	}
	if len(registry) != 1 || registry[0].ID != item.Record.ID || registry[0].Sha256 != item.Record.Sha256 ||
		registry[0].PackageKey != item.Record.PackageKey || registry[0].ComponentKey != item.Record.ComponentKey {
		return false, nil
	}
	var local int64
	err = tx.Model(&em.EnvSyncedFile{}).Where("kind = ? AND lower(target_path) IN ?", "mod", targets).Count(&local).Error
	return local == 0, err
}

// updateFileRecordPath 职责：原子登记同一文件的新相对和绝对路径；使用：磁盘移动成功后；边界：对象原登记变化时要求回滚。
func updateFileRecordPath(tx *gorm.DB, item legacyPlan.ScopedFileRepairPlan) error {
	result := tx.Model(&modDependenceModel.ModInstalledFile{}).
		Where("id = ? AND package_key = ? AND target_path = ? AND sha256 = ?", item.Record.ID, item.Record.PackageKey, item.Record.TargetPath, item.Record.Sha256).
		Updates(map[string]any{"target_path": item.NextPath, "relative_path": item.NextRelativePath})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("历史模组文件登记已变化")
	}
	return nil
}
