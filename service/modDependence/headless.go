package modDependence

// 文件职责：提供 Nebula 无头服务器环境检测、设置保存、准备、启动和停止的 Wails 服务。
// 使用：开服页通过生成绑定读取状态、保存端口和启动存档，并控制无头服务器进程。
// 边界：服务层只决定流程顺序和审计记录；文件写入、端口检测和进程控制由 helper 子包负责。

import (
	"DysonSphereBox/core"
	headlessAudit "DysonSphereBox/helper/modDependence/audit/headless"
	bepinexInstall "DysonSphereBox/helper/modDependence/bepinex/install"
	"DysonSphereBox/helper/modDependence/bepinex/mutation"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/gamepath"
	"DysonSphereBox/helper/modDependence/headless"
	headlessContract "DysonSphereBox/helper/modDependence/headless/contract"
	"context"
	"errors"
	"sync"
)

// HeadlessService 提供前端可调用的无头服务器环境准备能力。
// 职责：编排无头服务器状态检测、设置保存、环境准备、启动和停止。
// 使用：开服页检测并准备启动 Nebula 无头服务器所需的本地文件、依赖和端口状态。
// 边界：服务层只决定调用顺序和日志记录，具体文件写入、进程检测和端口检测由 helper 完成。
type HeadlessService struct {
	// operationMutex 职责：串行化开服设置与进程变更；使用：公开操作方法加锁；边界：游戏文件和启动由调用入口额外取得共用模组写锁。
	operationMutex sync.Mutex
}

// GetEnvironmentStatus 读取当前无头服务器环境状态。
// 职责：返回当前游戏目录、BepInEx、Nebula 依赖、端口和进程状态。
// 使用：开服页进入或定时刷新状态时调用。
// 边界：该方法只读，不会写入 steam_appid.txt 或安装任何依赖。
func (service *HeadlessService) GetEnvironmentStatus() (*headlessContract.HeadlessEnvironmentStatus, error) {
	service.operationMutex.Lock()
	defer service.operationMutex.Unlock()
	status, err := service.inspectEnvironment()
	if err != nil {
		headlessAudit.RecordHeadlessFailure("status", "无头服务器环境检测失败", err)
		return nil, err
	}
	if status.GameDir != "" {
		headlessAudit.RecordHeadlessStatusObservation(*status, "status")
	}
	return status, nil
}

// SaveSettings 保存开服页设置。
// 职责：保存无头服务器端口和启动存档设置。
// 使用：前端设置弹窗提交端口和存档名；边界：端口同步写入 nebula.cfg，存档名只记录为文本并参与下一次启动。
// 边界：不验证存档实际存在；配置写入失败会记录系统日志并返回错误。
func (service *HeadlessService) SaveSettings(hostPort int, serverArchive string) (*headlessContract.HeadlessSettings, error) {
	service.operationMutex.Lock()
	defer service.operationMutex.Unlock()
	release, err := task.Acquire()
	if err != nil {
		return nil, err
	}
	defer release()
	gameDir, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		headlessAudit.RecordHeadlessFailure("settings", "无头服务器设置保存失败", err)
		return nil, err
	}

	if err := mutation.CheckReady(core.GLOBAL.DB, gameDir); err != nil {
		headlessAudit.RecordHeadlessFailure("settings", "无头服务器设置保存失败", err)
		return nil, err
	}
	if err := mutation.CheckCurrentGame(gameDir); err != nil {
		headlessAudit.RecordHeadlessFailure("settings", "无头服务器设置保存失败", err)
		return nil, err
	}
	result, err := headless.SaveHeadlessSettings(gameDir, hostPort, serverArchive)
	if err != nil {
		headlessAudit.RecordHeadlessFailure("settings", "无头服务器设置保存失败", err)
		return nil, err
	}

	headlessAudit.RecordHeadlessSettingsResult(result)
	headlessAudit.RecordHeadlessStatusObservation(result.Status, "settings")
	return result, nil
}

// PrepareEnvironment 准备无头服务器基础运行环境。
// 职责：确保 BepInEx 和无头服务器基础文件可用，并返回缺失依赖状态。
// 使用：前端点击“准备环境”时调用；会先确保 BepInEx 可用，再写入 steam_appid.txt 并返回缺失的 Nebula 依赖。
// 边界：该方法不会自动安装 Nebula 整合包，也不会启动游戏进程。
// 逻辑流：1. 安装或确认 BepInEx => 2. BepInEx 未就绪则返回阻塞状态 => 3. 写入基础环境文件 => 4. 记录准备结果和状态观察。
func (service *HeadlessService) PrepareEnvironment() (*headlessContract.HeadlessPrepareResult, error) {
	service.operationMutex.Lock()
	defer service.operationMutex.Unlock()
	release, err := task.Acquire()
	if err != nil {
		headlessAudit.RecordHeadlessFailure("prepare", "无头服务器环境准备失败", err)
		return nil, err
	}
	defer release()
	return service.prepareEnvironment()
}

// prepareEnvironment 职责：准备基础环境；使用：持服务锁和共用模组写锁的 Prepare/Start；边界：已运行的服务器不会重复准备。
func (service *HeadlessService) prepareEnvironment() (*headlessContract.HeadlessPrepareResult, error) {
	status, err := service.inspectEnvironment()
	if err != nil {
		return nil, err
	}
	if status.ProcessRunning {
		return &headlessContract.HeadlessPrepareResult{GameDir: status.GameDir, Message: "服务器已在运行", Status: *status}, nil
	}
	if status.GameDir == "" {
		return nil, gamepath.ErrGameDirNotConfigured
	}
	bepInExResult, err := bepinexInstall.InstallAt(context.Background(), status.GameDir)
	if err != nil {
		headlessAudit.RecordHeadlessFailure("prepare", "无头服务器环境准备失败", err)
		return nil, err
	}
	if !bepInExResult.Status.Installed {
		result := &headlessContract.HeadlessPrepareResult{
			GameDir: bepInExResult.Status.GameDir,
			Message: "BepInEx 前置框架未就绪",
		}
		headlessAudit.RecordHeadlessPrepareResult(result)
		return result, nil
	}

	gameDir := bepInExResult.Status.GameDir
	if err := mutation.CheckReady(core.GLOBAL.DB, gameDir); err != nil {
		return nil, err
	}
	if err := mutation.CheckCurrentGame(gameDir); err != nil {
		return nil, err
	}
	result, err := headless.EnsureHeadlessBaseEnvironment(gameDir)
	if err != nil {
		headlessAudit.RecordHeadlessFailure("prepare", "无头服务器环境准备失败", err)
		return nil, err
	}

	headlessAudit.RecordHeadlessPrepareResult(result)
	headlessAudit.RecordHeadlessStatusObservation(result.Status, "prepare")
	return result, nil
}

// StartEnvironment 一键启动无头服务器。
// 职责：准备环境并在就绪时启动 DSPGAME.exe 无头服务器进程。
// 使用：开服页四宫格“启动”按钮调用；会先准备基础环境，再在完整就绪时启动 DSPGAME.exe 无头进程。
// 边界：该方法不会自动下载 Nebula 依赖；依赖缺失时返回阻塞状态而不是强行启动。
// 逻辑流：1. 调用 PrepareEnvironment => 2. 未就绪则返回 skipped 结果 => 3. 就绪后启动进程 => 4. 记录启动结果和状态观察。
// @MCP:tool
// @MCP:name start_headless
// @MCP:group multiplayer
// @MCP:description 启动 Nebula 无头服务器，前置条件不满足时返回现有错误
// @MCP:displayName 启动无头服务器
// @MCP:prompt 适用场景：当用户需要「启动无头服务器」相关能力时使用。
// @MCP:prompt 使用规则：启动前确认前置条件；条件不满足时按返回错误说明原因，不得声称服务器已启动。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolStartHeadless
func (service *HeadlessService) StartEnvironment() (*headlessContract.HeadlessStartResult, error) {
	service.operationMutex.Lock()
	defer service.operationMutex.Unlock()
	release, err := task.Acquire()
	if err != nil {
		headlessAudit.RecordHeadlessFailure("start", "无头服务器启动准备失败", err)
		return nil, err
	}
	defer release()
	prepareResult, err := service.prepareEnvironment()
	if err != nil {
		headlessAudit.RecordHeadlessFailure("start", "无头服务器启动准备失败", err)
		return nil, err
	}
	if prepareResult.Status.ProcessRunning || !prepareResult.Status.Ready {
		result := &headlessContract.HeadlessStartResult{
			GameDir:          prepareResult.GameDir,
			Started:          false,
			Skipped:          true,
			Message:          "开服环境未就绪，暂不启动",
			StartCommandText: prepareResult.Status.StartCommandText,
			Status:           prepareResult.Status,
		}
		if result.Status.ProcessRunning {
			result.ProcessID = result.Status.ProcessID
			result.Message = "无头服务器已在运行"
		}
		headlessAudit.RecordHeadlessStatusObservation(result.Status, "status")
		return result, nil
	}

	if err := mutation.CheckCurrentGame(prepareResult.GameDir); err != nil {
		headlessAudit.RecordHeadlessFailure("start", "无头服务器启动失败", err)
		return nil, err
	}
	result, err := headless.StartHeadlessEnvironment(prepareResult.GameDir)
	if err != nil {
		if result != nil {
			headlessAudit.RecordHeadlessStartResult(result)
			headlessAudit.RecordHeadlessStatusObservation(result.Status, "start")
		}
		headlessAudit.RecordHeadlessFailure("start", "无头服务器启动失败", err)
		return nil, err
	}

	headlessAudit.RecordHeadlessStartResult(result)
	observationSource := "start"
	if result.Skipped {
		observationSource = "status"
	}
	headlessAudit.RecordHeadlessStatusObservation(result.Status, observationSource)
	return result, nil
}

// StopEnvironment 停止正在运行的无头服务器。
// 职责：停止当前游戏目录下的 Nebula 无头服务器进程。
// 使用：开服页四宫格“停止”按钮调用；只停止当前游戏目录下确认带有 -nebula-server 参数的无头服务器进程。
// 边界：未找到可安全停止的进程时返回跳过结果，不会误关普通游戏进程。
// @MCP:tool
// @MCP:name stop_headless
// @MCP:group multiplayer
// @MCP:description 停止 Nebula 无头服务器
// @MCP:displayName 停止无头服务器
// @MCP:prompt 适用场景：当用户需要「停止无头服务器」相关能力时使用。
// @MCP:prompt 使用规则：停止前确认用户意图；按真实返回说明服务器状态。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolStopHeadless
func (service *HeadlessService) StopEnvironment() (*headlessContract.HeadlessStopResult, error) {
	service.operationMutex.Lock()
	defer service.operationMutex.Unlock()
	gameDir, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		headlessAudit.RecordHeadlessFailure("stop", "无头服务器停止失败", err)
		return nil, err
	}

	result, err := headless.StopHeadlessEnvironment(gameDir)
	if err != nil {
		headlessAudit.RecordHeadlessFailure("stop", "无头服务器停止失败", err)
		return nil, err
	}

	headlessAudit.RecordHeadlessStopResult(result)
	observationSource := "stop"
	if result.Skipped {
		observationSource = "status"
	}
	headlessAudit.RecordHeadlessStatusObservation(result.Status, observationSource)
	return result, nil
}

// inspectEnvironment 职责：提供锁内只读状态；使用：状态刷新和准备流程；边界：目录未就绪返回引导状态，配置读取失败仍返回错误。
func (service *HeadlessService) inspectEnvironment() (*headlessContract.HeadlessEnvironmentStatus, error) {
	gameDir, err := gamepath.GetConfiguredGameDir()
	if errors.Is(err, gamepath.ErrGameDirNotConfigured) {
		status := headless.BuildUnconfiguredHeadlessEnvironmentStatus()
		return &status, nil
	}
	if err != nil {
		return nil, err
	}
	status, err := headless.InspectHeadlessEnvironment(gameDir)
	if err == nil && status.Ready && !status.ProcessRunning {
		if blocked := mutation.CheckReady(core.GLOBAL.DB, gameDir); blocked != nil {
			status.Ready = false
			status.Issues = append(status.Issues, blocked.Error())
		}
	}
	return &status, err
}
