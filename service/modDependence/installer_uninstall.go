package modDependence

// 文件职责：编排已安装市场或手动包的卸载。
// 使用：由 Wails 已安装模组列表触发，和安装、前置框架共用写入许可。
// 边界：旧游戏根、外部改动及配置只释放登记，来源备份按原目录安全恢复。

import (
	"fmt"
	"path/filepath"
	"strings"

	modAPI "DysonSphereBox/apiDefinition/modDependence"
	installAudit "DysonSphereBox/helper/modDependence/audit/install"
	bepinexMutation "DysonSphereBox/helper/modDependence/bepinex/mutation"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/registry"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// UninstallRemotePackage 职责：按稳定包登记卸载并同步进度；使用：市场与资源页的卸载入口；边界：共享文件和外部修改不得删除。
// 逻辑流：取得写入许可 => 核对登记与归属 => 执行文件计划和提交 => 返回逐文件处理结果。
// @MCP:tool
// @MCP:name uninstall_mod
// @MCP:group mod
// @MCP:description 卸载已安装的 Mod
// @MCP:displayName 卸载模组
// @MCP:prompt 适用场景：当用户需要「卸载模组」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认目标 Mod 与卸载范围；按真实返回说明是否成功，不影响未确认的文件。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolUninstallMod
// @MCP:param packageKey {"maxLength":300,"minLength":1,"type":"string"}
// @MCP:required packageKey
func (service *InstallerService) UninstallRemotePackage(packageKey string) (result *contract.PackageInstallResult, err error) {
	key := strings.TrimSpace(packageKey)
	run, err := task.Begin(key, "卸载 Mod 包", false)
	if err != nil {
		installAudit.RecordRemotePackageUninstallFailure(key, err)
		return nil, err
	}
	defer run.Close()
	defer service.finishInstallerRun(run, &result, &err, func(result *contract.PackageInstallResult, failure error) {
		if failure != nil {
			installAudit.RecordRemotePackageUninstallFailure(key, failure, run)
			return
		}
		installAudit.RecordRemotePackageUninstallSuccess(result, run)
	})

	db, err := shared.RequireDatabase()
	if err != nil {
		return nil, err
	}
	if err := service.retryInstallerLegacyRecovery(db); err != nil {
		return nil, err
	}
	root, err := modownership.CurrentRoot()
	if err != nil {
		return nil, err
	}
	gameDir := filepath.Dir(root)
	if err := bepinexMutation.CheckAvailable(db, gameDir); err != nil {
		return nil, err
	}
	result = &contract.PackageInstallResult{
		PackageKey: key, GameDir: gameDir, PluginRoot: filepath.Join(root, "plugins"),
	}
	removal, err := registry.PlanUninstall(db, key)
	if err != nil {
		return nil, err
	}
	if removal == nil {
		if err := service.forgetInstallerTask(run, db, key, root); err != nil {
			return nil, err
		}
		result.Skipped, result.Uninstalled = true, true
		result.Message = "Mod 包未安装，已跳过卸载"
		result.BepInExStatus = bepinexStatus.CheckBepInExStatus(gameDir)
		run.Done("未找到安装记录，已跳过卸载", true)
		return result, nil
	}
	ownership, err := modownership.NewPlan(db, root)
	if err != nil {
		return nil, err
	}
	recordedRoot, err := domain.InstalledRoot(removal.Package.InstallManifest)
	if err != nil {
		return nil, err
	}
	oldRoot := recordedRoot != "" && !paths.Equal(recordedRoot, root)
	results, exclusive, oldTargets, err := service.prepareInstallerRemoval(ownership, removal, oldRoot)
	if err != nil {
		return nil, err
	}
	if err := ownership.UninstallRemote(key, exclusive); err != nil {
		return nil, err
	}
	// 发布前登记一次卸载尝试，崩溃或回滚失败后仍能查到收尾状态。
	run.Progress("uninstall", "准备卸载模组文件", 10, 0, 0, 0)
	if err := run.Start(db, task.Intent{Pack: modAPI.RemoteModPackageDTO{Key: key}, Root: root}); err != nil {
		return nil, err
	}
	if err := ownership.ExecuteWithProgress(run.Context(), service.reportInstallerFiles(run, "uninstall", 10, 87), func(tx *gorm.DB) error {
		if err := run.Seal(); err != nil {
			return err
		}
		if err := removal.Save(tx); err != nil {
			return err
		}
		return task.Forget(tx, key)
	}); err != nil {
		return nil, err
	}

	run.Progress("record", "已清理安装记录", 88, int64(len(removal.Files)), int64(len(removal.Files)), 0)
	message := "Mod 包卸载完成"
	if oldRoot || oldTargets > 0 && oldTargets == len(removal.Files) {
		message = "已清理旧游戏目录的失效安装记录（未改动旧目录文件）"
	}
	for index := range results {
		file := &results[index]
		if ownership.PreservedModified(filepath.Join(file.PluginDir, file.Name)) {
			file.Removed, file.Skipped = false, true
			file.Message = "已保留被外部修改的文件"
			message = "Mod 包卸载完成，已保留被外部修改的文件"
		}
	}
	result.PackageName, result.Dependencies = removal.Package.DisplayName, results
	result.Uninstalled, result.Message = true, message
	result.BepInExStatus = bepinexStatus.CheckBepInExStatus(gameDir)
	run.Done(message, true)
	return result, nil
}

// prepareInstallerRemoval 职责：按归属将卸载登记映射为磁盘操作和结果；使用：合法已装包卸载；边界：旧根绝不读取，配置或共享文件不进入删除对象。
func (service *InstallerService) prepareInstallerRemoval(ownership *modownership.Plan, removal *registry.Removal, oldRoot bool) ([]contract.DependencyInstallResult, []installed.ModInstalledFile, int, error) {
	details := make([]contract.DependencyInstallResult, 0, len(removal.Files))
	var exclusive []installed.ModInstalledFile
	oldTargets := 0
	for _, file := range removal.Files {
		record := file.Record
		detail := contract.DependencyInstallResult{
			Key: record.ComponentKey, Name: filepath.Base(record.TargetPath), PluginDir: filepath.Dir(record.TargetPath),
		}
		if oldRoot || ownership.OldGameTarget(record.TargetPath) {
			oldTargets++
			detail.Skipped, detail.Message = true, "已释放旧游戏目录的安装记录，未改动旧目录文件"
			details = append(details, detail)
			continue
		}
		relative, err := modownership.MarketRelative(ownership.Root, record)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("核对卸载文件：%w", err)
		}
		if modownership.IsConfig(relative) {
			continue
		}
		if file.Shared {
			detail.Skipped, detail.Message = true, "文件仍被其它包引用，已保留"
		} else {
			exclusive = append(exclusive, record)
			detail.Removed, detail.Message = true, "文件已移除"
		}
		details = append(details, detail)
	}
	return details, exclusive, oldTargets, nil
}
