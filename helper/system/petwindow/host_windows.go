package petwindow

// 文件职责：协调原生窗口线程、页面桥接及窗口显隐。
// 使用：由控制层在独立 goroutine 中调用 Run，变更时提交完整 Options。
// 边界：本包只处理原生窗口状态，恢复主窗和设置持久化由控制层执行。

import (
	"context"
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
	focusedCard string // 仅保存已通过白名单的卡片代号。
	inputFocus  bool   // 只在用户点击可编辑卡片后交接键盘。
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
func Run(ctx context.Context, html func() (string, error), updates <-chan Options, surface *SurfaceQueue, emit func(string, string)) (err error) {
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
			case <-surface.Ready():
				host.wake()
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
		if host.browser != nil && host.browser.view != nil {
			if err := host.flushSurface(surface); err != nil {
				return err
			}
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
