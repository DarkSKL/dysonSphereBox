package display

// 文件职责：定义界面缩放与显示器元数据相关的前后端传输结构。
// 使用：由 service/system.DisplayService 返回给前端全局设置页与缩放组合式状态。
// 边界：仅承载面向前端的 JSON DTO，不包含持久化模型标签、屏幕探测或 WebView 操作。

// ScreenInfo 描述应用当前所在显示器的物理与逻辑分辨率信息。
// 职责：向前端展示当前显示器规格、系统缩放比例以及是否命中高分屏适配区间。
// 使用：由 PickCurrentScreen 从 Wails runtime.Screen 转换生成，挂在 State.Screen 字段中。
// 边界：探测失败或非桌面环境时尺寸字段可为 0，OSScalePercent 回退为 100。
type ScreenInfo struct {
	// PhysicalWidth 职责：记录当前显示器物理像素宽度；使用：设置页展示如 2560×1440；边界：探测失败时为 0。
	PhysicalWidth int `json:"physicalWidth"`
	// PhysicalHeight 职责：记录当前显示器物理像素高度；使用：设置页展示物理分辨率；边界：探测失败时为 0。
	PhysicalHeight int `json:"physicalHeight"`
	// LogicalWidth 职责：记录经操作系统 DPI 缩放后的逻辑像素宽度；使用：自动推荐缩放与窗口尺寸上限计算；边界：探测失败时为 0。
	LogicalWidth int `json:"logicalWidth"`
	// LogicalHeight 职责：记录经操作系统 DPI 缩放后的逻辑像素高度；使用：自动推荐缩放与窗口尺寸上限计算；边界：探测失败时为 0。
	LogicalHeight int `json:"logicalHeight"`
	// OSScalePercent 职责：记录操作系统当前显示缩放百分比（如 100/125/150/200）；使用：辅助用户区分系统缩放与应用内缩放；边界：无法推算时默认为 100。
	OSScalePercent int `json:"osScalePercent"`
	// HighDPI 职责：标记当前屏幕在逻辑分辨率下是否属于需要额外放大的高分辨率区间；使用：前端提示文案分支；边界：仅由推荐倍率是否大于 100 决定。
	HighDPI bool `json:"highDpi"`
}

// State 描述当前界面缩放配置、实际生效倍率与显示器状态快照。
// 职责：让前端在启动、切换档位和跨屏移动后同步展示完整、一致的缩放状态。
// 使用：由 DisplayService 的查询、保存与自动同步方法返回。
// 边界：Mode 仅取 "auto" 或固定预设百分比字符串；NativeSupported 为 false 时前端需给出降级提示。
type State struct {
	// Mode 职责：记录持久化配置模式（"auto" 或 "100"/"115"/"125"/"150"/"175"/"200"）；使用：驱动设置页当前选中档位；边界：空配置归一化为 "auto"。
	Mode string `json:"mode"`
	// EffectivePercent 职责：记录当前实际生效的界面缩放百分比；使用：驱动设置页读数、快捷步进起点与标题提示；边界：始终落在允许预设范围内。
	EffectivePercent int `json:"effectivePercent"`
	// RecommendedPercent 职责：记录针对当前显示器自动推荐的缩放百分比；使用：自动模式生效值与设置页推荐标记；边界：无法探测屏幕时回退为 100。
	RecommendedPercent int `json:"recommendedPercent"`
	// Presets 职责：提供可选固定缩放百分比列表；使用：前端渲染预设档位按钮与快捷键步进序列；边界：始终按升序排列。
	Presets []int `json:"presets"`
	// NativeSupported 职责：标识当前宿主是否支持原生 WebView2 缩放因子控制；使用：前端判断是否已生效原生缩放或处于预览/非支持环境；边界：仅反映当前进程宿主能力。
	NativeSupported bool `json:"nativeSupported"`
	// Screen 职责：携带当前所在显示器的分辨率与系统缩放元数据；使用：设置页展示当前屏幕状态与推荐依据；边界：屏幕信息不可用时各尺寸字段为 0。
	Screen ScreenInfo `json:"screen"`
}
