package system

// 文件职责：提供高分辨率界面缩放状态查询、偏好保存、跨屏自动同步及冷启动适配的 Wails 业务服务。
// 使用：前端全局设置页与顶层快捷键通过 DisplayService 绑定调用；应用启动流程通过 ServiceGroup.ApplyStartupDisplayScale 调用。
// 边界：仅编排显示缩放配置读写、屏幕探测与原生缩放应用；不承载主题、页面动画或业务页面布局细节。

import (
	"context"
	"fmt"
	"sync"

	"DysonSphereBox/constant/logging"
	systemConstant "DysonSphereBox/constant/system"
	"DysonSphereBox/core"
	"DysonSphereBox/core/diagnostics"
	systemHelper "DysonSphereBox/helper/system"
	displayHelper "DysonSphereBox/helper/system/display"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// DisplayService 提供前端可调用的界面缩放与显示器适配能力。
// 职责：读取、切换并持久化界面缩放偏好，并实时同步至当前 Windows WebView2 宿主。
// 使用：全局设置页、App 启动加载、主布局快捷键及窗口跨屏回焦时通过 Wails 绑定调用。
// 边界：通过内部互斥锁串行化缩放读写与宿主应用，避免快速连按快捷键导致乱序覆盖。
type DisplayService struct {
	// DatabaseReady 由桌面入口在绑定前设置，使首屏缩放状态读取同步于数据库初始化。
	DatabaseReady <-chan struct{}
	// mu 串行化缩放偏好持久化与原生 WebView2 缩放应用，避免并发切换产生竞态。
	mu sync.Mutex
}

// waitForDatabase 使首屏 Wails 请求等待数据库迁移与配置初始化完成。
// 职责：避免前端比 startup 更早读取配置时触发未初始化错误。
// 使用：DisplayService 各公开方法进入业务逻辑前调用。
// 边界：DatabaseReady 为 nil 时直接返回，不阻塞独立测试调用。
func (service *DisplayService) waitForDatabase() {
	if service.DatabaseReady != nil {
		<-service.DatabaseReady
	}
}

// GetDisplayScaleState 返回当前界面缩放偏好、生效倍率与显示器检测信息。
// 职责：读取持久化配置与当前显示器参数，返回完整状态供前端展示与快捷步进。
// 使用：应用启动挂载与进入全局设置页时由前端调用。
// 边界：数据库中存在未知脏值时自动回退为 "auto"；查询过程不写入数据库。
// 逻辑流：1. 等待数据库就绪 => 2. 读取并归一化 System/DisplayScale => 3. 检测当前屏幕并推导推荐/生效倍率 => 4. 探测宿主原生缩放支持性并返回快照。
func (service *DisplayService) GetDisplayScaleState() (displayHelper.State, error) {
	service.waitForDatabase()
	service.mu.Lock()
	defer service.mu.Unlock()

	mode, err := service.readStoredMode()
	if err != nil {
		return displayHelper.State{}, err
	}
	return service.buildState(core.GLOBAL.RuntimeContext, mode), nil
}

// SetDisplayScale 切换并持久化界面缩放模式，立即应用到当前桌面窗口。
// 职责：校验并归一化目标模式（"auto" 或固定预设百分比），先在宿主执行原生缩放，再写回本地配置。
// 使用：用户在全局设置页点选档位、点击恢复默认或按下 Ctrl+ / Ctrl- / Ctrl+0 时调用。
// 边界：非预设值直接返回错误；原生缩放失败时不写库并记录失败审计日志，保持配置与界面一致。
// 逻辑流：1. 等待数据库就绪并校验模式 => 2. 读取当前显示器推导生效倍率 => 3. 调用 WebView2 应用原生缩放 => 4. 持久化 System/DisplayScale => 5. 返回最新状态快照。
func (service *DisplayService) SetDisplayScale(mode string) (displayHelper.State, error) {
	service.waitForDatabase()
	normalizedMode, _, valid := displayHelper.NormalizeMode(mode)
	if !valid {
		err := fmt.Errorf("不支持的界面缩放档位：%s", mode)
		systemHelper.RecordSetConfigFailure(systemConstant.DisplayScaleConfigGroup, systemConstant.DisplayScaleConfigKey, err)
		return displayHelper.State{}, err
	}

	service.mu.Lock()
	defer service.mu.Unlock()

	ctx := core.GLOBAL.RuntimeContext
	screen := service.detectCurrentScreen(ctx)
	recommended := displayHelper.RecommendPercent(screen.LogicalWidth, screen.LogicalHeight)
	effective := displayHelper.ResolveEffectivePercent(normalizedMode, recommended)

	supported, err := displayHelper.ApplyZoomFactor(ctx, float64(effective)/100.0)
	if err != nil {
		systemHelper.RecordSetConfigFailure(systemConstant.DisplayScaleConfigGroup, systemConstant.DisplayScaleConfigKey, err)
		return displayHelper.State{}, fmt.Errorf("应用界面缩放失败：%w", err)
	}

	if err := service.persistMode(normalizedMode); err != nil {
		systemHelper.RecordSetConfigFailure(systemConstant.DisplayScaleConfigGroup, systemConstant.DisplayScaleConfigKey, err)
		return displayHelper.State{}, err
	}

	return displayHelper.State{
		Mode:               normalizedMode,
		EffectivePercent:   effective,
		RecommendedPercent: recommended,
		Presets:            systemConstant.DisplayScalePresets(),
		NativeSupported:    supported,
		Screen:             screen,
	}, nil
}

// SyncAutoDisplayScale 在窗口跨显示器移动或屏幕参数变化时刷新屏幕信息，并在自动模式下同步缩放倍率。
// 职责：重新读取当前所在显示器参数；当处于 "auto" 模式时按最新推荐倍率更新 WebView2 缩放。
// 使用：窗口回焦、屏幕尺寸变化或重新打开全局设置页时由前端调用。
// 边界：手动固定档位时只刷新屏幕信息不改写用户缩放倍率；原生缩放失败只写诊断并返回当前状态错误。
// 逻辑流：1. 等待数据库就绪并读取已保存模式 => 2. 重新检测当前显示器 => 3. 仅在 auto 模式下同步原生缩放倍率 => 4. 返回最新状态快照。
func (service *DisplayService) SyncAutoDisplayScale() (displayHelper.State, error) {
	service.waitForDatabase()
	service.mu.Lock()
	defer service.mu.Unlock()

	mode, err := service.readStoredMode()
	if err != nil {
		return displayHelper.State{}, err
	}

	ctx := core.GLOBAL.RuntimeContext
	screen := service.detectCurrentScreen(ctx)
	recommended := displayHelper.RecommendPercent(screen.LogicalWidth, screen.LogicalHeight)
	effective := displayHelper.ResolveEffectivePercent(mode, recommended)

	supported := false
	if mode == systemConstant.DisplayScaleModeAuto {
		var applyErr error
		supported, applyErr = displayHelper.ApplyZoomFactor(ctx, float64(effective)/100.0)
		if applyErr != nil {
			return displayHelper.State{}, fmt.Errorf("同步自动界面缩放失败：%w", applyErr)
		}
	} else {
		_, supported, _ = displayHelper.GetZoomFactor(ctx)
	}

	return displayHelper.State{
		Mode:               mode,
		EffectivePercent:   effective,
		RecommendedPercent: recommended,
		Presets:            systemConstant.DisplayScalePresets(),
		NativeSupported:    supported,
		Screen:             screen,
	}, nil
}

// ApplyStartupDisplayScale 在应用冷启动数据库就绪后立即应用已保存或自动推荐的界面缩放。
// 职责：在首屏展示阶段同步原生 WebView2 缩放，并在高分屏默认小窗状态下等比放大初始窗口尺寸防止布局受挤压。
// 使用：仅由 app.startup 在 core.InitDatabase 成功之后调用，不暴露给前端绑定。
// 边界：任意步骤失败仅记录诊断告警，不中断应用启动；已最大化或全屏窗口绝不修改窗口尺寸。
// 逻辑流：1. 读取并归一化 System/DisplayScale => 2. 检测当前屏幕并推导生效倍率 => 3. 应用 WebView2 原生缩放 => 4. 若处于默认 1024×768 常态小窗且倍率大于 100%，等比放大并居中窗口。
func (serviceGroup *ServiceGroup) ApplyStartupDisplayScale(ctx context.Context) {
	service := &serviceGroup.DisplayService
	service.mu.Lock()
	defer service.mu.Unlock()

	mode, err := service.readStoredMode()
	if err != nil {
		diagnostics.Default.Record(logging.Entry{
			Action:    "读取启动界面缩放配置失败",
			Level:     logging.Warn,
			Source:    "backend.display",
			Reason:    "读取 System/DisplayScale 失败，已回退默认缩放",
			Namespace: "system.display.startupReadFailed",
			Handler:   logging.System,
			Data:      map[string]interface{}{"error": diagnostics.ErrorData(err)},
		})
		return
	}

	screen := service.detectCurrentScreen(ctx)
	recommended := displayHelper.RecommendPercent(screen.LogicalWidth, screen.LogicalHeight)
	effective := displayHelper.ResolveEffectivePercent(mode, recommended)

	if _, applyErr := displayHelper.ApplyZoomFactor(ctx, float64(effective)/100.0); applyErr != nil {
		diagnostics.Default.Record(logging.Entry{
			Action:    "应用启动界面缩放失败",
			Level:     logging.Warn,
			Source:    "backend.display",
			Reason:    "WebView2 控制器应用启动缩放返回错误",
			Namespace: "system.display.startupApplyFailed",
			Handler:   logging.System,
			Data: map[string]interface{}{
				"mode":             mode,
				"effectivePercent": effective,
				"error":            diagnostics.ErrorData(applyErr),
			},
		})
		return
	}

	if ctx == nil || effective <= systemConstant.DefaultDisplayScalePercent {
		return
	}
	if runtime.WindowIsMaximised(ctx) || runtime.WindowIsFullscreen(ctx) {
		return
	}
	curW, curH := runtime.WindowGetSize(ctx)
	// 仅在窗口仍维持启动默认基准尺寸时等比放大，避免干扰其他启动流程设置的窗口尺寸。
	if curW == systemConstant.DefaultStartupWindowWidth && curH == systemConstant.DefaultStartupWindowHeight {
		if targetW, targetH, changed := displayHelper.ComputeStartupWindowSize(
			curW,
			curH,
			effective,
			screen.LogicalWidth,
			screen.LogicalHeight,
		); changed {
			runtime.WindowSetSize(ctx, targetW, targetH)
			runtime.WindowCenter(ctx)
		}
	}
}

// readStoredMode 读取并归一化数据库中的界面缩放模式。
// 职责：从 core.GLOBAL.Configure.DisplayScale 读取已保存值并兜底归一化。
// 使用：DisplayService 内部读写流程共用。
// 边界：数据库无记录或存在历史非法值时统一返回 "auto"；数据库读取错误原样返回。
func (service *DisplayService) readStoredMode() (string, error) {
	unit := core.InitConfigUnit(systemConstant.DisplayScaleConfigGroup, systemConstant.DisplayScaleConfigKey)
	if core.GLOBAL.Configure != nil && core.GLOBAL.Configure.DisplayScale != nil {
		unit = core.GLOBAL.Configure.DisplayScale
	}
	raw, err := unit.Get()
	if err != nil {
		return "", err
	}
	mode, _, valid := displayHelper.NormalizeMode(raw)
	if !valid {
		return systemConstant.DisplayScaleModeAuto, nil
	}
	return mode, nil
}

// persistMode 将已归一化的缩放模式写入系统配置表。
// 职责：封装 DisplayScale 配置单元的写回逻辑。
// 使用：仅由 SetDisplayScale 在原生缩放应用成功后调用。
// 边界：只接受已校验的归一化值，不记录成功审计日志以免快捷键连按产生日志噪声。
func (service *DisplayService) persistMode(normalizedMode string) error {
	unit := core.InitConfigUnit(systemConstant.DisplayScaleConfigGroup, systemConstant.DisplayScaleConfigKey)
	if core.GLOBAL.Configure != nil && core.GLOBAL.Configure.DisplayScale != nil {
		unit = core.GLOBAL.Configure.DisplayScale
	}
	return unit.Set(normalizedMode)
}

// detectCurrentScreen 通过 Wails runtime 获取当前窗口所在显示器信息。
// 职责：安全调用 runtime.ScreenGetAll 并交给 helper 提取当前屏元数据。
// 使用：DisplayService 内部推导推荐倍率与组装状态时调用。
// 边界：上下文为空或系统接口失败时返回默认兜底 ScreenInfo，不向上抛错。
func (service *DisplayService) detectCurrentScreen(ctx context.Context) displayHelper.ScreenInfo {
	if ctx == nil {
		return displayHelper.PickCurrentScreen(nil)
	}
	screens, err := runtime.ScreenGetAll(ctx)
	if err != nil {
		return displayHelper.PickCurrentScreen(nil)
	}
	return displayHelper.PickCurrentScreen(screens)
}

// buildState 结合当前屏幕参数与宿主支持状态构建展示快照。
// 职责：统一汇总模式、生效倍率、推荐倍率、预设列表与当前显示器信息。
// 使用：GetDisplayScaleState 构造返回值时调用。
// 边界：只读探测宿主状态，不改变现有 WebView2 缩放倍率。
func (service *DisplayService) buildState(ctx context.Context, mode string) displayHelper.State {
	screen := service.detectCurrentScreen(ctx)
	recommended := displayHelper.RecommendPercent(screen.LogicalWidth, screen.LogicalHeight)
	effective := displayHelper.ResolveEffectivePercent(mode, recommended)
	_, supported, _ := displayHelper.GetZoomFactor(ctx)
	return displayHelper.State{
		Mode:               mode,
		EffectivePercent:   effective,
		RecommendedPercent: recommended,
		Presets:            systemConstant.DisplayScalePresets(),
		NativeSupported:    supported,
		Screen:             screen,
	}
}
