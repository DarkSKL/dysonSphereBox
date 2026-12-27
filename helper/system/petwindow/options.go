package petwindow

// 文件职责：定义协调层与原生宠物窗口之间的配置和页面消息。
// 使用：由 Run 及各平台宿主共享。
// 边界：配置归协调层所有，页面消息只能发起列出的动作。

import (
	"encoding/json"
	"math"

	systemConstant "DysonSphereBox/constant/system"
)

// Options 职责：描述宠物窗口的目标状态；使用：协调层向 Run 提交完整窗口设置；
// 边界：Visible 是请求，实际窗口状态以 shown 和 hidden 为准。
type Options struct {
	// Enabled 控制宿主是否允许显示和使用快捷键。
	Enabled bool
	// Visible 请求显示窗口，关闭时保留页面实例。
	Visible bool
	// Independent 同步独立悬浮设置，由协调层决定显隐策略。
	Independent bool
	// Passthrough 请求整窗鼠标穿透，快捷键不可用时由宿主关闭。
	Passthrough bool
	// Size 同步球体小、中、大三档，未指定时使用中档，实体像素由页面布局决定。
	Size string `json:"size"`
	// Motion 同步页面动画选项，隐藏时控制器另行停止绘制。
	Motion bool
	// Expression 传递主窗的临时表情标识，不参与持久化。
	Expression string
	// Snapshot 只用于本轮首次挂载，首帧前的替换消息须保留它，后续更新留空。
	Snapshot string
}

// 职责：限制窗口桥接数据；使用：解码前校验长度；边界：页面布局仅支持有限数量的形状。
const (
	// maxMessageBytes 限制离线页面每次可发来的消息体积。
	maxMessageBytes = 64 * 1024
	// maxViewportCSS 给多屏视口和裁剪轮廓设置有限的坐标范围。
	maxViewportCSS = 1 << 16
)

// 职责：传送有效窗口设置；使用：页面就绪后以 JSON 调用接收函数；边界：快照只在首次同步时有值。
type pageState struct {
	// ShortcutShift 表明当前或最近一次选定的组合是否额外使用 Shift。
	ShortcutShift bool `json:"shortcutShift"`
	// ShortcutError 提供可直接展示的降级说明，不向页面传递系统错误。
	ShortcutError string `json:"shortcutError"`
	// Visible 指示页面是否展示，穿透模式也需要绘制一帧。
	Visible bool `json:"visible"`
	// Independent 对应协调层的独立显示偏好。
	Independent bool `json:"independent"`
	// Passthrough 仅在双键可用时通知页面停止交互。
	Passthrough bool `json:"passthrough"`
	// Size 是球体的 small、medium 或 large 档位，不改变已记忆的各工具尺寸。
	Size string `json:"size"`
	// Motion 同步主窗的动画偏好，暂停状态仍由页面处理。
	Motion bool `json:"motion"`
	// Expression 由页面按表情目录校验，未知标识恢复默认陪伴。
	Expression string `json:"expression"`
	// Snapshot 只在首次状态下发时填入保存的位置与工具信息。
	Snapshot string `json:"snapshot"`
}

// 职责：表示窗口客户区 CSS 坐标；使用：页面区域解码；边界：原生映射前校验。
type cssPoint struct {
	// X 相对于页面左缘的距离。
	X float64
	// Y 相对于页面上缘的距离。
	Y float64
}

// 职责：表示球形交互区；使用：页面区域解码；边界：半径必须为正。
type cssCircle struct {
	cssPoint
	// R 为页面当帧实际可见半径。
	R float64
}

// 职责：记录页面上报时的视口及内容轮廓；使用：映射至 HWND 实际像素；
// 边界：各图形相对同一视口，允许滑动或缩放时短暂超出边界。
type regionLayout struct {
	// Width 和 Height 是上报轮廓时的客户区 CSS 尺寸。
	Width, Height float64
	// Circles 包含宠物与展开中的轮盘。
	Circles []cssCircle
	// Polygons 包含卡片和管理菜单，圆角由页面轮廓保留。
	Polygons [][]cssPoint
}

// 职责：接收页面桥接消息；使用：按 Type 分流；边界：不同消息类型仅消费各自字段。
type pageMessage struct {
	// Type 区分就绪、轮廓和交互。
	Type string `json:"type"`
	// Action 只接受约定的窗口交互动作。
	Action string `json:"action"`
	// Value 仅供动作传递设置或快照。
	Value string `json:"value"`
	regionLayout
}

// 职责：限制快照大小及格式；使用：首屏和页面保存动作；边界：快照由前端解释，只接受有效 JSON。
func validSnapshot(value string) bool {
	return len(value) <= systemConstant.PetSnapshotMaxBytes && json.Valid([]byte(value))
}

// ValidSize 职责：严格校验球径档位；使用：协调层、配置回读和原生页面消息共用；边界：不自动修剪空白或转换大小写。
func ValidSize(value string) bool {
	return value == systemConstant.PetSizeSmall || value == systemConstant.PetSizeMedium || value == systemConstant.PetSizeLarge
}

// 职责：校验页面可发起的动作；使用：原生回传前；边界：任何其他动作与格式都被丢弃。
func validPageAction(action, value string) bool {
	switch action {
	case "restore", "hide":
		return value == ""
	case "size":
		return ValidSize(value)
	case "independent", "passthrough":
		return value == "true" || value == "false"
	case "snapshot":
		return validSnapshot(value)
	default:
		return false
	}
}

// 职责：校验页面区域和视口；使用：构造 GDI 区域之前；边界：无效集合整体丢弃。
func (layout regionLayout) valid() bool {
	// 暂停期间控制器缩为 1×1，不能把迟到的小视口轮廓放大成整屏命中区。
	if !(layout.Width > 1 && layout.Width <= maxViewportCSS &&
		layout.Height > 1 && layout.Height <= maxViewportCSS) ||
		len(layout.Circles) > 4 || len(layout.Polygons) > 8 {
		return false
	}
	for _, circle := range layout.Circles {
		if !circle.cssPoint.valid() || !(circle.R > 0 && circle.R <= maxViewportCSS) {
			return false
		}
	}
	for _, polygon := range layout.Polygons {
		if len(polygon) < 3 || len(polygon) > 96 {
			return false
		}
		for _, point := range polygon {
			if !point.valid() {
				return false
			}
		}
	}
	return true
}

// 职责：约束坐标绝对值；使用：绘制前；边界：拒绝非有限值和异常大的坐标。
func (point cssPoint) valid() bool {
	return math.Abs(point.X) <= maxViewportCSS && math.Abs(point.Y) <= maxViewportCSS
}
