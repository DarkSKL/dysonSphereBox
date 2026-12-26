package petwindow

// 文件职责：在宠物 STA 上启动、隔离并释放 WebView2。
// 使用：原生宿主首次请求显示时异步启动，消息循环负责后续脚本执行。
// 边界：使用已有依赖的低层绑定，避开 Chromium 包装层发生错误时的进程级退出。

import (
	"errors"
	"os"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// 职责：持有当前页面的 COM 引用；使用：在宿主 STA 上创建并关闭；
// 边界：资料目录每次启动隔离，不共享主窗 WebView2 配置。
type petBrowser struct {
	// closed 在停止接收异步回调后才释放 COM 引用，避免迟到回调重新创建子窗。
	closed bool
	// process 只请求等待权限，关闭后短暂等待独立浏览器释放资料目录。
	process     windows.Handle
	host        *windowHost
	profile     string
	html        string
	documentURI string
	environment *edge.ICoreWebView2Environment
	controller  *edge.ICoreWebView2Controller
	view        *edge.ICoreWebView2
	denied      *edge.ICoreWebView2WebResourceResponse
}

// 职责：向已有 COM 桥声明同形的回调；使用：WebView2 异步完成和页面事件；
// 边界：各类事件以独立 IID 注册，WebView2 持有的引用由 COM 桥管理。
type webEvent[T any] interface {
	invoke(uintptr, unsafe.Pointer) uintptr
	eventKind(T)
}

// 职责：标记各 COM 回调接口；使用：与 WebView2 IID 对应；边界：标记只用于类型系统。
type controllerCompleted struct{}
type navigationStarting struct{}
type newWindowRequested struct{}
type webResourceRequested struct{}
type permissionRequested struct{}
type webMessageReceived struct{}
type processFailed struct{}

// 职责：绑定事件实现；使用：将 Go 回调交给 COM 桥；
// 边界：事件参数只在 WebView2 的回调期间有效。
type webCallback[T any] func(uintptr, unsafe.Pointer) uintptr

// 职责：转交事件参数；使用：COM 入口；边界：由各事件实现解读参数。
func (callback webCallback[T]) invoke(sender uintptr, args unsafe.Pointer) uintptr {
	return callback(sender, args)
}

// 职责：限定回调接口类型；使用：区分 IID；边界：无运行时行为。
func (webCallback[T]) eventKind(T) {}

// 职责：为指定 IID 注册回调；使用：包初始化；边界：整个进程每个接口只注册一次。
func registerWebEvent[T any](iid string) {
	combridge.RegisterVTable[combridge.IUnknown, webEvent[T]](iid,
		func(this, sender uintptr, args unsafe.Pointer) uintptr {
			return combridge.Resolve[webEvent[T]](this).invoke(sender, args)
		})
}

// 职责：注册宿主使用的 WebView2 接口；使用：COM 桥；边界：IID 对应公开 Win32 COM 接口。
func init() {
	registerWebEvent[controllerCompleted]("{6c4819f3-c9b7-4260-8127-c9f5bde7f68c}")
	registerWebEvent[navigationStarting]("{9adbe429-f36d-432b-9ddc-f8881fbd76e3}")
	registerWebEvent[newWindowRequested]("{d4c185fe-c81c-4989-97af-2d3fa7ab5651}")
	registerWebEvent[webResourceRequested]("{ab00b74c-15f1-4646-80e8-e76341d25d71}")
	registerWebEvent[permissionRequested]("{15e1c6a3-c72a-4df3-91d7-d097fbec6bfd}")
	registerWebEvent[webMessageReceived]("{57213f19-00e6-49fa-8e07-898ea01ecbd2}")
	registerWebEvent[processFailed]("{79e0aea4-990b-42d9-aa1d-0fcc2e5bc7f1}")
}

// 职责：安装 WebView2 事件并交还临时引用；使用：导航之前；
// 边界：窗口关闭时由控制器释放事件持有的引用。
func addWebEvent[T any](view *edge.ICoreWebView2, slot int, callback webCallback[T]) error {
	object := combridge.New[webEvent[T]](callback)
	defer object.Close()
	var token int64
	pointer := unsafe.Pointer(view)
	status, _, _ := comMethod(pointer, slot).Call(uintptr(pointer), object.Ref(), uintptr(unsafe.Pointer(&token)))
	if int32(status) < 0 {
		return windows.Errno(status)
	}
	return nil
}

// 职责：读取 edge 未公开的 COM 方法；使用：已声明的 Win32 接口槽位；
// 边界：只访问基础接口中固定的 vtable 位置，不依赖浏览器版本或可选扩展接口。
func comMethod(pointer unsafe.Pointer, slot int) edge.ComProc {
	table := *(*unsafe.Pointer)(pointer)
	return *(*edge.ComProc)(unsafe.Add(table, slot*int(unsafe.Sizeof(uintptr(0)))))
}

// 职责：限制自包含 HTML 的加载能力；使用：NavigateToString 前；
// 边界：脚本和样式需内联，图片或字体只可用内嵌数据。
func offlineHTML(source string) string {
	const policy = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; form-action 'none'; base-uri 'none'">`
	source = strings.TrimLeft(source, "\ufeff \t\r\n")
	if len(source) >= len("<!doctype") && strings.EqualFold(source[:len("<!doctype")], "<!doctype") {
		if offset := strings.IndexByte(source, '>'); offset >= 0 {
			return source[:offset+1] + policy + source[offset+1:]
		}
	}
	return "<!doctype html>" + policy + source
}

// 职责：开始隔离的 WebView2 环境；使用：宿主首次显示；
// 边界：只读调用方提供的可信 HTML，错误不返回文件路径或系统账户信息。
func (browser *petBrowser) start(load func() (string, error)) error {
	source, err := load()
	if err != nil || len(source) > (2<<20)-1024 || strings.TrimSpace(source) == "" ||
		!utf8.ValidString(source) || strings.IndexByte(source, 0) >= 0 ||
		strings.Contains(source, "<!-- PET_SCRIPT -->") || strings.Contains(source, "<!-- PET_STYLE -->") {
		return hostFailure("无法读取悬浮宠物页面")
	}
	profile, err := os.MkdirTemp("", "dsbox-pet-")
	if err != nil {
		return hostFailure("无法创建悬浮宠物的临时 WebView2 资料目录")
	}
	browser.profile = profile
	browser.html = offlineHTML(source)
	if err := createEnvironment(browser); err != nil {
		return hostFailure("无法启动悬浮宠物的 WebView2 运行时")
	}
	return nil
}

// 职责：请求子窗口控制器；使用：环境完成回调；
// 边界：检查 HRESULT 并保留环境引用；控制器回调由 COM 桥管理。
func (browser *petBrowser) environmentCompleted(status uintptr, result unsafe.Pointer) uintptr {
	if browser.closed {
		return 0
	}
	if int32(status) < 0 || result == nil {
		browser.host.fail("无法初始化悬浮宠物的 WebView2 环境")
		return 0
	}
	environment := (*edge.ICoreWebView2Environment)(result)
	combridge.IUnknownFromPointer(result).AddRef()
	browser.environment = environment
	handler := combridge.New[webEvent[controllerCompleted]](webCallback[controllerCompleted](browser.controllerCompleted))
	defer handler.Close()
	const createController = 3 // ICoreWebView2Environment::CreateCoreWebView2Controller
	hr, _, _ := comMethod(result, createController).Call(uintptr(result), browser.host.hwnd, handler.Ref())
	if int32(hr) < 0 {
		browser.host.fail("无法创建悬浮宠物的 WebView2 控制器")
	}
	return 0
}

// 职责：接收控制器并排队配置；使用：WebView2 完成回调；
// 边界：首次导航及执行脚本均在回调结束后进行。
func (browser *petBrowser) controllerCompleted(status uintptr, result unsafe.Pointer) uintptr {
	if browser.closed {
		if int32(status) >= 0 && result != nil {
			closeController(result)
		}
		return 0
	}
	if int32(status) < 0 || result == nil {
		browser.host.fail("无法初始化悬浮宠物的 WebView2 控制器")
		return 0
	}
	controller := (*edge.ICoreWebView2Controller)(result)
	controller.AddRef()
	browser.controller = controller
	browser.host.configureBrowser = true
	browser.host.wake()
	return 0
}

// 职责：配置透明背景和隔离策略后导航；使用：STA 消息循环；
// 边界：任一关键设置失败即停止宿主，页面始终在约束下执行。
func (browser *petBrowser) configure() error {
	if err := browser.controller.PutIsVisible(false); err != nil {
		return err
	}
	transparent := browser.controller.GetICoreWebView2Controller2()
	if transparent == nil {
		return hostFailure("WebView2 透明背景不可用")
	}
	defer releaseCOM(unsafe.Pointer(transparent))
	if err := transparent.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{}); err != nil {
		return err
	}
	drop := browser.controller.GetICoreWebView2Controller4()
	if drop == nil {
		return hostFailure("WebView2 无法禁用外部拖入")
	}
	defer releaseCOM(unsafe.Pointer(drop))
	if err := drop.PutAllowExternalDrop(false); err != nil {
		return err
	}
	view, err := browser.controller.GetCoreWebView2()
	if err != nil {
		return err
	}
	browser.view = view
	if err := browser.configureSettings(); err != nil {
		return err
	}
	if err := browser.configureEvents(); err != nil {
		return err
	}
	if err := browser.resize(); err != nil {
		return err
	}
	html := browser.html
	browser.html = ""
	return view.NavigateToString(html)
}

// 职责：关闭默认菜单、调试、对话框和主机对象；
// 使用：首次导航前；边界：保留页面自己的按钮、输入和 WebMessage。
func (browser *petBrowser) configureSettings() error {
	settings, err := browser.view.GetSettings()
	if err != nil {
		return err
	}
	defer releaseCOM(unsafe.Pointer(settings))
	if err := settings.PutIsWebMessageEnabled(true); err != nil {
		return err
	}
	for _, disable := range []func(bool) error{
		settings.PutAreDefaultContextMenusEnabled,
		settings.PutAreDevToolsEnabled,
		settings.PutAreDefaultScriptDialogsEnabled,
		settings.PutAreHostObjectsAllowed,
		settings.PutIsZoomControlEnabled,
		settings.PutIsStatusBarEnabled,
		settings.PutIsBuiltInErrorPageEnabled,
	} {
		if err := disable(false); err != nil {
			return err
		}
	}
	if accelerators := settings.GetICoreWebView2Settings3(); accelerators != nil {
		defer releaseCOM(unsafe.Pointer(accelerators))
		// 当前绑定的便捷方法传入了 bool 地址，COM 这里需要按值传入 FALSE。
		status, _, _ := accelerators.Vtbl.PutAreBrowserAcceleratorKeysEnabled.Call(uintptr(unsafe.Pointer(accelerators)), 0)
		if int32(status) < 0 {
			return windows.Errno(status)
		}
	}
	return nil
}

// 职责：阻止访问外部资源、新窗口、权限和后续导航；使用：搭配离线页面的 CSP；
// 边界：只允许 NavigateToString 发起的首个内嵌文档导航，后续网页请求导航全部取消。
func (browser *petBrowser) configureEvents() error {
	const (
		addNavigationStarting   = 7
		addPermissionRequested  = 23
		addProcessFailed        = 25
		addWebMessageReceived   = 34
		addNewWindowRequested   = 44
		addWebResourceRequested = 55
		navigationGetURI        = 3
		navigationPutCancel     = 8
		newWindowPutHandled     = 6
		permissionPutState      = 7
	)
	var err error
	browser.denied, err = browser.environment.CreateWebResourceResponse(nil, 403, "Forbidden", "Content-Length: 0")
	if err != nil {
		return err
	}
	for _, filter := range []string{"http://*", "https://*", "file://*"} {
		if err := browser.view.AddWebResourceRequestedFilter(filter, 0); err != nil {
			return err
		}
	}
	return errors.Join(
		addWebEvent(browser.view, addNavigationStarting, webCallback[navigationStarting](func(_ uintptr, raw unsafe.Pointer) uintptr {
			var uri *uint16
			status, _, _ := comMethod(raw, navigationGetURI).Call(uintptr(raw), uintptr(unsafe.Pointer(&uri)))
			defer windows.CoTaskMemFree(unsafe.Pointer(uri))
			if int32(status) >= 0 && browser.documentURI == "" {
				document := windows.UTF16PtrToString(uri)
				if document == "about:blank" || strings.HasPrefix(document, "data:text/html") {
					browser.documentURI = document
					return 0
				}
			}
			status, _, _ = comMethod(raw, navigationPutCancel).Call(uintptr(raw), 1)
			return status
		})),
		addWebEvent(browser.view, addNewWindowRequested, webCallback[newWindowRequested](func(_ uintptr, raw unsafe.Pointer) uintptr {
			status, _, _ := comMethod(raw, newWindowPutHandled).Call(uintptr(raw), 1)
			return status
		})),
		addWebEvent(browser.view, addWebResourceRequested, webCallback[webResourceRequested](func(_ uintptr, raw unsafe.Pointer) uintptr {
			if err := (*edge.ICoreWebView2WebResourceRequestedEventArgs)(raw).PutResponse(browser.denied); err != nil {
				browser.host.fail("无法阻止悬浮宠物页面访问外部资源")
				return uintptr(windows.E_FAIL)
			}
			return 0
		})),
		addWebEvent(browser.view, addPermissionRequested, webCallback[permissionRequested](func(_ uintptr, raw unsafe.Pointer) uintptr {
			status, _, _ := comMethod(raw, permissionPutState).Call(uintptr(raw), uintptr(edge.CoreWebView2PermissionStateDeny))
			return status
		})),
		addWebEvent(browser.view, addWebMessageReceived, webCallback[webMessageReceived](browser.receiveMessage)),
		addWebEvent(browser.view, addProcessFailed, webCallback[processFailed](func(_ uintptr, raw unsafe.Pointer) uintptr {
			if browser.closed {
				return 0
			}
			// GPU 和辅助进程由 WebView2 自动恢复，主进程或主文档失效时才退出宿主。
			kind, err := (*edge.ICoreWebView2ProcessFailedEventArgs)(raw).GetProcessFailedKind()
			if err != nil || kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_BROWSER_PROCESS_EXITED ||
				kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_RENDER_PROCESS_EXITED ||
				kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_RENDER_PROCESS_UNRESPONSIVE {
				browser.host.fail("悬浮宠物的 WebView2 渲染进程异常")
			}
			return 0
		})),
	)
}

// 职责：接收可信页面发送的字符串；使用：WebView2 回调；
// 边界：协议解析不触发脚本调用，执行交给 STA 消息循环。
func (browser *petBrowser) receiveMessage(_ uintptr, raw unsafe.Pointer) uintptr {
	if browser.closed || raw == nil {
		return 0
	}
	args := (*edge.ICoreWebView2WebMessageReceivedEventArgs)(raw)
	source, err := args.GetSource()
	if err != nil || browser.documentURI == "" || (source != "about:blank" && source != browser.documentURI) {
		return 0
	}
	value, err := args.TryGetWebMessageAsString()
	if err == nil {
		browser.host.receive(value)
		browser.host.wake()
	}
	return 0
}

// 职责：隐藏控制器并缩小闲置绘制面；使用：收回宠物或静态分层窗口接管后；
// 边界：不销毁页面状态，恢复前重新按宿主所在的虚拟桌面设置实际边界。
func (browser *petBrowser) pause() error {
	if err := browser.controller.PutIsVisible(false); err != nil {
		return hostFailure("无法暂停悬浮宠物页面")
	}
	// 缩小只用于释放闲置的绘制面，失败时控制器已不可见，不阻断下次恢复。
	_ = browser.controller.PutBounds(edge.Rect{Right: 1, Bottom: 1})
	return nil
}

// 职责：按 HWND 客户区同步控制器大小；使用：初始化及显示拓扑变化；
// 边界：沿用控制器默认 DPI 跟踪，不修改主进程 DPI 配置。
func (browser *petBrowser) resize() error {
	area, err := browser.host.clientBounds()
	if err != nil {
		return err
	}
	if err := browser.controller.PutBounds(edge.Rect(area)); err != nil {
		return err
	}
	return browser.controller.NotifyParentWindowPositionChanged()
}

// 职责：关闭 WebView2 和其事件订阅；使用：正常退出或迟到的控制器回调；边界：不释放借用的回调参数。
func closeController(controller unsafe.Pointer) {
	const closeSlot = 24 // ICoreWebView2Controller::Close
	comMethod(controller, closeSlot).Call(uintptr(controller))
}

// 职责：释放 WebView2 COM 引用；使用：上下文退出和初始化失败；
// 边界：先阻止迟到回调，再关闭控制器和页面，进程句柄只用于等待独立目录解锁。
func (browser *petBrowser) close() {
	if browser.closed {
		return
	}
	browser.closed = true
	browser.html = ""
	browser.documentURI = ""
	// 早退时控制器刚刚完成创建，尚未执行 configure。只取得本次视图以读取等待句柄，不导航页面。
	if browser.controller != nil && browser.view == nil {
		browser.view, _ = browser.controller.GetCoreWebView2()
	}
	if browser.view != nil {
		const getBrowserPID = 37 // ICoreWebView2::get_BrowserProcessId
		var pid uint32
		view := unsafe.Pointer(browser.view)
		status, _, _ := comMethod(view, getBrowserPID).Call(uintptr(view), uintptr(unsafe.Pointer(&pid)))
		if int32(status) >= 0 && pid != 0 && pid != windows.GetCurrentProcessId() {
			browser.process, _ = windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
		}
	}
	if browser.controller != nil {
		closeController(unsafe.Pointer(browser.controller))
	}
	releaseCOM(unsafe.Pointer(browser.view))
	releaseCOM(unsafe.Pointer(browser.controller))
	releaseCOM(unsafe.Pointer(browser.denied))
	releaseCOM(unsafe.Pointer(browser.environment))
	browser.view, browser.controller, browser.denied, browser.environment = nil, nil, nil, nil
}

// 职责：清理本次创建的独立资料目录；使用：STA 释放 COM 后；
// 边界：不终止浏览器进程、不扫描其他目录，限时等待以免阻塞主窗退出。
func (browser *petBrowser) cleanupProfile() {
	// 只消费本次创建的目录和等待句柄。所有尝试在 Run 返回前完成，不依赖退出后的后台任务。
	profile, process := browser.profile, browser.process
	browser.profile, browser.process = "", 0
	deadline := time.Now().Add(500 * time.Millisecond)
	if process != 0 {
		defer windows.CloseHandle(process)
		_, _ = windows.WaitForSingleObject(process, 450)
	}
	if profile == "" {
		return
	}
	for os.RemoveAll(profile) != nil && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
}

// 职责：释放默认包装器未暴露的 IUnknown 引用；
// 使用：对应 COM API 交来的所有权；边界：忽略空指针。
func releaseCOM(pointer unsafe.Pointer) {
	if pointer != nil {
		combridge.IUnknownFromPointer(pointer).Release()
	}
}
