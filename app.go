package main

// 文件职责：维护 Wails 应用启动与服务绑定入口。
// 使用：由桌面应用启动流程调用，用于初始化后端并运行前端宿主。
// 边界：不实现具体业务流程，不定义数据库模型或前端组件。

import (
	boxAPI "DysonSphereBox/apiDefinition/boxServer"
	marketAPI "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/constant/logging"
	systemConstant "DysonSphereBox/constant/system"
	"DysonSphereBox/core/diagnostics"
	"DysonSphereBox/core/requestcache"
	logStore "DysonSphereBox/helper/system/logging"
	appUpdater "DysonSphereBox/helper/updater"
	"DysonSphereBox/service"
	"DysonSphereBox/service/system/petoverlay"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"DysonSphereBox/core"
	communityHelper "DysonSphereBox/helper/community"
	marketHelper "DysonSphereBox/helper/market"
	"DysonSphereBox/helper/modDependence/engine/task"
	systemHelper "DysonSphereBox/helper/system"
	accountHelper "DysonSphereBox/helper/system/account"
	"DysonSphereBox/helper/system/deeplink"
	environmentService "DysonSphereBox/service/environment"
	"DysonSphereBox/utils/dysonsphere"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// databaseTemplate 是首次启动时复制到运行目录的 SQLite 模板库。
// 职责：提供应用首次启动时创建本地数据库的嵌入式模板内容。
// 使用：App.startup 调用 core.InitDatabase 时传入。
// 边界：只用于初始化数据库文件，后续读写都通过 core.GLOBAL.DB。
//
//go:embed app.db
var databaseTemplate []byte

// App 是 Wails 应用根绑定结构。
// 职责：保存运行时上下文，并承载必须依赖 Wails runtime 的窗口级能力。
// 使用：main.go 将 App 与业务服务一起绑定给 Wails，前端只调用这里的窗口级能力。
// 边界：业务服务通过 service 包注册，App 只保留生命周期和系统对话框这类运行时胶水。
type App struct {
	// pet 职责：托管悬浮协调器；使用：数据库就绪后启动；边界：只在真正退出时回收。
	pet petoverlay.Lifecycle
	// stopCommunityWarmup 职责：回收社区观察者；使用：shutdown；边界：初始化失败时为空。
	stopCommunityWarmup func()
	resourceSyncDone    chan struct{}
	// databaseReady 在本次进程的 SQLite 迁移结束后关闭，让首屏配置读取同步于初始化。
	databaseReady chan struct{}
	// 职责：保存 Wails runtime 上下文，供目录选择器等窗口级 API 使用。
	// 使用：startup 初始化后由 App 方法读取。
	// 边界：不得在业务 helper 或 service 中直接依赖该字段。
	ctx context.Context
	// deepLinkMu 保护启动前后回调共用的待消费槽位及读取窗口上下文的同步边界。
	deepLinkMu sync.Mutex
	// pendingDeepLinks 在前端就绪前按序保存多个启动请求，每次绑定调用消费一个。
	pendingDeepLinks []*deeplink.Target
}

// NewApp 创建 Wails 应用根绑定结构。
// 职责：构造应用根绑定对象并保持初始上下文为空。
// 使用：main.go 启动时创建一次，并与 service.RegisterServices 一起绑定给前端。
// 边界：不初始化数据库、不读取配置、不创建业务服务实例。
func NewApp() *App {
	app := &App{databaseReady: make(chan struct{})}
	accountHelper.ConfigureSessionRuntime(app.databaseReady, func(reason, message string) {
		runtime.EventsEmit(app.ctx, systemConstant.AccountSessionRuntimeEvent, reason, message)
	})
	return app
}

// startup 在 Wails 启动时初始化全局基础设施。
// 职责：保存 runtime context、初始化数据库，并执行启动恢复任务。
// 使用：Wails 框架在应用启动后自动调用一次。
// 边界：按恢复依赖调度启动任务，安装及环境业务仍由相应模块实现。
func (a *App) startup(ctx context.Context) {
	defer diagnostics.CapturePanic("backend.startup")
	target := a.parseDeepLink(os.Args[1:], "startup")
	a.deepLinkMu.Lock()
	a.ctx = ctx
	if target != nil {
		// 冷启动参数先于可能已到达的二次启动参数。
		a.pendingDeepLinks = append([]*deeplink.Target{target}, a.pendingDeepLinks...)
	}
	if len(a.pendingDeepLinks) > 0 {
		target = a.pendingDeepLinks[0]
	}
	a.deepLinkMu.Unlock()
	core.GLOBAL.RuntimeContext = ctx
	if target != nil {
		diagnostics.Default.Record(logging.Entry{
			Action: "接收桌面分享深链", Level: logging.Info, Source: "backend.deeplink",
			Reason: "冷启动参数包含合法分享协议", Namespace: "system.deeplink.received",
			Handler: logging.System, Data: map[string]interface{}{"source": "startup"},
		})
		runtime.EventsEmit(ctx, systemConstant.DeepLinkRuntimeEvent, target)
	}
	// 独立开发实例通过启动参数测试深链，系统 dsbox 协议由常规桌面实例注册。
	if devSingleInstanceSuffix() == "" {
		go a.registerDeepLinkProtocol()
	}

	accountHelper.ConfigureCacheUpdates(func(update requestcache.Update) {
		runtime.EventsEmit(ctx, systemConstant.CacheUpdatedRuntimeEvent, update)
	})
	err := accountHelper.ServerRequests().Loader.LoadAll(append(boxAPI.Endpoints(), marketAPI.Endpoints()...)...)
	if err == nil {
		err = core.InitDatabase(databaseTemplate)
	}
	if err == nil {
		service.ServiceGroupApp.SystemServiceGroup.ApplyStartupDisplayScale(ctx)
		a.pet.Start(ctx, assets)
	}
	close(a.databaseReady)
	if err == nil {
		service.ServiceGroupApp.SystemServiceGroup.StartNotifications(ctx, func(key, event string) {
			runtime.EventsEmit(ctx, systemConstant.NotificationRuntimeEvent, key, event)
		})
		a.stopCommunityWarmup = communityHelper.StartWarmup(ctx)
	}
	if err != nil {
		diagnostics.Default.Record(logging.Entry{Action: "初始化客户端基础设施失败", Level: logging.Fatal, Source: "backend.startup", Reason: "请求目录、数据库、迁移或服务器配置初始化返回错误", Namespace: "system.lifecycle.initializeFailed", Handler: logging.System, Data: map[string]interface{}{"error": diagnostics.ErrorData(err), "result": "failed"}})
		panic(fmt.Errorf("init client infrastructure: %w", err))
	}
	if err := logStore.MigrateLegacy(core.GLOBAL.DB); err != nil {
		diagnostics.Default.Record(logging.Entry{Action: "迁移历史日志失败", Level: logging.Error, Source: "backend.logging", Reason: "旧日志转换返回错误，旧表仍保留", Namespace: "system.logging.migrationFailed", Handler: logging.System, Data: map[string]interface{}{"error": diagnostics.ErrorData(err)}})
	}
	if err := logStore.Start(core.GLOBAL.DB); err != nil {
		diagnostics.Default.Record(logging.Entry{Action: "重建日志索引失败", Level: logging.Error, Source: "backend.logging", Reason: "文件回放返回错误，仍可读取文件证据", Namespace: "system.logging.indexFailed", Handler: logging.System, Data: map[string]interface{}{"error": diagnostics.ErrorData(err)}})
	}
	a.resourceSyncDone = make(chan struct{})
	environmentManagerService := environmentService.EnvironmentManagerService{}
	if _, err := environmentManagerService.RecoverInterruptedOperations(); err != nil {
		systemHelper.RecordFailure("system", "recovery", "environment", "恢复环境操作失败", err, nil)
		close(a.resourceSyncDone)
		return
	}
	go a.syncLocalResources(ctx, func() {
		runtime.EventsEmit(ctx, systemConstant.ResourceSilentSyncedEvent)
	})
}

// syncLocalResources 职责：在启动恢复后独立核验市场导入记录和本地资源状态。
// 使用：startup 在后台调用，完成后通过 notify 通知资源页刷新。
// 边界：失败只记诊断，取消或两步均失败时不通知；退出时始终释放关闭流程的等待。
// 逻辑流：1. 等待启动窗口 => 2. 核验市场索引 => 3. 即使市场失败也复核环境 => 4. 至少一步成功则通知。
func (a *App) syncLocalResources(ctx context.Context, notify func()) {
	defer close(a.resourceSyncDone)
	timer := time.NewTimer(400 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	if ctx.Err() != nil {
		return
	}
	marketErr := marketHelper.SyncAllImportRecords()
	if ctx.Err() != nil {
		return
	}
	if marketErr != nil {
		systemHelper.RecordFailure("system", "resourceSync", "market", "静默核验市场导入记录失败", marketErr, nil)
	}
	envErr := environmentService.ReconcileLocalResourceStates(ctx)
	if ctx.Err() != nil {
		return
	}
	if envErr != nil {
		systemHelper.RecordFailure("system", "resourceSync", "environment", "静默复核本地资源状态失败", envErr, nil)
	}
	if ctx.Err() == nil && (marketErr == nil || envErr == nil) {
		notify()
	}
}

// ConsumePendingDeepLink 职责：取出一个尚未交付的论坛或资源市场分享深链。
// 使用：前端安装事件监听后拉取；边界：槽位为空返回 nil，已取出的目标只交付一次。
func (a *App) ConsumePendingDeepLink() *deeplink.Target {
	a.deepLinkMu.Lock()
	defer a.deepLinkMu.Unlock()
	if a.ctx == nil || len(a.pendingDeepLinks) == 0 {
		return nil
	}
	target := a.pendingDeepLinks[0]
	a.pendingDeepLinks[0] = nil
	a.pendingDeepLinks = a.pendingDeepLinks[1:]
	return target
}

// onSecondInstanceLaunch 唤醒主窗口并通知前端取出经校验的分享深链。
// 边界：窗口尚未初始化时缓冲目标，之后由前端主动消费。
func (a *App) onSecondInstanceLaunch(data options.SecondInstanceData) {
	target := a.parseDeepLink(data.Args, "secondInstance")
	a.deepLinkMu.Lock()
	if target != nil {
		a.pendingDeepLinks = append(a.pendingDeepLinks, target)
	}
	ctx := a.ctx
	a.deepLinkMu.Unlock()
	if ctx == nil {
		return
	}
	if runtime.WindowIsMinimised(ctx) {
		runtime.WindowUnminimise(ctx)
	}
	runtime.WindowShow(ctx)
	if target != nil {
		diagnostics.Default.Record(logging.Entry{
			Action: "接收桌面分享深链", Level: logging.Info, Source: "backend.deeplink",
			Reason: "单实例回调收到合法分享协议", Namespace: "system.deeplink.received",
			Handler: logging.System, Data: map[string]interface{}{"source": "secondInstance"},
		})
		runtime.EventsEmit(ctx, systemConstant.DeepLinkRuntimeEvent, target)
	}
}

// parseDeepLink 提取合法启动目标；诊断只记录来源与参数位置。
func (a *App) parseDeepLink(args []string, source string) *deeplink.Target {
	return deeplink.FirstTarget(args, func(position int) {
		diagnostics.Default.Record(logging.Entry{
			Action: "忽略无效深链", Level: logging.Warn, Source: "backend.deeplink",
			Reason: "启动参数不符合分享协议", Namespace: "system.deeplink.invalidURI",
			Handler: logging.System, Data: map[string]interface{}{"source": source, "position": position},
		})
	})
}

// registerDeepLinkProtocol 刷新便携版协议处理路径；失败只写诊断。
func (a *App) registerDeepLinkProtocol() {
	defer diagnostics.CapturePanic("backend.deeplink")
	exePath, err := os.Executable()
	if err == nil {
		err = deeplink.RegisterWindowsProtocol(exePath)
	}
	if err != nil {
		diagnostics.Default.Record(logging.Entry{
			Action: "无法注册桌面分享协议", Level: logging.Warn, Source: "backend.deeplink",
			Reason: "当前用户协议设置未能刷新", Namespace: "system.deeplink.registrationFailed",
			Handler: logging.System, Data: map[string]interface{}{"error": diagnostics.ErrorData(err)},
		})
	}
}

// beforeClose 职责：在所有正常退出入口交接更新；使用：Wails OnBeforeClose 调用；边界：下载中保留窗口；交接失败明确提示并正常退出，保留当前程序。
func (a *App) beforeClose(ctx context.Context) bool {
	if err := service.ServiceGroupApp.SystemServiceGroup.UpdateService.PrepareAppExitUpdate(); err != nil {
		busy := errors.Is(err, appUpdater.ErrUpdateInProgress)
		title := "本次更新未安装"
		if busy {
			title = "暂时无法退出"
		}
		_, _ = runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
			Type: runtime.WarningDialog, Title: title, Message: err.Error(), Buttons: []string{"确定"},
		})
		return busy
	}
	return false
}

// shutdown 在 Wails 退出时释放联机连接与数据库等基础设施资源。
// 职责：优雅断开多人联机、关闭通知与工厂任务，并关闭数据库连接释放应用级基础设施。
// 使用：Wails 框架在应用退出时自动调用。
// 边界：多人联机断开限时等待避免阻塞退出；关闭失败只记录诊断日志，避免退出流程二次 panic。
func (a *App) shutdown(ctx context.Context) {
	a.pet.Stop()
	accountHelper.ConfigureCacheUpdates(nil)
	service.ServiceGroupApp.SystemServiceGroup.StopNotifications()
	// 先取消 AI 助手运行中的会话与后台任务，再关闭业务基础设施。
	func() {
		defer diagnostics.CapturePanic("backend.shutdown.agent")
		service.ServiceGroupApp.AgentServiceGroup.AgentService.Shutdown()
	}()
	disconnectDone := make(chan struct{})
	go func() {
		defer close(disconnectDone)
		defer diagnostics.CapturePanic("backend.shutdown.multiplayer")
		service.ServiceGroupApp.MultiplayerServiceGroup.MultiplayerService.Disconnect()
	}()
	select {
	case <-disconnectDone:
	case <-time.After(2 * time.Second):
		diagnostics.Default.Record(logging.Entry{Action: "等待多人联机断开超时", Level: logging.Warn, Source: "backend.shutdown", Reason: "联机控制链路未在关闭期限内完成断开", Namespace: "multiplayer.session.shutdown", Handler: logging.System})
	}
	accountHelper.StopServerRequests()
	if a.stopCommunityWarmup != nil {
		a.stopCommunityWarmup()
	}
	if a.resourceSyncDone != nil {
		select {
		case <-a.resourceSyncDone:
		case <-time.After(time.Second):
		}
	}
	cleanupContext, cancelCleanup := context.WithTimeout(context.Background(), 3*time.Second)
	if err := service.ServiceGroupApp.SeedServiceGroup.ReleaseResources(cleanupContext); err != nil {
		systemHelper.RecordFailure("seed", "search", "shutdown", "等待地图种子扫描退出失败", err, nil)
	}
	if err := service.ServiceGroupApp.FactoryServiceGroup.ReleaseResources(cleanupContext); err != nil {
		diagnostics.Default.Record(logging.Entry{Action: "等待工厂生成退出超时", Level: logging.Error, Source: "backend.shutdown", Reason: "候选计算未在关闭期限内退出", Namespace: "factory.generation.shutdown", Handler: logging.System, Data: map[string]interface{}{"error": diagnostics.ErrorData(err)}})
	}
	cancelCleanup()
	drainContext, cancelDrain := context.WithTimeout(context.Background(), 5*time.Second)
	if err := task.Drain(drainContext); err != nil {
		systemHelper.RecordFailure("system", "recovery", "modInstallDrain", "等待模组任务退出超时", err, nil)
	}
	cancelDrain()
	logStore.Stop()
	if err := core.CloseDatabase(); err != nil {
		diagnostics.Default.Record(logging.Entry{Action: "关闭数据库失败", Level: logging.Error, Source: "backend.shutdown", Reason: "数据库关闭返回错误", Namespace: "system.database.closeFailed", Handler: logging.System, Data: map[string]interface{}{"error": diagnostics.ErrorData(err)}})
	}
	diagnostics.Default.EndSession()
}

// SelectDysonSphereDirectory 打开系统目录选择器并保存戴森球计划游戏目录。
// 职责：通过 Wails 目录选择器读取用户选择，归一化为游戏目录后写入配置并记录日志。
// 使用：前端需要用户手动选择游戏目录时调用；选择成功后写入配置并记录操作日志。
// 边界：用户取消选择时返回空路径且不视为错误；无法归一化为游戏目录时返回原路径但不写入配置。
func (a *App) SelectDysonSphereDirectory() (string, error) {
	if a.ctx == nil {
		err := fmt.Errorf("app context is not initialized")
		systemHelper.RecordGamePathFailure("selectGamePath", "用户选择游戏目录失败", err, "")
		return "", err
	}

	dirPath, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择戴森球计划安装目录",
	})
	if err != nil || dirPath == "" {
		if err == nil {
			return dirPath, nil
		}
		systemHelper.RecordGamePathFailure("selectGamePath", "用户选择游戏目录失败", err, dirPath)
		return dirPath, err
	}

	normalizedDirPath := dysonsphere.NormalizeDir(dirPath)
	if normalizedDirPath == "" {
		return dirPath, nil
	}

	if core.GLOBAL.Configure == nil || core.GLOBAL.Configure.GameStartFilePath == nil {
		err := fmt.Errorf("configure is not initialized")
		systemHelper.RecordGamePathFailure("selectGamePath", "用户选择游戏目录失败", err, normalizedDirPath)
		return "", err
	}
	previousPath, readErr := core.GLOBAL.Configure.GameStartFilePath.Get()
	if err := core.GLOBAL.Configure.GameStartFilePath.Set(normalizedDirPath); err != nil {
		systemHelper.RecordGamePathFailure("selectGamePath", "用户选择游戏目录失败", err, normalizedDirPath)
		return "", err
	}

	if readErr != nil || dysonsphere.NormalizeDir(previousPath) != normalizedDirPath {
		systemHelper.RecordGamePathSuccess("selectGamePath", "用户已选择游戏目录", normalizedDirPath, "manual")
	}
	return normalizedDirPath, nil
}
