package petwindow

// 文件职责：协调原生窗口线程、页面桥接及窗口显隐。
// 使用：由控制层在独立 goroutine 中调用 Run，变更时提交完整 Options。
// 边界：本包只处理原生窗口状态，恢复主窗和设置持久化由控制层执行。

import (
	"context"
	"encoding/json"
	"runtime"
	"strconv"
	"sync/atomic"
	"time"
	"unsafe"

	systemConstant "DysonSphereBox/constant/system"

	"golang.org/x/sys/windows"
)

// 职责：保存一轮宿主运行的状态；使用：STA 消息循环和该线程的 Win32、COM 回调；
// 边界：跨线程更新走独立邮箱，避免共享 HWND 或 COM 可变状态。
type windowHost struct {
	// 菜单展开期间才监听外部鼠标和前台窗口，所有句柄由 STA 线程持有。
	menuFocus       bool
	outsideMenu     bool
	menuMouseHook   uintptr
	menuForeground  uintptr
	menuFocusActive bool
	// threadID 在启动后保持不变，只允许跨线程用于投递唤醒消息。
	threadID   uint32
	threadName string
	instance   uintptr
	className  *uint16
	hwnd       uintptr
	desktop    desktopLayout
	// preferredMonitor 和 enumeratedWork 只在同步枚举期间由当前线程的回调写入。
	preferredMonitor uintptr
	enumeratedWork   []winRect
	browser          *petBrowser
	options          Options
	emit             func(string, string)
	failure          error
	// deadline 与 timeout 分阶段覆盖 WebView2 启动、页面就绪和首个有效区域。
	deadline time.Time
	timeout  *time.Timer
	// 回调仅设置变更标记，控制器与窗口的实际操作推迟到消息分派之间。
	configureBrowser bool
	displaysChanged  bool
	layoutDirty      bool
	// pageReady 为桥接握手，pageVisible 为下发的显隐目标，shown 以原生实际展示为准。
	pageReady   bool
	pageVisible bool
	shown       bool
	hasRegion   bool
	// pendingLayout 只保留最后一帧，pendingRegion 和 lastRegion 用于区分在途与已绘制的内容。
	pendingLayout *regionLayout
	pendingRegion string
	lastRegion    string
	sentState     bool
	lastState     pageState
	// passthrough 是已下发的穿透目标，原生绘制失败在本轮禁止重新开启。
	passthrough            bool
	passthroughUnavailable bool
	// shortcutRejected 避免同一次失败反复要求协调层关闭穿透。
	shortcutRejected bool
	// forceReflow 用于 DPI 已变但显示器边界未变的情况。
	forceReflow bool
	// regionInstalled 记录初始空区是否已成功提交，工作区和比对副本由宿主自行释放。
	regionInstalled        bool
	workClip, previousClip uintptr
	// nextRegion 限制原生重绘频率，末帧通过单次定时器唤醒。
	nextRegion  time.Time
	regionTimer *time.Timer
	// passiveWindow 只用于展示透传时的静态球，不挂载任何交互子窗口。
	passiveWindow uintptr
	capture       *passiveCapture
	shortcuts     shortcutPair
	// shortcutReported 首次选定时也通知协调层，以便宿主重启时更新先前显示的组合。
	shortcutReported bool
	shortcutError    string
}

// Run 职责：运行独立 Windows 悬浮宿主；使用：协调层在独立 goroutine 调用，
// 通过 updates 送入最新配置，emit 须立即返回。边界：取消或关闭更新通道后清理，
// 终态故障只经返回值交付，取消不报错，emit 只传递窗口运行期间的回执和动作。
// 逻辑流：启动 STA 和邮箱，再按需初始化窗口，执行事件循环，最后关闭控制器和原生句柄。
func Run(ctx context.Context, html func() (string, error), updates <-chan Options, emit func(string, string)) (err error) {
	if ctx.Err() != nil {
		return nil
	}
	if emit == nil {
		emit = func(string, string) {}
	}
	defer func() {
		if recover() != nil {
			err = hostFailure("悬浮宠物原生宿主异常")
		}
		if ctx.Err() != nil {
			err = nil
		} else if err != nil {
			// 所有失败出口统一收束，避免将新接入的系统错误原文带出窗口线程。
			err = hostFailure(ExitMessage(err))
		}
	}()
	if html == nil {
		return hostFailure("缺少悬浮宠物页面加载器")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := coInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
	if int32(hr) < 0 {
		return hostFailure("无法初始化悬浮宠物窗口线程")
	}
	thread := windows.GetCurrentThreadId()
	host := &windowHost{threadID: thread, threadName: strconv.FormatUint(uint64(thread), 10), emit: emit}
	defer func() {
		coUninitialize.Call()
		if host.browser != nil {
			host.browser.cleanupProfile()
		}
	}()
	if setThreadDPIContext.Find() == nil {
		if previous, _, _ := setThreadDPIContext.Call(^uintptr(3)); previous != 0 { // PER_MONITOR_AWARE_V2
			defer setThreadDPIContext.Call(previous)
		}
	}

	hostsByThread.Store(thread, host)
	defer hostsByThread.Delete(thread)
	defer host.close()

	var message winMessage
	// PeekMessage 创建线程消息队列，随后后台发送才有目标。
	peekMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, 0)
	feedCtx, stopFeed := context.WithCancel(ctx)
	var latest atomic.Pointer[Options]
	var feedClosed atomic.Bool
	feedDone := make(chan struct{})
	go func() {
		defer close(feedDone)
		defer host.wake()
		for {
			select {
			case <-feedCtx.Done():
				return
			case options, ok := <-updates:
				if !ok {
					feedClosed.Store(true)
					return
				}
				if latest.Swap(&options) == nil {
					host.wake()
				}
			}
		}
	}()
	defer func() {
		stopFeed()
		<-feedDone
	}()

	for ctx.Err() == nil && !feedClosed.Load() {
		if options := latest.Swap(nil); options != nil {
			host.setOptions(*options)
		}
		if err := host.advance(html); err != nil {
			return err
		}
		result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case -1:
			return hostFailure("悬浮宠物窗口消息队列异常")
		case 0:
			return nil
		}
		if message.window == 0 && message.message == wmHotKey {
			host.handleShortcut(message.wparam)
		} else {
			message.dispatch()
		}
	}
	return nil
}

// dispatch 职责：向本线程窗口分派消息；使用：正常消息循环和退出前等待创建回调。
// 边界：线程级唤醒和热键不交给窗口过程，退出期间不执行热键动作。
func (message *winMessage) dispatch() {
	if message.window != 0 {
		translateMessage.Call(uintptr(unsafe.Pointer(message)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(message)))
	}
}

// 职责：唤醒宿主处理排队任务；使用：更新邮箱、显示设置及初始化超时；
// 边界：跨线程只访问不可变线程 ID。
func (host *windowHost) wake() {
	postThreadMessage.Call(uintptr(host.threadID), wmWake, 0, 0)
}

// 职责：应用最新目标设置；使用：消费更新邮箱时；
// 边界：真实显隐在 advance 中统一提交，协调层是显隐请求的唯一来源。
func (host *windowHost) setOptions(options Options) {
	if !ValidSize(options.Size) {
		options.Size = systemConstant.PetSizeMedium
	}
	if !options.Enabled || !options.Passthrough {
		host.shortcutRejected = false
	}
	host.options = options
}

// 职责：记录首个不可恢复故障；使用：COM 回调或安全策略失败时；
// 边界：只在后续消息循环退出和销毁资源。
func (host *windowHost) fail(reason hostFailure) {
	if host.failure == nil {
		host.failure = reason
	}
	host.wake()
}

// 职责：推进窗口和页面状态；使用：每次消息分派之间；
// 边界：控件脚本、配置与窗口裁剪均在 COM 回调返回后执行。
func (host *windowHost) advance(load func() (string, error)) error {
	if host.failure != nil {
		return host.failure
	}
	if !host.deadline.IsZero() && !host.pageReady && !time.Now().Before(host.deadline) {
		switch {
		case host.browser.environment == nil:
			return hostFailure("悬浮宠物的 WebView2 环境启动超时")
		case host.browser.controller == nil:
			return hostFailure("悬浮宠物的 WebView2 控制器启动超时")
		}
		return hostFailure("悬浮宠物页面未能及时启动")
	}
	host.syncShortcuts()
	wanted := host.options.Enabled && host.options.Visible
	if wanted && host.browser == nil {
		desktop, err := host.readDesktop()
		if err != nil {
			return err
		}
		host.desktop = desktop
		host.layoutDirty = true
		if err := host.createNativeWindow(); err != nil {
			return err
		}
		host.browser = &petBrowser{host: host}
		if err := host.browser.start(load); err != nil {
			return err
		}
		host.expectFrame(15 * time.Second)
	}
	if host.configureBrowser {
		host.configureBrowser = false
		if err := host.browser.configure(); err != nil {
			// 保留宿主已定义的具体提示，第三方接口错误只能使用固定说明。
			if failure, ok := err.(hostFailure); ok {
				return failure
			}
			return hostFailure("无法配置悬浮宠物的 WebView2 页面")
		}
	}
	if host.displaysChanged {
		host.displaysChanged = false
		if host.hwnd != 0 {
			if err := host.updateDesktop(); err != nil {
				return err
			}
		}
	}
	if host.browser == nil || host.browser.view == nil {
		return nil
	}
	if err := host.syncPage(wanted); err != nil {
		return err
	}
	host.syncMenuFocus()
	return nil
}

// 职责：处理已验证来源的页面消息；使用：WebView2 字符串桥接；
// 边界：仅记录布局和转发动作，回调内不执行脚本。
func (host *windowHost) receive(raw string) {
	if raw == "" || len(raw) > maxMessageBytes || raw == host.pendingRegion {
		return
	}
	if raw == host.lastRegion {
		// 一帧之内离开后又回到原位置时，撤销中间尚未绘制的轮廓。
		host.pendingLayout, host.pendingRegion = nil, ""
		return
	}
	var message pageMessage
	if json.Unmarshal([]byte(raw), &message) != nil {
		return
	}
	switch message.Type {
	case "ready":
		if !host.pageReady {
			host.pageReady = true
			host.expectFrame(0)
		}
	case "menu-focus":
		host.menuFocus = message.Value == "true" && host.pageReady && host.pageVisible && !host.passthrough
	case "regions":
		if host.pageReady && host.pageVisible && !host.passthrough && message.regionLayout.valid() {
			host.pendingLayout = &message.regionLayout
			host.pendingRegion = raw
		}
	case "action":
		if !host.pageReady || !validPageAction(message.Action, message.Value) {
			return
		}
		if message.Action == "hide" {
			host.manualHide()
		} else if host.pageVisible || message.Action == "snapshot" {
			host.emit(message.Action, message.Value)
		}
	}
}

// 职责：设置单次启动或首帧截止时间；使用：开始导航、显示及模式切换；边界：收到有效轮廓或隐藏后立即撤销。
func (host *windowHost) expectFrame(wait time.Duration) {
	if host.timeout != nil {
		host.timeout.Stop()
		host.timeout = nil
	}
	host.deadline = time.Time{}
	if wait > 0 {
		host.deadline = time.Now().Add(wait)
		host.timeout = time.AfterFunc(wait, host.wake)
	}
}

// 职责：切换页面、静态球和隐藏三种状态；使用：STA 消息分派后；
// 边界：先清空命中再显示交互宿主，穿透模式只展示静态分层窗口，失败时自动恢复交互。
// 逻辑流：同步控制器和布局 => 下发状态 => 等待有效轮廓或取样 => 报告实际显隐。
func (host *windowHost) syncPage(wanted bool) error {
	if !host.pageReady {
		return nil
	}
	passive := wanted && host.options.Passthrough && host.shortcuts.visibility && host.shortcuts.passthrough && host.shortcutError == ""
	refresh := host.pageVisible != wanted || host.passthrough != passive ||
		wanted && (host.layoutDirty || passive && host.lastState.Size != host.options.Size)
	if refresh {
		host.resetPassive()
		host.pageVisible, host.passthrough = wanted, passive
		if err := host.clearRegion(); err != nil {
			return err
		}
		if wanted {
			if err := host.browser.resize(); err != nil {
				return hostFailure("无法调整悬浮宠物页面尺寸")
			}
			if err := host.browser.controller.PutIsVisible(true); err != nil {
				return hostFailure("无法显示悬浮宠物页面")
			}
			showWindow.Call(host.hwnd, swShowNoActivate)
			host.expectFrame(5 * time.Second)
		} else {
			host.expectFrame(0)
			showWindow.Call(host.hwnd, swHide)
			host.reportShown(false)
		}
	}
	// 启动中途被收回时页面从未切为可见，也要归还全尺寸绘制面。
	pause := !wanted && (refresh || !host.sentState)
	if err := host.sendState(); err != nil {
		return err
	}
	if pause {
		return host.browser.pause()
	}
	if !wanted {
		return nil
	}
	expired := !host.deadline.IsZero() && !time.Now().Before(host.deadline)
	if !passive {
		if expired && host.pendingLayout == nil {
			return hostFailure("悬浮宠物页面未返回可见区域")
		}
		return host.flushRegions()
	}
	if host.passiveWindow != 0 {
		return nil
	}
	if expired || !host.capturePassive() {
		host.resetPassive()
		host.passthroughUnavailable = true
		host.syncShortcuts()
		host.wake()
		return nil
	}
	if host.passiveWindow != 0 {
		host.capture = nil
		showWindow.Call(host.hwnd, swHide)
		if err := host.browser.pause(); err != nil {
			return err
		}
		host.reportShown(true)
	}
	return nil
}

// 职责：去重真实可见回执；使用：有效区域或静态球完成后；边界：请求显示不能代替真正显示。
func (host *windowHost) reportShown(shown bool) {
	if shown && host.timeout != nil {
		host.expectFrame(0)
	}
	if host.shown != shown {
		host.shown = shown
		if shown {
			host.emit("shown", "")
		} else {
			host.emit("hidden", "")
		}
	}
}

// 职责：回收独立的穿透窗口；使用：隐藏、显示拓扑更新及退出时；边界：不影响主 WebView2。
func (host *windowHost) resetPassive() {
	if host.capture != nil && host.capture.timer != nil {
		host.capture.timer.Stop()
	}
	host.capture = nil
	if host.passiveWindow != 0 {
		destroyWindow.Call(host.passiveWindow)
		host.passiveWindow = 0
	}
}

// 职责：传送页面设置和可选的布局数据；使用：页面 ready 后；
// 边界：快照只作为初值。工作区坐标归一化至虚拟桌面宿主。
func (host *windowHost) sendState() error {
	if !host.pageReady {
		return nil
	}
	options := host.options
	state := pageState{
		Visible: host.pageVisible, Independent: options.Independent,
		Passthrough: host.passthrough, Size: options.Size, Motion: options.Motion, Expression: options.Expression,
		ShortcutShift: host.shortcuts.shift, ShortcutError: host.shortcutError,
	}
	if host.sentState && host.lastState == state && !host.layoutDirty {
		return nil
	}
	if !host.sentState && validSnapshot(options.Snapshot) {
		state.Snapshot = options.Snapshot
	}
	payload, err := json.Marshal(struct {
		pageState
		WorkAreas []workArea `json:"workAreas,omitempty"`
	}{state, host.desktop.workAreas()})
	if err != nil {
		return hostFailure("无法编码悬浮宠物设置")
	}
	script := "window.__dsboxPetReceive?.(" + string(payload) + ")"
	if err := host.browser.view.ExecuteScript(script, nil); err != nil {
		return hostFailure("无法同步悬浮宠物页面状态")
	}
	state.Snapshot = ""
	host.lastState, host.sentState, host.layoutDirty = state, true, false
	return nil
}

// drainStartup 职责：在父窗口和 STA 仍有效时收齐已发起的异步创建回调。
// 使用：只在首次创建尚未完成的早退路径调用；边界：不再推进配置、导航、显示或热键，正常退出不等待。
// 逻辑流：1. 排除未开始或已完成的创建 => 2. 限时分派本线程消息 => 3. 交由 close 统一释放控制器。
func (host *windowHost) drainStartup() {
	if host.timeout == nil || host.browser == nil || host.browser.controller != nil || host.pageReady {
		return
	}
	const removeMessage = 1 // PM_REMOVE
	deadline := time.Now().Add(400 * time.Millisecond)
	var message winMessage
	for host.browser.controller == nil && host.failure == nil && time.Now().Before(deadline) {
		if ok, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, removeMessage); ok != 0 {
			message.dispatch()
		} else {
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// 职责：收起宿主并释放资源；使用：退出 STA 消息循环时；
// 边界：只清理本次运行创建的资料目录、快捷键、控制器和窗口。
func (host *windowHost) close() {
	host.stopMenuFocus()
	if host.timeout != nil {
		host.timeout.Stop()
	}
	if host.regionTimer != nil {
		host.regionTimer.Stop()
	}
	host.resetPassive()
	host.releaseClip()
	host.shortcuts.release(unregisterShortcut)
	if host.hwnd != 0 {
		showWindow.Call(host.hwnd, swHide)
	}
	host.reportShown(false)
	if host.browser != nil {
		host.drainStartup()
		host.browser.close()
	}
	if host.hwnd != 0 {
		destroyWindow.Call(host.hwnd)
	}
	if host.instance != 0 {
		unregisterClass.Call(uintptr(unsafe.Pointer(host.className)), host.instance)
	}
}
