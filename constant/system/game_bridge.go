package system

// 文件职责：定义游戏桥状态事件名。使用：Wails 应用事件转发。边界：不承载协议编号。

// GameBridgeStatusEvent 职责：命名常驻游戏桥状态更新事件；使用：桌面宿主转发合并快照；边界：不推送完整能力目录或执行权限。
const GameBridgeStatusEvent = "gamebridge:statusUpdated"
