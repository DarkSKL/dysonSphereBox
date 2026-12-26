package environment

// 文件职责：管理用户确认的环境根目录与目录打开入口。
// 使用：环境设置页和资源页请求保存或查看目录时调用。
// 边界：真实游戏目录只允许打开既有目录，保存配置不触发迁移。

import (
	"fmt"
	"os"
	"path/filepath"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/environment/desktop"
	"DysonSphereBox/utils"
)

// SetEnvironmentRootDirectory 保存蓝图、机甲或存档真实根目录。
// 职责：校验用户选择的真实目录并写入 Game 分组配置，然后返回最新解析状态。
// 使用：环境页选择蓝图、机甲或存档根目录后调用，作为自动探测失败的手动兜底。
// 边界：不创建目录、不迁移资源、不修改游戏启动路径；kind 只允许 blueprint/save/mecha。
func (service *EnvironmentManagerService) SetEnvironmentRootDirectory(kind string, path string) (EnvironmentRootDirectoryResult, error) {
	normalizedKind, configKey, err := environmentHelper.ManualRootSetting(kind)
	if err != nil {
		return EnvironmentRootDirectoryResult{}, err
	}
	cleanPath := utils.CleanPath(path)
	if normalizedKind == "mecha" && !filepath.IsAbs(cleanPath) {
		return EnvironmentRootDirectoryResult{}, fmt.Errorf("请选择机甲目录的绝对路径")
	}
	if cleanPath == "" {
		return EnvironmentRootDirectoryResult{}, fmt.Errorf("目录不能为空")
	}
	info, err := os.Stat(cleanPath)
	if err != nil {
		return EnvironmentRootDirectoryResult{}, fmt.Errorf("目录不可访问: %w", err)
	}
	if !info.IsDir() {
		return EnvironmentRootDirectoryResult{}, fmt.Errorf("请选择文件夹目录")
	}
	if err := core.InitConfigUnit(environmentHelper.ConfigGroupGame, configKey).Set(cleanPath); err != nil {
		return EnvironmentRootDirectoryResult{}, fmt.Errorf("保存环境目录失败: %w", err)
	}
	resolver := environmentHelper.Resolver{}
	root := resolver.ResolveBlueprintRoot()
	if normalizedKind == "save" {
		root = resolver.ResolveSaveRoot()
	} else if normalizedKind == "mecha" {
		root = resolver.ResolveMechaRoot()
	}
	overview, err := service.GetOverview()
	if err != nil {
		return EnvironmentRootDirectoryResult{}, err
	}
	return EnvironmentRootDirectoryResult{
		Kind:     normalizedKind,
		Root:     root,
		Overview: overview,
	}, nil
}

// OpenBlueprintLibraryDir 打开客户端蓝图资源库目录。
// 职责：在系统文件管理器中打开 AppData/blueprints。
// 使用：环境页蓝图工具栏“打开目录”调用。
// 边界：只打开客户端镜像目录，不打开游戏真实蓝图目录。
func (service *EnvironmentManagerService) OpenBlueprintLibraryDir() error {
	return desktop.OpenLibraryDirectory("blueprints")
}

// OpenSaveLibraryDir 打开客户端存档资源库目录。
// 职责：在系统文件管理器中打开环境管理用于保存存档快照的 AppData/environment/snapshots/save。
// 使用：环境页存档右键“打开资源库目录”调用，用于查看被安全移入快照区的存档文件。
// 边界：只创建并打开客户端快照目录，不打开游戏真实存档目录。
func (service *EnvironmentManagerService) OpenSaveLibraryDir() error {
	return desktop.OpenLibraryDirectory("environment", "snapshots", "save")
}

// OpenBlueprintRealDir 打开游戏真实蓝图目录。
// 职责：在系统文件管理器中打开当前解析出的真实 BlueprintRoot。
// 使用：环境页蓝图右键“打开真实资源目录”调用，用于查看游戏实际读取的蓝图文件。
// 边界：目录未确认或不存在时返回错误，不创建默认蓝图目录。
func (service *EnvironmentManagerService) OpenBlueprintRealDir() error {
	resolver := environmentHelper.Resolver{}
	blueprintRoot := resolver.ResolveBlueprintRoot()
	if blueprintRoot.Path == "" || !blueprintRoot.Exists {
		return fmt.Errorf("未找到真实蓝图目录")
	}
	return desktop.OpenExistingDirectory(blueprintRoot.Path)
}

// OpenSaveRealDir 打开游戏真实存档目录。
// 职责：在系统文件管理器中打开当前解析出的 SaveRoot。
// 使用：环境页存档右键“打开真实资源目录”调用，用于查看游戏实际存档文件。
// 边界：目录未定位或不存在时返回错误，不创建存档目录。
func (service *EnvironmentManagerService) OpenSaveRealDir() error {
	resolver := environmentHelper.Resolver{}
	saveRoot := resolver.ResolveSaveRoot()
	if saveRoot.Path == "" || !saveRoot.Exists {
		return fmt.Errorf("未找到存档目录")
	}
	return desktop.OpenExistingDirectory(saveRoot.Path)
}

// OpenSaveDir 兼容旧前端绑定打开真实存档目录。
// 职责：保留旧方法名并委托给 OpenSaveRealDir。
// 使用：旧版本前端或未刷新绑定时调用。
// 边界：不再承载新菜单语义，新代码应调用 OpenSaveLibraryDir 或 OpenSaveRealDir。
func (service *EnvironmentManagerService) OpenSaveDir() error {
	return service.OpenSaveRealDir()
}
