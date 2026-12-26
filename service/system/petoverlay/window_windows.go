package petoverlay

// 文件职责：定位本进程的 Wails 主窗并读取真实 Win32 显示状态。
// 使用：宠物协调器在后台查询状态。
// 边界：只匹配本进程的 Wails 顶层窗口，窗口操作由 Wails 统一投递至 UI 线程。

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// 职责：声明窗口观察所需 Win32 函数；使用：协调器读状态；边界：不安装主窗钩子或替换消息处理。
var (
	// petUser32 只从系统目录解析 Win32 调用。
	petUser32 = windows.NewLazySystemDLL("user32.dll")
	// petFindWindowEx 在同一个窗口类中逐一查找顶层窗口。
	petFindWindowEx = petUser32.NewProc("FindWindowExW")
	// petIsIconic 读取 Windows 实际最小化状态。
	petIsIconic = petUser32.NewProc("IsIconic")
)

// petMainWindow 职责：缓存当前进程主窗句柄；使用：协调器独占；边界：无有效句柄时保持状态未知。
type petMainWindow struct {
	hwnd windows.HWND
}

// petMainClass 职责：对应 Wails 默认窗口类；使用：定位和复核主窗；边界：与 main.go 未覆盖 WindowClassName 的配置配套。
const petMainClass = "wailsWindow"

// supported 职责：告知协调器当前平台具备桌面宿主；使用：首次读取设置；边界：实际可用性仍以 Run 的结果为准。
func (*petMainWindow) supported() bool { return true }

// matches 职责：核对顶层候选窗口的进程、类名和可见性；使用：首次搜索和缓存复核。
// 边界：不读取标题，排除其他实例、同进程工具窗和已隐藏或复用的句柄。
func (*petMainWindow) matches(hwnd windows.HWND) bool {
	if hwnd == 0 || !windows.IsWindowVisible(hwnd) {
		return false
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid != windows.GetCurrentProcessId() {
		return false
	}
	var name [32]uint16
	n, err := windows.GetClassName(hwnd, &name[0], int32(len(name)))
	return err == nil && windows.UTF16ToString(name[:n]) == petMainClass
}

// sample 职责：查询主窗实际状态；使用：协调循环和显式恢复前调用；边界：未显示或已销毁时返回未知，普通失焦不算最小化。
// 逻辑流：1. 复核缓存 => 2. 失效时跳过同名的其他实例和隐藏窗口 => 3. 仅对匹配的主窗读取最小化状态。
func (w *petMainWindow) sample() petMainWindowState {
	if !w.matches(w.hwnd) {
		className, _ := windows.UTF16PtrFromString(petMainClass)
		w.hwnd = 0
		for {
			next, _, _ := petFindWindowEx.Call(0, uintptr(w.hwnd), uintptr(unsafe.Pointer(className)), 0)
			if next == 0 || next == uintptr(w.hwnd) {
				w.hwnd = 0
				return petMainWindowUnknown
			}
			w.hwnd = windows.HWND(next)
			if w.matches(w.hwnd) {
				break
			}
		}
	}
	if iconic, _, _ := petIsIconic.Call(uintptr(w.hwnd)); iconic != 0 {
		return petMainWindowMinimised
	}
	return petMainWindowOpen
}
