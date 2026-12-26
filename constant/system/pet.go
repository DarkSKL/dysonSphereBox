package system

// 文件职责：声明盒子与悬浮宠物共用的事件名、偏好键和快照上限。
// 使用：Go 协调器按约定订阅、发布并读取 System 配置。
// 边界：配置默认值、动作处理和实际可见性均由协调器决定。

// 职责：集中声明主窗事件与 System 配置键；使用：协调层同步主窗偏好；边界：工具快照不向主窗广播。
const (
	// PetCommandEvent 职责：传送主窗命令；使用：主窗发送动作和值两个字符串；边界：不接收原生窗口回执。
	PetCommandEvent = "box-pet:command"
	// PetStateEvent 职责：发布完整状态；使用：主窗订阅或请求同步；边界：只反映已确认的窗口显隐。
	PetStateEvent = "box-pet:state"
	// PetEnabledConfig 职责：记录功能开关；使用：启动时读取；边界：缺省开启，临时隐藏不改写此项。
	PetEnabledConfig = "PetOverlayEnabled"
	// PetIndependentConfig 职责：记录独立悬浮偏好；使用：主窗恢复时判断是否收回；边界：显式返回不清除偏好。
	PetIndependentConfig = "PetOverlayIndependent"
	// PetPassthroughConfig 职责：记录整窗穿透；使用：宿主注册快捷键后启用；边界：缺省关闭，注册失败则恢复交互。
	PetPassthroughConfig = "PetOverlayPassthrough"
	// PetSizeConfig 职责：记录球体尺寸档位；使用：主窗与宿主同步；边界：只写入受支持的档位，不改写工具的手动尺寸偏好。
	PetSizeConfig = "PetOverlaySize"
	// PetLargeConfig 职责：兼容旧版放大开关；使用：仅当新键缺失时读取；边界：不再写入，只有 true 映射到大档。
	PetLargeConfig = "PetOverlayLarge"
	// PetSnapshotMaxBytes 职责：限制快照为 8 KiB；使用：页面回传、配置读回和宿主首屏共用；边界：按 UTF-8 字节数计算。
	PetSnapshotMaxBytes = 8 * 1024
	// PetSnapshotConfig 职责：记录球的位置、所选工具及各工具尺寸；使用：宿主首屏恢复；边界：只存页面快照。
	PetSnapshotConfig = "PetOverlaySnapshot"
)

// 职责：统一球径档位；使用：协调层校验命令、持久化并传送给宿主；边界：具体像素由页面按 CSS 尺寸绘制。
const (
	// PetSizeSmall 职责：标识小档；使用：对应 48 CSS 像素球径；边界：工具内容随页面布局适配，手动尺寸单独记忆。
	PetSizeSmall = "small"
	// PetSizeMedium 职责：标识中档；使用：对应 64 CSS 像素球径；边界：缺省或无效配置均取此值。
	PetSizeMedium = "medium"
	// PetSizeLarge 职责：标识大档；使用：对应 88 CSS 像素球径；边界：这是最大档位。
	PetSizeLarge = "large"
)
