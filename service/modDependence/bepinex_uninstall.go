package modDependence

// 文件职责：编排当前游戏根的框架卸载及安装记录清理。
// 使用：BepInExService.Uninstall 取得共享写锁后调用。
// 边界：只有根路径证据支持的记录参与删除，别的根和未归属记录保留。

import (
	"fmt"
	"path/filepath"
	"slices"

	"DysonSphereBox/core"
	envHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/bepinex/contract"
	"DysonSphereBox/helper/modDependence/bepinex/mutation"
	"DysonSphereBox/helper/modDependence/bepinex/uninstall"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/task"
	environment "DysonSphereBox/model/environment"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// frameworkDeleteBatch 职责：保守限制按根卸载单次 SQLite 绑定参数；使用：文件、组件与资源记录清理；边界：各批仍在一笔事务内执行。
const frameworkDeleteBatch = 400

// frameworkRecords 职责：携带本根已证实可以清理的记录；使用：状态提示和卸载事务共用；边界：只包含数据库登记，无磁盘路径操作。
type frameworkRecords struct {
	files, synced        []uint
	packages, components []string
	localItems, tasks    []string
}

// any 职责：报告是否存在由本根证明归属的残留登记；使用：状态提示和清理结果；边界：待删除组件从属于当前包或文件。
func (records frameworkRecords) any() bool {
	return len(records.files)+len(records.synced)+len(records.packages)+len(records.tasks) != 0
}

// uninstallFrameworkAt 职责：对已确认的固定游戏目录卸载或只清理登记；使用：持任务写锁调用；边界：切换备份经前置保护保留，来源恢复由原启停入口处理。
func (service *BepInExService) uninstallFrameworkAt(gameDir string, recordsOnly bool) (*contract.BepInExUninstallResult, error) {
	root := filepath.Join(gameDir, "BepInEx")
	db := core.GLOBAL.DB
	var changed bool
	apply := func(tx *gorm.DB) error {
		records, err := service.planFrameworkRecords(tx, root)
		if err != nil {
			return err
		}
		changed = records.any()
		return service.clearFrameworkRecords(tx, records)
	}
	var result *contract.BepInExUninstallResult
	var err error
	if recordsOnly {
		result, err = uninstall.ClearMissingRecords(db, gameDir, apply)
	} else {
		result, err = uninstall.UninstallBepInEx(db, gameDir, apply)
	}
	if result != nil && result.Skipped && changed {
		result.Skipped = false
		result.Message = "已清理当前游戏目录的 BepInEx 残留登记"
	}
	return result, err
}

// canClearMissingFrameworkRecords 职责：在只读事务内确认当前根确有可清理登记；使用：GetStatus；边界：任何不确定条件均隐藏入口，状态查询仍可返回基础检测结果。
func (service *BepInExService) canClearMissingFrameworkRecords(gameDir string) bool {
	db := core.GLOBAL.DB
	if db == nil {
		return false
	}
	var present bool
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := uninstall.CheckMissingRecords(tx, gameDir); err != nil {
			return err
		}
		records, err := service.planFrameworkRecords(tx, filepath.Join(gameDir, "BepInEx"))
		if err != nil || !records.any() {
			return err
		}
		present = true
		return uninstall.CheckMissingRecords(tx, gameDir)
	})
	return err == nil && present && mutation.CheckCurrentGame(gameDir) == nil
}

// planFrameworkRecords 职责：汇总本根可释放的安装、同步与任务登记；使用：清理预览及提交；边界：不修改持久状态。
func (service *BepInExService) planFrameworkRecords(tx *gorm.DB, root string) (frameworkRecords, error) {
	var records frameworkRecords
	if err := service.collectInstalledForRoot(tx, root, &records); err != nil {
		return records, err
	}
	if err := service.collectSyncedForRoot(tx, root, &records); err != nil {
		return records, err
	}
	var err error
	records.tasks, err = task.KeysForRoot(tx, root)
	return records, err
}

// collectInstalledForRoot 职责：筛选当前根的安装文件与归属已证实的包；使用：框架登记计划；边界：文件与已证实的承载包根冲突时中止，其他根及无证据记录保留。
func (service *BepInExService) collectInstalledForRoot(tx *gorm.DB, root string, plan *frameworkRecords) error {
	var packageRows []installed.ModInstalledPackage
	if err := tx.Select("package_key", "install_manifest").Find(&packageRows).Error; err != nil {
		return err
	}
	roots := make(map[string]string, len(packageRows))
	invalidReceipts := make(map[string]error)
	packages := make(map[string]bool)
	for _, row := range packageRows {
		recorded, err := domain.InstalledRoot(row.InstallManifest)
		if err != nil {
			invalidReceipts[row.PackageKey] = err
			continue
		}
		roots[row.PackageKey] = recorded
		if row.PackageKey != "" && paths.Equal(recorded, root) {
			packages[row.PackageKey] = true
		}
	}

	var files []installed.ModInstalledFile
	if err := tx.Select("id", "package_key", "component_key", "target_path").Find(&files).Error; err != nil {
		return err
	}
	components := make(map[string]bool)
	outsidePackages := make(map[string]bool)
	outsideComponents := make(map[string]bool)
	for _, file := range files {
		component := file.ComponentKey
		if component == "" {
			component = file.PackageKey
		}
		inside := service.pathUnderFrameworkRoot(root, file.TargetPath)
		if err := invalidReceipts[file.PackageKey]; inside && err != nil {
			return fmt.Errorf("无法核对模组 %s 的框架归属: %w", file.PackageKey, err)
		}
		// 同一个组件可独立安装，也可由其他根的整合包引用。文件根由承载包凭据核对。
		if recorded := roots[file.PackageKey]; recorded != "" &&
			(inside || paths.Equal(recorded, root)) && !service.pathUnderFrameworkRoot(recorded, file.TargetPath) {
			return fmt.Errorf("模组 %s 的安装凭据与文件根冲突，已保留安装记录", file.PackageKey)
		}
		if inside {
			plan.files = append(plan.files, file.ID)
			if file.PackageKey != "" {
				packages[file.PackageKey] = true
			}
			if component != "" {
				components[component] = true
			}
		} else {
			outsidePackages[file.PackageKey], outsideComponents[component] = true, true
		}
	}

	var refs []installed.ModInstalledPackageComponent
	if err := tx.Select("package_key", "component_key").Find(&refs).Error; err != nil {
		return err
	}
	// 历史包可以用主组件文件证明归属，共享依赖的文件不能替代其主包证据。
	for _, ref := range refs {
		if ref.PackageKey != "" && ref.PackageKey == ref.ComponentKey && components[ref.ComponentKey] && invalidReceipts[ref.PackageKey] == nil {
			packages[ref.PackageKey] = true
		}
		if roots[ref.PackageKey] == "" && outsideComponents[ref.ComponentKey] {
			outsidePackages[ref.PackageKey] = true
		}
	}
	for key := range packages {
		if !outsidePackages[key] {
			plan.packages = append(plan.packages, key)
		}
	}
	for _, ref := range refs {
		if packages[ref.PackageKey] && !outsidePackages[ref.PackageKey] && ref.ComponentKey != "" {
			components[ref.ComponentKey] = true
		}
	}
	for key := range components {
		if !outsideComponents[key] {
			plan.components = append(plan.components, key)
		}
	}
	return nil
}

// clearFrameworkRecords 职责：释放已确认的本根登记；使用：卸载事务内执行；边界：其他根仍有引用的组件和同步资源状态保留。
func (service *BepInExService) clearFrameworkRecords(tx *gorm.DB, records frameworkRecords) error {
	for chunk := range slices.Chunk(records.files, frameworkDeleteBatch) {
		if err := tx.Where("id IN ?", chunk).Delete(&installed.ModInstalledFile{}).Error; err != nil {
			return err
		}
	}
	for chunk := range slices.Chunk(records.packages, frameworkDeleteBatch) {
		if err := tx.Where("package_key IN ?", chunk).Delete(&installed.ModInstalledPackageComponent{}).Error; err != nil {
			return err
		}
		if err := tx.Where("package_key IN ?", chunk).Delete(&installed.ModInstalledPackage{}).Error; err != nil {
			return err
		}
	}
	for chunk := range slices.Chunk(records.components, frameworkDeleteBatch) {
		remaining := tx.Model(&installed.ModInstalledPackageComponent{}).Select("component_key")
		if err := tx.Where("component_key IN ? AND component_key NOT IN (?)", chunk, remaining).Delete(&installed.ModInstalledComponent{}).Error; err != nil {
			return err
		}
	}
	for chunk := range slices.Chunk(records.synced, frameworkDeleteBatch) {
		if err := tx.Where("id IN ?", chunk).Delete(&environment.EnvSyncedFile{}).Error; err != nil {
			return err
		}
	}
	for chunk := range slices.Chunk(records.localItems, frameworkDeleteBatch) {
		remaining := tx.Model(&environment.EnvSyncedFile{}).Select("item_id").Where("kind = ?", "mod")
		if err := tx.Model(&environment.EnvItem{}).Where("id IN ? AND kind = ? AND id NOT IN (?)", chunk, "mod", remaining).
			Update("state", envHelper.EnvironmentStateDisabled).Error; err != nil {
			return err
		}
	}
	return task.Forget(tx, records.tasks...)
}

// collectSyncedForRoot 职责：筛选当前根的本机模组同步登记；使用：卸载预览或提交；边界：登记根与文件目标冲突时中止。
func (service *BepInExService) collectSyncedForRoot(tx *gorm.DB, root string, plan *frameworkRecords) error {
	var records []environment.EnvSyncedFile
	if err := tx.Where("kind = ?", "mod").Find(&records).Error; err != nil {
		return err
	}
	for _, record := range records {
		declaredRoot := record.TargetRootPath
		inside := service.pathUnderFrameworkRoot(root, record.TargetPath)
		declaredInside := paths.Equal(root, declaredRoot) || service.pathUnderFrameworkRoot(root, declaredRoot)
		if declaredRoot != "" && inside != declaredInside {
			return fmt.Errorf("模组同步记录 %d 的登记根与文件目标冲突，已保留原记录", record.ID)
		}
		if inside {
			plan.synced = append(plan.synced, record.ID)
			if record.ItemID != "" {
				plan.localItems = append(plan.localItems, record.ItemID)
			}
		}
	}
	return nil
}

// pathUnderFrameworkRoot 职责：用绝对目录归属判断持久记录；使用：卸载清理计划；边界：只接受严格的根内路径，不以名称或相对路径推断归属。
func (service *BepInExService) pathUnderFrameworkRoot(root, path string) bool {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return false
	}
	relative, err := filepath.Rel(paths.NormalizeForCompare(root), paths.NormalizeForCompare(path))
	return err == nil && relative != "." && filepath.IsLocal(relative)
}
