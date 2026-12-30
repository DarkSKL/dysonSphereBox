package petwindow

// 文件职责：为非激活悬浮窗口提供菜单外部点击和前台窗口变化通知。
// 使用：仅在页面菜单展开期间由 STA 宿主管理。
// 边界：不拦截全局输入，不保存鼠标轨迹，不主动激活窗口。

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// 职责：加载焦点监听所需 Win32 接口；使用：菜单监听；边界：只在宿主线程调用。
var (
	setMenuHook        = user32.NewProc("SetWindowsHookExW")
	removeMenuHook     = user32.NewProc("UnhookWindowsHookEx")
	nextMenuHook       = user32.NewProc("CallNextHookEx")
	getMenuForeground  = user32.NewProc("GetForegroundWindow")
	setMenuTimer       = user32.NewProc("SetTimer")
	stopMenuTimer      = user32.NewProc("KillTimer")
	pointInMenuRegion  = gdi32.NewProc("PtInRegion")
	menuMouseCallback  = windows.NewCallback(menuMouseProc)
	getMenuCursor      = user32.NewProc("GetCursorPos")
	getMenuButtonState = user32.NewProc("GetAsyncKeyState")
)

// 职责：区分菜单焦点定时器；使用：原生窗口消息；边界：与其他定时器标识隔离。
const menuFocusTimer = 173

// 职责：接收低级鼠标按下；使用：只在回调内读取 MSLLHOOKSTRUCT 首字段 POINT；边界：不保留系统指针，原样传给后续钩子。
func menuMouseProc(code, message uintptr, data *winPoint) uintptr {
	if int32(code) >= 0 && data != nil && (message == 0x0201 || message == 0x0204 || message == 0x0207 || message == 0x020b) {
		if value, ok := hostsByThread.Load(windows.GetCurrentThreadId()); ok {
			host := value.(*windowHost)
			if host.menuFocus {
				if host.outsideMenuPoint(*data) {
					host.outsideMenu = true
					host.wake()
				}
			}
		}
	}
	result, _, _ := nextMenuHook.Call(0, code, message, uintptr(unsafe.Pointer(data)))
	return result
}

// 职责：判断鼠标是否在实际窗口区域外；使用：鼠标监听和定时器降级；边界：区域读取失败时保留菜单。
func (host *windowHost) outsideMenuPoint(point winPoint) bool {
	region, _, _ := createRectRgn.Call(0, 0, 0, 0)
	if region == 0 {
		return false
	}
	defer deleteObject.Call(region)
	kind, _, _ := getWindowRgn.Call(host.hwnd, region)
	bounds := host.desktop.bounds
	inside, _, _ := pointInMenuRegion.Call(region, uintptr(point.X-bounds.Left), uintptr(point.Y-bounds.Top))
	return kind != 0 && inside == 0
}

// 职责：检测切换前台窗口；使用：菜单定时器；边界：允许悬浮窗继续保持非激活。
func (host *windowHost) checkMenuForeground() {
	foreground, _, _ := getMenuForeground.Call()
	if host.menuFocus && host.menuMouseHook == 0 {
		for _, key := range []uintptr{1, 2, 4, 5, 6} {
			down, _, _ := getMenuButtonState.Call(key)
			if down&0x8000 != 0 {
				var point winPoint
				ok, _, _ := getMenuCursor.Call(uintptr(unsafe.Pointer(&point)))
				if ok != 0 && host.outsideMenuPoint(point) {
					host.outsideMenu = true
				}
				break
			}
		}
	}
	if host.menuFocus && foreground != 0 && foreground != host.menuForeground && foreground != host.hwnd {
		host.outsideMenu = true
	}
}

// 职责：按菜单当前状态启停监听及发送收起通知；使用：消息循环推进；边界：隐藏、穿透和退出时释放监听。
func (host *windowHost) syncMenuFocus() {
	if host.outsideMenu {
		host.outsideMenu = false
		host.menuFocus = false
		if host.pageVisible && !host.passthrough {
			_ = host.browser.view.ExecuteScript("window.dispatchEvent(new Event('dsbox-pet-outside'))", nil)
		}
	}
	if !host.menuFocus || !host.pageVisible || host.passthrough {
		host.stopMenuFocus()
		return
	}
	if !host.menuFocusActive {
		host.menuFocusActive = true
		host.menuForeground, _, _ = getMenuForeground.Call()
		host.menuMouseHook, _, _ = setMenuHook.Call(14, menuMouseCallback, host.instance, 0)
		setMenuTimer.Call(host.hwnd, menuFocusTimer, 100, 0)
	}
}

// 职责：解除鼠标监听和焦点定时器；使用：菜单收起与宿主关闭；边界：可重复调用。
func (host *windowHost) stopMenuFocus() {
	if host.menuMouseHook != 0 {
		removeMenuHook.Call(host.menuMouseHook)
		host.menuMouseHook = 0
	}
	if host.menuFocusActive && host.hwnd != 0 {
		stopMenuTimer.Call(host.hwnd, menuFocusTimer)
	}
	host.menuFocusActive = false
	host.menuFocus = false
	host.outsideMenu = false
}
