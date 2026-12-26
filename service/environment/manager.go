package environment

// 文件职责：集中维护环境服务及只读概览。
// 使用：环境页和首次同步刷新本机资源统计。
// 边界：不触发恢复或修改资源。

import (
	environmentHelper "DysonSphereBox/helper/environment"
)

// EnvironmentManagerService 提供环境管理页的 Wails 绑定能力。
// 职责：编排目录解析、资源库扫描、首次纳管、启用禁用同步和存档安全操作。
// 使用：环境页进入、切换标签、点击刷新或执行资源操作时调用。
// 边界：不负责远端 Mod 市场安装；冲突时返回错误并保留原文件状态。
type EnvironmentManagerService struct {
	// modImportLocked 职责：标明当前值已持有模组写入锁；使用：环境恢复只在现有许可范围内置位；边界：默认绑定实例始终为 false。
	modImportLocked bool
}

// GetOverview 返回环境管理概览。
// 职责：聚合 AppData、ModRoot、BlueprintRoot、SaveRoot 和只读计数。
// 使用：环境页初始化、刷新顶部状态以及论坛选择器读取本地目录状态时调用。
// 边界：只读查询，不触发中断操作恢复以免并发破坏在途环境写操作；中断恢复收敛于应用启动与显式 RecoverInterruptedOperations；目录不存在时返回空计数和明确状态，不自动创建目录。
// 逻辑流：1. 解析各类根目录 => 2. 扫描客户端资源库和真实存档 => 3. 统计首次同步预览 => 4. 返回前端概览 DTO。
func (service *EnvironmentManagerService) GetOverview() (EnvironmentOverview, error) {
	resolver := environmentHelper.Resolver{}
	appDataRoot, err := resolver.AppDataRoot()
	if err != nil {
		return EnvironmentOverview{}, err
	}

	modRoot := resolver.ResolveModRoot()
	blueprintRoot := resolver.ResolveBlueprintRoot()
	saveRoot := resolver.ResolveSaveRoot()
	mechaRoot := resolver.ResolveMechaRoot()
	// 扫描异常由各自的列表入口报告，不影响已有模组、蓝图和存档页面。
	mechas, _ := service.ListMechas("")
	shells, _ := service.ListShells("")
	counts, err := service.libraryCounts(resolver, saveRoot)
	if err != nil {
		return EnvironmentOverview{}, err
	}
	preview := service.buildInitialSyncPreview("all", modRoot, blueprintRoot, saveRoot)

	return EnvironmentOverview{
		AppDataRoot:   appDataRoot,
		ModRoot:       modRoot,
		BlueprintRoot: blueprintRoot,
		SaveRoot:      saveRoot,
		MechaRoot:     mechaRoot,
		MechaCount:    len(mechas),
		ShellCount:    len(shells),
		LibraryCounts: counts,
		InitialSync:   preview,
	}, nil
}

// libraryCounts 统计客户端资源库和真实存档目录数量。
// 职责：为概览 DTO 提供轻量数量摘要。
// 使用：GetOverview 调用。
// 边界：扫描失败返回错误；目录不存在视为 0。
func (service *EnvironmentManagerService) libraryCounts(resolver environmentHelper.Resolver, saveRoot environmentHelper.RootResolution) (EnvironmentLibraryCounts, error) {
	modLibraryRoot, err := resolver.LibraryRoot("plugins")
	if err != nil {
		return EnvironmentLibraryCounts{}, err
	}
	blueprintLibraryRoot, err := resolver.LibraryRoot("blueprints")
	if err != nil {
		return EnvironmentLibraryCounts{}, err
	}
	mods, err := environmentHelper.ScanMods(modLibraryRoot)
	if err != nil {
		return EnvironmentLibraryCounts{}, err
	}
	blueprints, err := environmentHelper.ScanBlueprints(blueprintLibraryRoot)
	if err != nil {
		return EnvironmentLibraryCounts{}, err
	}
	saves := []environmentHelper.SaveResource{}
	if saveRoot.Path != "" && saveRoot.Exists {
		saves, err = environmentHelper.ScanSaves(saveRoot.Path)
		if err != nil {
			return EnvironmentLibraryCounts{}, err
		}
	}

	counts := EnvironmentLibraryCounts{Mods: len(mods), Saves: len(saves)}
	for _, item := range blueprints {
		if item.Type == "folder" {
			counts.BlueprintFolders++
		} else {
			counts.Blueprints++
		}
	}
	return counts, nil
}
