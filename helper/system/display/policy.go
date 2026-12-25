package display

// 文件职责：提供界面缩放模式归一化、高分辨率屏幕自动推荐倍率与启动窗口尺寸推导等纯策略辅助函数。
// 使用：由 service/system.DisplayService 与 ConfigurationService 在校验配置、解析屏幕和冷启动适配时调用。
// 边界：保持无平台强依赖的纯计算逻辑，不读写数据库、不直接调用 Win32/WebView2 接口。

import (
	"math"
	"strconv"
	"strings"

	systemConstant "DysonSphereBox/constant/system"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// NormalizeMode 校验并归一化界面缩放配置值。
// 职责：将用户输入或数据库中的原始字符串归一为 "auto" 或合法预设百分比字符串。
// 使用：读取数据库配置、服务层写入配置及配置接口兜底校验时调用。
// 边界：空字符串视为 "auto"；允许带 "%" 后缀与首尾空白；非预设值返回 valid=false 且不自动猜测。
func NormalizeMode(raw string) (mode string, fixedPercent int, valid bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, systemConstant.DisplayScaleModeAuto) {
		return systemConstant.DisplayScaleModeAuto, 0, true
	}
	trimmed = strings.TrimSuffix(trimmed, "%")
	trimmed = strings.TrimSpace(trimmed)
	percent, err := strconv.Atoi(trimmed)
	if err != nil {
		return "", 0, false
	}
	for _, preset := range systemConstant.DisplayScalePresets() {
		if preset == percent {
			return strconv.Itoa(preset), preset, true
		}
	}
	return "", 0, false
}

// RecommendPercent 根据显示器逻辑分辨率推导适合高分辨率玩家的默认界面缩放百分比。
// 职责：以逻辑短边衡量实际 CSS 像素密度，为 2K/4K/5K 未充分放大屏幕提供与 1080p 接近的舒适阅读尺度。
// 使用：自动模式计算目标倍率以及设置页展示推荐档位时调用。
// 边界：已开启高系统 DPI（如 4K@200% 逻辑 1920×1080）或常规 1080p 屏幕均返回 100%，避免叠加过缩放；
// 超宽屏（如 3440×1440）按短边 1440 归入 125%，竖屏同样按短边判定；非法尺寸回退 100%。
func RecommendPercent(logicalWidth int, logicalHeight int) int {
	if logicalWidth <= 0 || logicalHeight <= 0 {
		return systemConstant.DefaultDisplayScalePercent
	}
	shortEdge := logicalWidth
	if logicalHeight < shortEdge {
		shortEdge = logicalHeight
	}
	switch {
	case shortEdge >= 2500:
		return 200
	case shortEdge >= 2000:
		return 175
	case shortEdge >= 1650:
		return 150
	case shortEdge >= 1300:
		return 125
	default:
		return systemConstant.DefaultDisplayScalePercent
	}
}

// ResolveEffectivePercent 根据模式与当前屏幕推荐倍率计算最终生效百分比。
// 职责：将 "auto" 或固定模式映射为安全范围内的整数缩放百分比。
// 使用：DisplayService 计算目标 WebView 缩放倍率与构造 State 时调用。
// 边界：非合法模式回退为自动推荐值；返回值始终裁剪在 MinDisplayScalePercent 与 MaxDisplayScalePercent 之间。
func ResolveEffectivePercent(mode string, recommendedPercent int) int {
	normalizedMode, fixedPercent, valid := NormalizeMode(mode)
	target := recommendedPercent
	if valid && normalizedMode != systemConstant.DisplayScaleModeAuto {
		target = fixedPercent
	}
	if target < systemConstant.MinDisplayScalePercent {
		return systemConstant.MinDisplayScalePercent
	}
	if target > systemConstant.MaxDisplayScalePercent {
		return systemConstant.MaxDisplayScalePercent
	}
	return target
}

// PickCurrentScreen 从 Wails 返回的全部显示器中提取应用当前所在屏幕信息。
// 职责：优先选择 IsCurrent 屏幕，缺失时回退主屏与首屏，并换算物理/逻辑分辨率及系统缩放比例。
// 使用：DisplayService 查询和同步显示状态时调用。
// 边界：切片为空时返回零尺寸且 OSScalePercent=100 的兜底 ScreenInfo，不返回错误。
// 逻辑流：1. 按 IsCurrent > IsPrimary > 首项挑选目标屏幕 => 2. 提取物理与逻辑尺寸（缺省字段互为兜底） => 3. 计算系统 DPI 缩放百分比 => 4. 标记高分屏状态。
func PickCurrentScreen(screens []runtime.Screen) ScreenInfo {
	if len(screens) == 0 {
		return ScreenInfo{OSScalePercent: systemConstant.DefaultDisplayScalePercent}
	}
	selected := screens[0]
	foundCurrent := false
	for _, screen := range screens {
		if screen.IsCurrent {
			selected = screen
			foundCurrent = true
			break
		}
	}
	if !foundCurrent {
		for _, screen := range screens {
			if screen.IsPrimary {
				selected = screen
				break
			}
		}
	}

	physicalW, physicalH := selected.PhysicalSize.Width, selected.PhysicalSize.Height
	logicalW, logicalH := selected.Size.Width, selected.Size.Height
	if physicalW <= 0 || physicalH <= 0 {
		physicalW, physicalH = selected.Width, selected.Height
	}
	if logicalW <= 0 || logicalH <= 0 {
		logicalW, logicalH = physicalW, physicalH
	}
	if physicalW <= 0 || physicalH <= 0 {
		physicalW, physicalH = logicalW, logicalH
	}

	osScalePercent := systemConstant.DefaultDisplayScalePercent
	if logicalW > 0 && physicalW > 0 {
		computed := int(math.Round(float64(physicalW) * 100.0 / float64(logicalW)))
		if computed >= 50 && computed <= 500 {
			osScalePercent = computed
		}
	}

	return ScreenInfo{
		PhysicalWidth:  physicalW,
		PhysicalHeight: physicalH,
		LogicalWidth:   logicalW,
		LogicalHeight:  logicalH,
		OSScalePercent: osScalePercent,
		HighDPI:        RecommendPercent(logicalW, logicalH) > systemConstant.DefaultDisplayScalePercent,
	}
}

// ComputeStartupWindowSize 计算高分屏缩放启用时冷启动窗口应调整的目标逻辑尺寸。
// 职责：按启动缩放倍率等比放大默认窗口尺寸，避免高分屏初始 1024×768 窗口在放大后内部可视区过窄。
// 使用：应用启动阶段在窗口仍为默认未最大化状态且启动缩放大于 100% 时调用。
// 边界：结果严格限制在显示器逻辑尺寸的 88% 宽与 86% 高以内（为任务栏预留安全余量），且不低于基准尺寸；无需调整时 changed=false。
func ComputeStartupWindowSize(baseWidth int, baseHeight int, zoomPercent int, logicalWidth int, logicalHeight int) (width int, height int, changed bool) {
	if baseWidth <= 0 || baseHeight <= 0 || zoomPercent <= systemConstant.DefaultDisplayScalePercent {
		return baseWidth, baseHeight, false
	}
	if logicalWidth <= 0 || logicalHeight <= 0 {
		return baseWidth, baseHeight, false
	}

	targetW := int(math.Round(float64(baseWidth) * float64(zoomPercent) / 100.0))
	targetH := int(math.Round(float64(baseHeight) * float64(zoomPercent) / 100.0))

	maxW := int(math.Floor(float64(logicalWidth) * 0.88))
	maxH := int(math.Floor(float64(logicalHeight) * 0.86))
	if targetW > maxW {
		targetW = maxW
	}
	if targetH > maxH {
		targetH = maxH
	}
	if targetW < baseWidth {
		targetW = baseWidth
	}
	if targetH < baseHeight {
		targetH = baseHeight
	}
	return targetW, targetH, targetW > baseWidth || targetH > baseHeight
}
