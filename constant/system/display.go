package system

// 文件职责：集中定义界面缩放配置键、预设档位与启动窗口基准常量。
// 使用：由 core/configure、helper/system/display、service/system 与审计配置共用，避免魔法字符串与分散档位定义。
// 边界：只声明稳定的显示缩放常量，不包含屏幕探测、WebView 缩放执行或配置持久化逻辑。

// 显示缩放配置定位常量组。
// 职责：统一界面缩放偏好在系统配置表中的分组、键名与默认自动模式标识。
// 使用：core.Configure、DisplayService、ConfigurationService 与审计过滤共同引用。
// 边界：修改键名会影响存量用户偏好读取，新增模式需同步更新预设校验逻辑。
const (
	// DisplayScaleConfigGroup 是界面缩放偏好在系统配置表中的分组名。
	// 职责：定位 System 配置分组。
	// 使用：初始化 ConfigUnit 与配置读写校验时引用。
	// 边界：属于公开系统偏好分组，不属于账号私有配置。
	DisplayScaleConfigGroup = "System"
	// DisplayScaleConfigKey 是界面缩放偏好在系统配置表中的键名。
	// 职责：持久化用户选择的自动或固定缩放档位。
	// 使用：core.Configure.DisplayScale 与 DisplayService 读写配置时引用。
	// 边界：仅保存 "auto" 或预设百分比字符串，不存储浮点小数或屏幕尺寸。
	DisplayScaleConfigKey = "DisplayScale"
	// DisplayScaleModeAuto 表示根据当前显示器逻辑分辨率自动推荐缩放比例。
	// 职责：作为未配置或恢复默认时的缺省模式值。
	// 使用：配置归一化、设置页“自动”档位与 Ctrl+0 重置时使用。
	// 边界：不直接表示固定倍率，实际倍率需结合当前显示器分辨率实时推导。
	DisplayScaleModeAuto = "auto"
)

// 显示缩放范围与启动窗口基准常量组。
// 职责：约束允许的缩放百分比边界，并提供冷启动默认窗口尺寸基准。
// 使用：helper/system/display 校验档位、推导默认缩放以及按缩放比例放大初始窗口时引用。
// 边界：默认窗口尺寸须与 main.go 中 Wails options.App 的 Width/Height 保持一致。
const (
	// DefaultDisplayScalePercent 是无法识别屏幕或常规 1080p 屏幕下的默认缩放百分比。
	// 职责：提供 100% 基准倍率。
	// 使用：屏幕检测不可用或常规分辨率回退时返回。
	// 边界：不得小于 MinDisplayScalePercent。
	DefaultDisplayScalePercent = 100
	// MinDisplayScalePercent 是界面缩放允许的最小百分比。
	// 职责：约束缩放下界，避免常规屏幕被误缩至不可读。
	// 使用：缩放值归一化与 WebView 缩放前安全裁剪时引用。
	// 边界：对应预设档位首项 100%。
	MinDisplayScalePercent = 100
	// MaxDisplayScalePercent 是界面缩放允许的最大百分比。
	// 职责：约束缩放上界，避免极端倍率导致窗口内布局无法操作。
	// 使用：缩放值归一化与 WebView 缩放前安全裁剪时引用。
	// 边界：对应预设档位末项 200%。
	MaxDisplayScalePercent = 200
	// DefaultStartupWindowWidth 是应用默认启动窗口的逻辑宽度（与 main.go 保持一致）。
	// 职责：为高分屏启动自适应窗口尺寸提供基准宽度。
	// 使用：冷启动判定窗口仍为默认尺寸并按缩放倍率放大时引用。
	// 边界：只作为基准常量，不强制覆盖用户手动调整后的窗口大小。
	DefaultStartupWindowWidth = 1024
	// DefaultStartupWindowHeight 是应用默认启动窗口的逻辑高度（与 main.go 保持一致）。
	// 职责：为高分屏启动自适应窗口尺寸提供基准高度。
	// 使用：冷启动判定窗口仍为默认尺寸并按缩放倍率放大时引用。
	// 边界：只作为基准常量，不强制覆盖用户手动调整后的窗口大小。
	DefaultStartupWindowHeight = 768
)

// DisplayScalePresets 定义面向高分辨率玩家的固定缩放百分比预设档位。
// 职责：提供后端校验、自动推导对齐与前端分档展示共用的唯一档位顺序表。
// 使用：通过只读切片复制返回给调用方，避免被外部原地修改。
// 边界：按升序排列，调整档位需同步检查自动推荐阈值与快捷键步进体验。
var displayScalePresets = []int{100, 115, 125, 150, 175, 200}

// DisplayScalePresets 返回界面缩放预设百分比列表的副本。
// 职责：安全暴露预设档位给服务层、辅助层和前端 DTO，防止共享底层数组被篡改。
// 使用：DisplayService 组装状态快照与 policy 校验输入值时调用。
// 边界：始终返回升序正整数切片副本。
func DisplayScalePresets() []int {
	result := make([]int, len(displayScalePresets))
	copy(result, displayScalePresets)
	return result
}
