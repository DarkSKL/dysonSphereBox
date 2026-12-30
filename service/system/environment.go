package system

// 文件职责：提供戴森球计划游戏目录加载、自动定位、有效性检测和游戏本体启动的 Wails 服务。
// 使用：设置页或启动流程需要读取、初始化、校验游戏目录或启动游戏时调用。
// 边界：只处理游戏目录配置与游戏本体启动，不安装 Mod、不等待游戏退出、不管理远端市场。

import (
	"DysonSphereBox/core"
	"DysonSphereBox/helper/modDependence/gamepath"
	systemHelper "DysonSphereBox/helper/system"
	"DysonSphereBox/utils"
	"DysonSphereBox/utils/dysonsphere"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EnvironmentService 提供前端可调用的游戏运行环境能力。
// 职责：定位、加载和校验戴森球计划游戏安装目录，并按已保存配置启动游戏本体。
// 使用：设置页自动识别游戏目录、用户手动选择目录或点击启动游戏时调用。
// 边界：不安装 Mod、不等待游戏退出、不修改除 GameStartFilePath 之外的配置；启动失败返回中文错误。
type EnvironmentService struct{}

// GameLaunchResult 描述启动戴森球计划游戏后的结果。
// 职责：承载是否启动、进程 PID 与提示文本，供前端和 MCP 工具展示。
// 使用：EnvironmentService.OpenDysonSphereGame 返回。
// 边界：不包含游戏目录完整路径、命令行或进程句柄。
type GameLaunchResult struct {
	// Started 职责：标识启动命令是否已成功执行；使用：前端与 MCP 结果展示；边界：为 true 不代表游戏已完成加载。
	Started bool `json:"started"`
	// ProcessID 职责：保存新启动游戏进程的 PID；使用：前端与 MCP 结果展示；边界：Steam 代启或启动失败时为 0。
	ProcessID int `json:"processId"`
	// Message 职责：保存面向用户或模型的中文提示文本；使用：结果展示；边界：不包含本机完整路径。
	Message string `json:"message"`
}

// LoadOrInitDysonSphereExe 加载或初始化戴森球计划游戏目录。
// 职责：优先读取已保存路径，缺失时从 Steam 自动定位并保存。
// 使用：设置页点击自动获取或应用启动后需要初始化游戏目录时调用。
// 边界：无法定位时返回空路径和错误；不会猜测非 DSPGAME.exe 所在目录。
// 逻辑流：1. 校验 Configure 可用 => 2. 读取已保存路径并归一化 => 3. 已保存路径有效则返回 => 4. 从 Steam 查找 => 5. 保存并返回新路径。
func (model *EnvironmentService) LoadOrInitDysonSphereExe() (dirPath string, err error) {
	if core.GLOBAL.Configure == nil || core.GLOBAL.Configure.GameStartFilePath == nil {
		err := fmt.Errorf("configure is not initialized")
		systemHelper.RecordGamePathFailure("loadOrInitGamePath", "游戏目录加载或初始化失败", err, "")
		return "", err
	}

	configuredPath, err := core.GLOBAL.Configure.GameStartFilePath.Get()
	if err != nil {
		systemHelper.RecordGamePathFailure("loadOrInitGamePath", "游戏目录加载或初始化失败", err, "")
		return "", err
	}

	if dirPath := dysonsphere.NormalizeDir(configuredPath); dirPath != "" {
		return dirPath, nil
	}

	dirPath, err = dysonsphere.FindDirFromSteam()
	if err != nil || dirPath == "" {
		if err != nil {
			systemHelper.RecordGamePathFailure("loadOrInitGamePath", "游戏目录加载或初始化失败", err, dirPath)
		}
		return dirPath, err
	}

	if err := core.GLOBAL.Configure.GameStartFilePath.Set(dirPath); err != nil {
		systemHelper.RecordGamePathFailure("loadOrInitGamePath", "游戏目录加载或初始化失败", err, dirPath)
		return "", err
	}

	return dirPath, nil
}

// CheckDysonSphereExe 检查目录是否能归一化为戴森球计划安装目录。
// 职责：判断用户输入或选择的路径是否指向有效游戏目录。
// 使用：设置页保存前或选择目录后即时校验时调用。
// 边界：只返回布尔结果，不写入配置，不记录日志。
func (model *EnvironmentService) CheckDysonSphereExe(dirPath string) bool {
	return dysonsphere.NormalizeDir(dirPath) != ""
}

// OpenDysonSphereGame 启动已保存游戏目录中的戴森球计划游戏。
// 职责：读取并校验 Game/StartupFilePath 对应的游戏目录，按目录匹配 Steam 或直接启动 且不等待游戏退出。
// 使用：游戏设置页“启动游戏”按钮与 MCP 工具 open_game 调用。
// 边界：未配置目录、目录失效、缺少 DSPGAME.exe 或启动失败时返回中文错误；不修改配置、不安装 Mod、不等待游戏退出。
// 逻辑流：1. 通过 gamepath 读取并归一化已保存游戏目录 => 2. 目录异常时区分未配置与缺少 DSPGAME.exe 并记录失败日志 => 3. 调用 LaunchGame 启动进程 => 4. 记录成功或失败日志并返回结果。
// @MCP:tool
// @MCP:name open_game
// @MCP:group system
// @MCP:description 通过 Steam 启动匹配的戴森球计划，其他目录直接运行 DSPGAME.exe；不修改配置、不安装 Mod、不等待游戏退出
// @MCP:displayName 启动游戏
// @MCP:prompt 适用场景：当用户需要「启动游戏」相关能力时使用。
// @MCP:prompt 使用规则：启动前确认用户已配置有效游戏目录；仅启动游戏本体，不修改配置或安装 Mod，按真实返回说明结果。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolOpenGame
func (model *EnvironmentService) OpenDysonSphereGame() (GameLaunchResult, error) {
	gameDir, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		configuredPath, launchErr := model.resolveGameLaunchDirError()
		systemHelper.RecordGameLaunchFailure("启动戴森球计划游戏失败", launchErr, configuredPath)
		return GameLaunchResult{}, launchErr
	}

	result, err := systemHelper.LaunchGame(gameDir)
	if err != nil {
		systemHelper.RecordGameLaunchFailure("启动戴森球计划游戏失败", err, gameDir)
		return GameLaunchResult{}, err
	}

	systemHelper.RecordGameLaunchSuccess(gameDir, result)
	return GameLaunchResult{
		Started:   result.Started,
		ProcessID: result.ProcessID,
		Message:   result.Message,
	}, nil
}

// resolveGameLaunchDirError 将游戏目录读取失败区分为未配置或缺少 DSPGAME.exe。
// 职责：读取原始配置路径，判断失败原因是目录未配置或失效，还是目录存在但缺少 DSPGAME.exe。
// 使用：OpenDysonSphereGame 在 gamepath.GetConfiguredGameDir 返回错误后调用。
// 边界：不修改或创建目录，只返回中文错误与用于日志的候选路径。
func (model *EnvironmentService) resolveGameLaunchDirError() (string, error) {
	configuredPath := ""
	if core.GLOBAL.Configure != nil && core.GLOBAL.Configure.GameStartFilePath != nil {
		if value, err := core.GLOBAL.Configure.GameStartFilePath.Get(); err == nil {
			configuredPath = utils.CleanPath(value)
		}
	}

	if configuredPath != "" {
		if info, err := os.Stat(configuredPath); err == nil && info.IsDir() {
			return configuredPath, fmt.Errorf("未找到 %s", dysonsphere.ExeName)
		}
		if strings.EqualFold(filepath.Base(configuredPath), dysonsphere.ExeName) && !utils.FileExists(configuredPath) {
			return configuredPath, fmt.Errorf("未找到 %s", dysonsphere.ExeName)
		}
	}

	return configuredPath, errors.New("未配置有效的游戏目录，请先在游戏设置中配置")
}
