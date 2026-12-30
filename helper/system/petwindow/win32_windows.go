package petwindow

// 文件职责：声明原生宠物窗口使用的 Win32 接口和窗口类。
// 使用：宿主线程通过这些接口管理窗口、显示器和 GDI 区域。
// 边界：窗口不属于主窗，不参与任务栏、激活或应用退出决策。

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 职责：按系统目录加载 Win32 入口；使用：原生宿主；边界：无窗口或线程级共享句柄。
var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")
	ole32  = windows.NewLazySystemDLL("ole32.dll")

	coInitializeEx         = ole32.NewProc("CoInitializeEx")
	coUninitialize         = ole32.NewProc("CoUninitialize")
	peekMessage            = user32.NewProc("PeekMessageW")
	getMessage             = user32.NewProc("GetMessageW")
	postThreadMessage      = user32.NewProc("PostThreadMessageW")
	translateMessage       = user32.NewProc("TranslateMessage")
	dispatchMessage        = user32.NewProc("DispatchMessageW")
	registerClass          = user32.NewProc("RegisterClassExW")
	unregisterClass        = user32.NewProc("UnregisterClassW")
	createWindow           = user32.NewProc("CreateWindowExW")
	destroyWindow          = user32.NewProc("DestroyWindow")
	defWindowProc          = user32.NewProc("DefWindowProcW")
	setWindowPos           = user32.NewProc("SetWindowPos")
	showWindow             = user32.NewProc("ShowWindow")
	getClientRect          = user32.NewProc("GetClientRect")
	setWindowRgn           = user32.NewProc("SetWindowRgn")
	updateLayeredWindow    = user32.NewProc("UpdateLayeredWindow")
	setThreadDPIContext    = user32.NewProc("SetThreadDpiAwarenessContext")
	registerHotKey         = user32.NewProc("RegisterHotKey")
	unregisterHotKey       = user32.NewProc("UnregisterHotKey")
	enumWindows            = user32.NewProc("EnumWindows")
	getClassName           = user32.NewProc("GetClassNameW")
	getWindowThreadProcess = user32.NewProc("GetWindowThreadProcessId")
	monitorFromWindow      = user32.NewProc("MonitorFromWindow")
	enumDisplayMonitors    = user32.NewProc("EnumDisplayMonitors")
	getMonitorInfo         = user32.NewProc("GetMonitorInfoW")
	createRectRgn          = gdi32.NewProc("CreateRectRgn")
	createEllipticRgn      = gdi32.NewProc("CreateEllipticRgn")
	createPolygonRgn       = gdi32.NewProc("CreatePolygonRgn")
	combineRgn             = gdi32.NewProc("CombineRgn")
	getWindowRgn           = user32.NewProc("GetWindowRgn")
	equalRgn               = gdi32.NewProc("EqualRgn")
	createCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	deleteDC               = gdi32.NewProc("DeleteDC")
	createDIBSection       = gdi32.NewProc("CreateDIBSection")
	selectObject           = gdi32.NewProc("SelectObject")
	deleteObject           = gdi32.NewProc("DeleteObject")
)

// 职责：定义窗口消息和样式；使用：仅用于对应的 Win32 调用；边界：不向协调层暴露数值。
const (
	wmClose           = 0x0010
	wmSettingChange   = 0x001a
	wmMouseActivate   = 0x0021
	wmPointerActivate = 0x024b
	wmDisplayChange   = 0x007e
	wmDPIChanged      = 0x02e0
	wmHotKey          = 0x0312
	wmWake            = 0x8001
	wsPopup           = 0x80000000
	wsExTopmost       = 0x00000008
	wsExTransparent   = 0x00000020
	wsExToolWindow    = 0x00000080
	wsExLayered       = 0x00080000
	wsExNoRedirect    = 0x00200000
	wsExNoActivate    = 0x08000000
	// baseWindowStyle 约束两个无主窗口，均不进入任务栏或主动获取输入焦点。
	baseWindowStyle = wsExTopmost | wsExToolWindow | wsExNoActivate
	// interactiveStyle 只供 WebView2 使用，桌面大小的宿主无需额外重定向位图。
	interactiveStyle = baseWindowStyle | wsExNoRedirect
	// passiveStyle 只供无子窗口的静态球使用，由系统将鼠标交给下层进程。
	passiveStyle     = baseWindowStyle | wsExLayered | wsExTransparent
	hwndTopmost      = ^uintptr(0)
	swpNoActivate    = 0x0010
	swHide           = 0
	swShowNoActivate = 4
)

// 职责：匹配 Win32 RECT 和 POINT；使用：原生客户区和 GDI 轮廓；边界：单位为实体像素。
type winRect struct{ Left, Top, Right, Bottom int32 }

// 职责：匹配 Win32 POINT 或 SIZE；使用：原生位置和位图尺寸；边界：均为有符号物理像素。
type winPoint struct{ X, Y int32 }

// 职责：匹配 Win32 MSG；使用：STA 消息循环；边界：参数按指针宽度对齐。
type winMessage struct {
	window         uintptr
	message        uint32
	wparam, lparam uintptr
	time           uint32
	point          winPoint
	private        uint32
}

// 职责：匹配 WNDCLASSEXW；使用：注册本线程窗口类；边界：不设置背景画刷，保留 WebView 的透明像素。
type windowClass struct {
	size, style             uint32
	proc                    uintptr
	classExtra, windowExtra int32
	instance, icon, cursor  uintptr
	background              uintptr
	menu, name              *uint16
	smallIcon               uintptr
}

// 职责：将原生回调路由到所属 STA；使用：Run 在注册 HWND 前写入；
// 边界：映射本身线程安全，宿主状态只在所属线程访问。
var hostsByThread sync.Map

// 职责：缓存窗口回调入口；使用：注册宠物窗口类；边界：Go 运行时回调槽在进程内复用。
var windowProcedure = windows.NewCallback(petWindowProc)

// 职责：处理非激活和显示拓扑消息；使用：Win32 窗口回调；
// 边界：回调只记录意图，WebView2 操作回到 STA 消息循环执行。
func petWindowProc(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
	if value, ok := hostsByThread.Load(windows.GetCurrentThreadId()); ok {
		host := value.(*windowHost)
		switch message {
		case wmMouseActivate, wmPointerActivate:
			if hwnd == host.hwnd && host.editable() {
				return 1
			} // 仅在点击可编辑卡片时允许激活。
			return 3 // MA_NOACTIVATE / PA_NOACTIVATE
		case 0x0007: // WM_SETFOCUS
			if hwnd == host.hwnd && host.editable() {
				host.inputFocus = true
				host.wake()
			}
		case 0x0113: // WM_TIMER
			if hwnd == host.hwnd && wparam == menuFocusTimer {
				host.checkMenuForeground()
				return 0
			}
		case wmClose:
			host.manualHide()
			return 0
		case wmSettingChange, wmDisplayChange, wmDPIChanged:
			// 静态球移动跨屏时可能单独收到 DPI 消息，布局的唯一基准是交互宿主。
			if hwnd == host.hwnd {
				host.displaysChanged = true
				host.forceReflow = host.forceReflow || message != wmSettingChange
				host.wake()
			}
			if message == wmDPIChanged {
				return 0
			}
		}
	}
	result, _, _ := defWindowProc.Call(hwnd, uintptr(message), wparam, lparam)
	return result
}

// 职责：创建无边框顶层窗口；使用：首次显示请求；
// 边界：应用空窗口区域后才允许显示，避免启动阶段挡住桌面。
func (host *windowHost) createNativeWindow() error {
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &instance); err != nil {
		return hostFailure("无法获取悬浮宠物窗口模块")
	}
	host.className = windows.StringToUTF16Ptr("DysonSphereBox.PetOverlay." + host.threadName)
	class := windowClass{proc: windowProcedure, instance: uintptr(instance), name: host.className}
	class.size = uint32(unsafe.Sizeof(class))
	atom, _, _ := registerClass.Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		return hostFailure("无法注册悬浮宠物窗口")
	}
	host.instance = uintptr(instance)
	area := host.desktop.bounds
	hwnd, _, _ := createWindow.Call(interactiveStyle, uintptr(unsafe.Pointer(host.className)), 0, wsPopup,
		uintptr(area.Left), uintptr(area.Top), uintptr(area.Right-area.Left), uintptr(area.Bottom-area.Top),
		0, 0, host.instance, 0)
	if hwnd == 0 {
		return hostFailure("无法创建悬浮宠物窗口")
	}
	host.hwnd = hwnd
	return host.clearRegion()
}

// 职责：读取窗口客户区像素；使用：WebView 边界和区域映射；边界：无有效区域时返回错误。
func (host *windowHost) clientBounds() (winRect, error) {
	var rect winRect
	ok, _, _ := getClientRect.Call(host.hwnd, uintptr(unsafe.Pointer(&rect)))
	if ok == 0 || rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return winRect{}, hostFailure("无法读取悬浮宠物窗口尺寸")
	}
	return rect, nil
}
