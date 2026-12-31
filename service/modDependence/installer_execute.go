package modDependence

// 文件职责：编排安装和更新共用的复用、准备、冲突与事务提交阶段。
// 使用：由 InstallerService 在持有共享写入许可后调用。
// 边界：注册表管理登记，归属计划负责文件写入和回滚，服务负责阶段顺序及结果。

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	api "DysonSphereBox/apiDefinition/modDependence"
	sourceConstant "DysonSphereBox/constant/modDependence/source"
	bepinexContract "DysonSphereBox/helper/modDependence/bepinex/contract"
	bepinexInstall "DysonSphereBox/helper/modDependence/bepinex/install"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/registry"
	"DysonSphereBox/helper/modDependence/engine/resolve"
	"DysonSphereBox/helper/modDependence/engine/stage"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/progresscalc"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoremeta"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// executeInstall 职责：安装当前意图并构造公开结果；使用：安装、更新及冲突继续；边界：预检不写游戏文件，最终提交失败由归属计划回滚。
// 逻辑流：同版复用 => 解析并暂存全部组件 => 检查文件和登记 => 准备前置框架 => 原子提交模组及任务状态。
func (service *InstallerService) executeInstall(run *task.Run, db *gorm.DB, intent task.Intent, ownership *modownership.Plan, catalog resolve.Catalog, allowSkip bool) (*contract.PackageInstallResult, error) {
	ctx := run.Context()
	pack := intent.Pack
	gameDir := filepath.Dir(intent.Root)
	result := &contract.PackageInstallResult{
		PackageKey: pack.Key, PackageName: pack.DisplayName, GameDir: gameDir,
		PluginRoot: filepath.Join(intent.Root, "plugins"),
	}
	if allowSkip && !intent.ForceRootReinstall && pack.Source == sourceConstant.ModSourceThunderstore {
		installed, err := registry.Installed(db, pack.Key)
		if err != nil {
			return nil, err
		}
		if installed {
			err := ownership.CheckReuse(pack.Key)
			switch {
			case err == nil:
				framework, warning, err := service.checkReusedFramework(db, gameDir, pack)
				if err != nil {
					return nil, err
				}
				if err := service.forgetInstallerTask(run, db, pack.Key, intent.Root); err != nil {
					return nil, err
				}
				result.Installed, result.Skipped = true, true
				result.Message = service.installerResultMessage("同版本已安装，跳过重复安装", warning)
				result.BepInExStatus = framework
				run.Done(result.Message, false)
				return result, nil
			case !errors.Is(err, modownership.ErrManagedFileMissing):
				return nil, err
			}
		}
	}
	if err := run.Start(db, intent); err != nil {
		return nil, err
	}
	run.Progress("prepare", "准备安装", 1, 0, 0, 0)
	installed, err := registry.InstalledThunderstoreComponents()
	if err != nil {
		return nil, err
	}
	components, err := resolve.ResolveWithCatalog(ctx, pack, installed, catalog)
	if err != nil {
		return nil, err
	}
	run.Progress("prepare", "依赖解析完成", 12, 0, 0, 0)
	items, cleanup, err := service.prepareInstallerComponents(run, intent, ownership, components, catalog)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	if err := modownership.CheckRoot(intent.Root); err != nil {
		return nil, err
	}
	tracked, conflict, err := ownership.PrepareInstall(ctx, items, intent.ConfirmedFiles, intent.Decisions)
	if err != nil {
		return nil, err
	}
	if conflict != nil {
		intent.Conflict = conflict
		return nil, run.Pause(intent)
	}
	changes, err := registry.PlanInstall(db, intent.Root, pack, items, tracked)
	if err != nil {
		return nil, err
	}
	if err := ownership.RetireVersions(changes.Retired, changes.Replacements, changes.Dropped); err != nil {
		return nil, err
	}
	if err := modownership.CheckRoot(intent.Root); err != nil {
		return nil, err
	}
	run.Progress("prepare", "正在检查 BepInEx", 64, 0, 0, 0)
	framework, err := bepinexInstall.InstallAt(ctx, gameDir)
	if err != nil {
		return nil, err
	}
	if !paths.Equal(filepath.Join(framework.Status.GameDir, "BepInEx"), intent.Root) {
		return nil, fmt.Errorf("游戏目录已变化，请重新安装")
	}
	if err := service.requireInstallerFrameworkReady(framework.Status); err != nil {
		return nil, err
	}
	warning, err := bepinexStatus.CheckRequirements(gameDir, resolve.FrameworkRequirements(components))
	if err != nil {
		return nil, err
	}
	run.Progress("copy", "准备安装模组文件", 70, 0, 0, 0)
	if err := ownership.ExecuteWithProgress(ctx, service.reportInstallerFiles(run, "copy", 70, 93), func(tx *gorm.DB) error {
		if err := run.Seal(); err != nil {
			return err
		}
		return service.commitInstallerPackage(tx, intent, changes)
	}); err != nil {
		return nil, err
	}

	run.Progress("record", "已写入安装记录", 94, 0, 0, 0)
	cleanup()
	result.Dependencies = make([]contract.DependencyInstallResult, 0, len(items))
	for _, item := range items {
		component := item.Component
		detail := contract.DependencyInstallResult{
			Key: component.ComponentKey, Name: component.DisplayName, Version: component.Version,
			Installed: !component.ReuseExisting, Skipped: component.ReuseExisting,
			Message: "组件安装完成",
		}
		if item.Archive != "" {
			if info, err := os.Stat(item.Archive); err == nil && info.Mode().IsRegular() {
				detail.ZipPath = item.Archive
			}
		}
		if component.ReuseExisting {
			detail.Message = "复用已安装组件"
		}
		result.Dependencies = append(result.Dependencies, detail)
	}
	result.BepInExStatus, result.Installed = framework.Status, true
	result.Message = service.installerResultMessage("Mod 包安装完成", warning)
	run.Done(service.installerResultMessage("安装完成", warning), false)
	return result, nil
}

// reportInstallerFiles 职责：将实际文件步骤映射到安装或卸载进度；使用：文件事务的同步回调；边界：每类首尾立即报告，其余按整数进度变化或间隔发送。
func (service *InstallerService) reportInstallerFiles(run *task.Run, stage string, start, end int) func(modownership.FileProgress) {
	lastPercent := -1
	var lastReport time.Time
	actions := [...]string{
		modownership.FileProgressBackup: "正在备份文件",
		modownership.FileProgressStage:  "正在复制文件到暂存区",
		modownership.FileProgressCopy:   "正在复制文件",
		modownership.FileProgressRemove: "正在移除文件",
	}
	return func(progress modownership.FileProgress) {
		if run.Context().Err() != nil || progress.Total <= 0 {
			return
		}
		percent := progresscalc.Map(start, end, progresscalc.Percent(progress.BatchCurrent, progress.BatchTotal))
		now := time.Now()
		if progress.Current != 1 && progress.Current != progress.Total &&
			percent == lastPercent && now.Sub(lastReport) < 250*time.Millisecond {
			return
		}
		lastPercent, lastReport = percent, now
		status := fmt.Sprintf("%s %d/%d", actions[progress.Kind], progress.Current, progress.Total)
		run.Progress(stage, status, percent, progress.Current, progress.Total, 0)
	}
}

// checkReusedFramework 职责：核验框架可用状态及已登记组件的版本要求；使用：同版复用确认前；边界：只读取当前框架与原安装闭包，修复由用户从游戏设置发起。
func (service *InstallerService) checkReusedFramework(db *gorm.DB, gameDir string, pack api.RemoteModPackageDTO) (bepinexContract.BepInExStatus, string, error) {
	status := bepinexStatus.CheckBepInExStatus(gameDir)
	if err := service.requireInstallerFrameworkReady(status); err != nil {
		return status, "", err
	}
	var rows []installed.ModInstalledComponent
	linked := db.Model(&installed.ModInstalledPackageComponent{}).Select("component_key").Where("package_key = ?", pack.Key)
	if err := db.Where("component_key = ? OR component_key IN (?)", pack.Key, linked).Order("component_key").Find(&rows).Error; err != nil {
		return status, "", err
	}
	components := make([]domain.Component, 0, len(rows)+1)
	components = append(components, domain.FromPackage(pack.Key, pack))
	for _, row := range rows {
		components = append(components, domain.FromInstalledComponent(row))
	}
	warning, err := bepinexStatus.CheckRequirements(gameDir, resolve.FrameworkRequirements(components))
	return status, warning, err
}

// requireInstallerFrameworkReady 职责：在框架不可加载时返回修复指引和缺失项；使用：正常安装和同版复用确认；边界：仅检查状态，不触发网络或改动已装文件。
func (service *InstallerService) requireInstallerFrameworkReady(status bepinexContract.BepInExStatus) error {
	if status.Installed {
		return nil
	}
	const guidance = "请先在游戏设置修复 BepInEx，再重试模组安装"
	if len(status.MissingFiles) == 0 {
		return errors.New(guidance)
	}
	return fmt.Errorf("%s。缺失或无效项：%s", guidance, strings.Join(status.MissingFiles, "、"))
}

// installerResultMessage 职责：附加可读的框架警告；使用：安装和同版本复用的结果及进度；边界：没有警告时沿用既有文案。
func (service *InstallerService) installerResultMessage(message, warning string) string {
	if warning == "" {
		return message
	}
	return message + "。" + strings.Join(strings.Fields(warning), " ")
}

// prepareInstallerComponents 职责：核对复用候选并准备缺失或新组件；使用：执行整批归属预检前；边界：只允许缺失文件触发修复，暂存随调用链退出清理。
func (service *InstallerService) prepareInstallerComponents(run *task.Run, intent task.Intent, ownership *modownership.Plan, components []domain.Component, catalog resolve.Catalog) ([]domain.Prepared, func(), error) {
	ctx := run.Context()
	cache, err := stage.Dir()
	if err != nil {
		return nil, nil, err
	}
	items := make([]domain.Prepared, 0, len(components))
	cleanups := make([]func(), 0, len(components))
	cleanup := func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
		cleanups = nil
	}
	finished := false
	defer func() {
		if !finished {
			cleanup()
		}
	}()
	for index, component := range components {
		if err := domain.Check(ctx); err != nil {
			return nil, nil, err
		}
		if err := ownership.GuardRemote(component.ComponentKey); err != nil {
			return nil, nil, err
		}
		isRoot := component.ComponentKey == intent.Pack.Key
		switch {
		case isRoot && intent.ForceRootReinstall:
			component = domain.FromPackage(intent.Pack.Key, intent.Pack)
		case component.ReuseExisting:
			err := ownership.CheckComponentReuse(component.ComponentKey)
			if err != nil {
				if !errors.Is(err, modownership.ErrManagedFileMissing) {
					return nil, nil, err
				}
				component, err = resolve.RepairWithCatalog(ctx, component, catalog)
				if err != nil {
					return nil, nil, err
				}
			}
		}
		start, end := 12+50*index/len(components), 12+50*(index+1)/len(components)
		item, release, err := stage.Prepare(ctx, cache, filepath.Dir(intent.Root), component, func(name, status string, percent int, current, total, speed int64) {
			progress := start + (end-start)*min(100, max(0, percent))/100
			run.Progress(name, status, progress, current, total, speed)
		})
		if err != nil {
			return nil, nil, err
		}
		cleanups = append(cleanups, release)
		items = append(items, item)
	}
	finished = true
	return items, cleanup, nil
}

// commitInstallerPackage 职责：持久化安装登记、核对版本替换及清理已完成的任务；使用：文件发布后同一 SQLite 事务内；边界：核对失败时整体撤销。
func (service *InstallerService) commitInstallerPackage(tx *gorm.DB, intent task.Intent, changes *registry.Install) error {
	target := intent.Pack.Key
	previous := intent.PreviousKey
	replacedRoots := make(map[string]string)
	for _, oldKey := range slices.Sorted(maps.Keys(changes.Replacements)) {
		active, err := registry.Installed(tx, oldKey)
		if err != nil {
			return err
		}
		if !active {
			continue
		}
		newKey := changes.Replacements[oldKey]
		if previous != "" && newKey == target {
			oldPackage, ok := domain.ParseThunderstoreKey(oldKey)
			if !ok || !thunderstoremeta.IsNewerVersion(intent.Pack.Version, oldPackage.Version) {
				return fmt.Errorf("更新目标必须高于所有将被替换的主包版本：%s → %s", oldKey, target)
			}
		}
		replacedRoots[oldKey] = newKey
	}
	if previous != "" && replacedRoots[previous] != target {
		return fmt.Errorf("原包已不处于可更新状态：%s", previous)
	}
	if err := changes.Save(tx); err != nil {
		return err
	}
	installedRoots := map[string]bool{target: true}
	for _, oldKey := range slices.Sorted(maps.Keys(replacedRoots)) {
		newKey := replacedRoots[oldKey]
		active, err := registry.Installed(tx, oldKey)
		if err != nil {
			return err
		}
		if active {
			return fmt.Errorf("未完成安装入口的版本替换：%s → %s", oldKey, newKey)
		}
		installedRoots[newKey] = true
	}
	for _, key := range slices.Sorted(maps.Keys(installedRoots)) {
		active, err := registry.Installed(tx, key)
		if err != nil {
			return err
		}
		if !active {
			return fmt.Errorf("安装提交缺少稳定主包登记：%s", key)
		}
	}
	return task.ForgetSuperseded(tx, target, intent.Root, installedRoots, changes.Replacements)
}
