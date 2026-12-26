//go:build !windows

package petoverlay

// 文件职责：为非 Windows 构建提供宠物主窗空实现。
// 使用：协调器正常返回不支持状态供主前端显示。
// 边界：非 Windows 下不打开悬浮宿主或恢复任意窗口。

// petMainWindow 职责：提供主窗观察占位；使用：协调器跨平台编译；边界：非 Windows 下不持有句柄。
type petMainWindow struct{}

// supported 职责：报告当前平台不提供悬浮窗口；使用：生成主前端状态；边界：其他盒子功能照常运行。
func (*petMainWindow) supported() bool { return false }

// sample 职责：提供主窗状态占位；使用：协调器读取；边界：非 Windows 下总是未知。
func (*petMainWindow) sample() petMainWindowState { return petMainWindowUnknown }
