package petoverlay

// 文件职责：串行协调主窗、宠物窗口和前端状态的生命周期。
// 使用：App 在数据库初始化后启动协调器，在确认退出后取消并等待清理。
// 边界：通过 Wails 事件和原生宿主接口通信，不直接调用 WebView2 或暴露新绑定。

import (
	"context"
	"errors"
	"io/fs"
	"sync"
	"time"

	"DysonSphereBox/constant/logging"
	systemConstant "DysonSphereBox/constant/system"
	"DysonSphereBox/core"
	"DysonSphereBox/core/diagnostics"
	"DysonSphereBox/helper/system/petwindow"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"gorm.io/gorm"
)

// maxNativeRetries 职责：限定连续启动失败的自动重试次数；使用：协调器安排退避；边界：手动放出或新一轮最小化可重新尝试。
const maxNativeRetries = 3

// Lifecycle 职责：持有启动和退出共享的生命周期槽位；使用：App 启动、关闭；边界：已退出时拒绝异步启动。
type Lifecycle struct {
	mu         sync.Mutex
	controller *petOverlayController
	stopping   bool
}

// Start 职责：在数据库就绪后注册事件并启动协调；使用：App.startup 传入运行上下文和内嵌资源。
// 边界：按需启动宿主，不新增 Wails 绑定。
func (p *Lifecycle) Start(ctx context.Context, assets fs.ReadFileFS, surface *SurfaceHub) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopping || p.controller != nil || ctx == nil || ctx.Err() != nil {
		return
	}
	lifetime, cancel := context.WithCancel(ctx)
	c := &petOverlayController{
		ctx: lifetime, cancel: cancel, done: make(chan struct{}),
		wake: make(chan struct{}, 1), configDB: core.GLOBAL.DB,
		assets: assets, surface: surface,
	}
	c.stopEvents = runtime.EventsOn(ctx, systemConstant.PetCommandEvent, c.onCommand)
	p.controller = c
	go c.run()
}

// Stop 职责：撤销主窗订阅并通知宿主退出；使用：Wails OnShutdown；边界：宿主异常时限时返回，取消关闭不会调用此处。
func (p *Lifecycle) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopping = true
	c := p.controller
	p.controller = nil
	if c == nil {
		return
	}
	c.cancel()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-c.done:
	case <-timer.C:
		diagnostics.Default.Record(logging.Entry{Action: "等待宠物悬浮窗口退出超时", Level: logging.Warn, Source: "backend.petOverlay", Namespace: "system.petOverlay.shutdown", Handler: logging.System})
	}
}

// petOverlayController 职责：在单一协程持有协调状态；使用：App 管理生命周期；边界：外部回调只使用收件队列。
type petOverlayController struct {
	surface    *SurfaceHub // 应用持有的独立业务通道。
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
	stopEvents func()
	// configDB 是启动时已初始化的配置连接，限时清理期间不重新读取全局指针。
	configDB *gorm.DB
	// assets 仅供生产宿主读取内置页面，开发构建使用本地构建结果。
	assets fs.ReadFileFS
	// page 仅在开发构建缓存悬浮页面，与当前显隐和布局快照相互独立。
	page petOverlayPage

	// inboxMu 只保护收件队列和合并后的快照，不覆盖数据库或 UI 调用。
	inboxMu         sync.Mutex
	inbox           []petOverlayEvent
	pendingSnapshot string
	wake            chan struct{}

	window petMainWindow
	policy petOverlayPolicy
	motion bool
	// receiveState 由首次 sync 开启，避免 Wails 页面装载前投递状态。
	receiveState bool
	lastState    petOverlayState

	// nativeExit 生命周期与宿主 Run 一致，返回后允许用户显式重试。
	nativeExit chan error
	updates    chan petwindow.Options
	// lastOptions 只记录参与变化判断的设置，始终不包含页面自己上报的快照。
	lastOptions petwindow.Options
	// awaitingFirstFrame 在每轮宿主启动时置位，首次实际显示后不再附带恢复数据。
	awaitingFirstFrame bool
	// nativeFailures 统计本轮连续失败，nativeRetryAt 限制自动重启频率。
	nativeFailures int
	nativeRetryAt  time.Time

	// loadRetryAt 非零时尚未读到初始设置，不能用默认值覆盖用户偏好。
	loadRetryAt time.Time
	// pendingSettings 只保留每个键的最后一次操作，写库失败后按 saveRetryAt 重试。
	pendingSettings map[string]string
	saveRetryAt     time.Time

	// snapshotDue 控制 SQLite 写入频率，退出时另行限时保存最后一次快照。
	snapshot      string
	savedSnapshot string
	snapshotDue   time.Time
	configError   string
	snapshotError string
	nativeError   string
	restoreError  string
}

// run 职责：管理协调循环；使用：App 单独启动；边界：通过 Win32 状态判断最小化，不依赖主前端继续运行。
// 逻辑流：读配置 => 观察 HWND 并处理动作 => 更新原生目标并发布实际状态 => 退出时等待宿主回收并保存偏好与快照。
func (c *petOverlayController) run() {
	defer close(c.done)
	defer diagnostics.CapturePanic("backend.petOverlay")
	defer c.finish()
	c.loadPreferences()
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()
	for c.ctx.Err() == nil {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
		case <-c.wake:
		case err := <-c.nativeExit:
			c.nativeExited(err, time.Now())
		}
		if c.ctx.Err() != nil {
			return
		}
		now := time.Now()
		if !c.loadRetryAt.IsZero() && !now.Before(c.loadRetryAt) {
			c.loadPreferences()
		}
		if c.policy.Supported && c.policy.Enabled {
			retryRestore := c.observeWindow(c.window.sample(), now)
			if retryRestore && c.ctx.Err() == nil {
				runtime.WindowShow(c.ctx)
			}
		}
		forceState := c.handlePending(now)
		c.updateNative(now)
		c.surface.Visible(c.updates != nil && c.policy.Visible && c.policy.wantVisible() && !c.policy.Passthrough)
		if !now.Before(c.saveRetryAt) {
			c.flushSettings(c.ctx)
		}
		if !c.snapshotDue.IsZero() && !now.Before(c.snapshotDue) {
			c.flushSnapshot(c.ctx)
		}
		c.publishState(forceState)
	}
}

// observeWindow 职责：确认恢复结果并处理新一轮最小化；使用：返回 true 时由协调循环补投恢复；边界：仅对仍最小化的主窗补投一次。
func (c *petOverlayController) observeWindow(state petMainWindowState, now time.Time) bool {
	p := &c.policy
	previous, restoring := p.mainWindow, !p.restoreUntil.IsZero()
	p.observe(state, now)
	switch {
	case state == petMainWindowOpen:
		c.restoreError = ""
	case restoring && p.restoreUntil.IsZero():
		c.restoreError = "盒子主窗口尚未恢复，请从任务栏打开"
	case state == petMainWindowMinimised && !p.retryRestore.IsZero() && !now.Before(p.retryRestore):
		p.retryRestore = time.Time{}
		return true
	}
	if previous == petMainWindowOpen && state == petMainWindowMinimised {
		c.resetNativeRetry()
	}
	return false
}

// resetNativeRetry 职责：重新允许宿主启动；使用：手动显示、切换模式或新一轮最小化；边界：不重建正在运行的宿主。
func (c *petOverlayController) resetNativeRetry() {
	c.nativeFailures, c.nativeRetryAt, c.nativeError = 0, time.Time{}, ""
}

// nativeExited 职责：回收已结束的宿主并安排重试；使用：Run 返回后；边界：收回或关闭时不自行放出，连续失败只自动重试三次。
func (c *petOverlayController) nativeExited(err error, now time.Time) {
	closing := c.updates == nil
	c.nativeExit, c.updates = nil, nil
	c.policy.Visible, c.policy.ShortcutError = false, ""
	c.awaitingFirstFrame = false
	if closing || c.ctx.Err() != nil || errors.Is(err, context.Canceled) || (!c.policy.wantVisible() && !c.policy.Hidden) {
		return
	}
	// 每次重试只采用本轮 Run 的返回值，不再与异步回执竞争或沿用上轮错误。
	c.nativeError = petwindow.ExitMessage(err)
	c.nativeFailures++
	if c.nativeFailures <= maxNativeRetries {
		c.nativeRetryAt = now.Add(time.Second << (c.nativeFailures - 1))
	}
}

// updateNative 职责：发送最新原生目标；使用：协调循环；边界：临时隐藏仍保留唤回键，普通收回保留页面，彻底停用释放宿主。
func (c *petOverlayController) updateNative(now time.Time) {
	if c.ctx.Err() != nil {
		return
	}
	p := &c.policy
	if !p.Enabled || (c.updates != nil && !c.awaitingFirstFrame && c.petOverlayHTMLChanged(now)) {
		// 停用或开发页面更新时走正常关闭路径，等 nativeExited 回收旧 Run 后再按当前偏好启动。
		if c.updates != nil {
			close(c.updates)
			c.updates = nil
		}
		return
	}
	visible := p.wantVisible()
	options := petwindow.Options{
		// 收回后结束本轮原生交互，临时隐藏仍允许快捷键唤回。
		Enabled: visible || p.Hidden, Visible: visible, Independent: p.Independent,
		Passthrough: p.Passthrough, Size: p.Size, Motion: c.motion,
	}
	if c.nativeExit == nil {
		if !options.Enabled {
			return
		}
		// 首次放出时开发页面可能还没生成，新产物就绪后允许重新启动。
		if c.nativeFailures > 0 && c.petOverlayHTMLChanged(now) {
			c.resetNativeRetry()
		}
		if c.nativeFailures > maxNativeRetries || now.Before(c.nativeRetryAt) {
			return
		}
		updates, exited := make(chan petwindow.Options, 1), make(chan error, 1)
		c.updates, c.nativeExit = updates, exited
		c.awaitingFirstFrame = true
		c.sendNativeOptions(options)
		go func() {
			exited <- petwindow.Run(c.ctx, c.loadPetOverlayHTML, updates, c.surface.out, c.onNative)
		}()
		return
	}
	if c.updates != nil && options != c.lastOptions {
		c.sendNativeOptions(options)
	}
}

// sendNativeOptions 职责：投递一份实际发生变化的设置；使用：首次启动、重试或运行中切换偏好。
// 边界：两个线程都只保留最新配置，首帧前每份替换消息都要带上快照。拖动本身只改变持久化数据。
func (c *petOverlayController) sendNativeOptions(options petwindow.Options) {
	c.lastOptions = options
	if c.awaitingFirstFrame {
		options.Snapshot = c.snapshot
	}
	select {
	case <-c.updates:
	default:
	}
	c.updates <- options
}

// finish 职责：解除事件订阅、等待宿主结束并补写最后一次设置和快照；使用：父上下文取消或 Stop 后。
// 边界：宿主与数据库分别限时清理，退出时不访问 Wails 窗口，不依赖即将关闭的全局数据库指针。
// 逻辑流：1. 取消订阅和宿主 => 2. 等待最后的快照回调 => 3. 按独立时限补写未保存内容。
func (c *petOverlayController) finish() {
	c.surface.Visible(false)
	c.cancel()
	if c.stopEvents != nil {
		c.stopEvents()
	}
	if c.nativeExit != nil {
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		select {
		case <-c.nativeExit:
		case <-timer.C:
			diagnostics.Default.Record(logging.Entry{Action: "宠物原生窗口尚未完成清理", Level: logging.Warn, Source: "backend.petOverlay", Namespace: "system.petOverlay.shutdown", Handler: logging.System})
		}
	}
	// 主窗操作和宿主最后一次快照可能已经入队，取消后只结算数据，不再投递窗口操作。
	c.handlePending(time.Now())
	ctx, cancel := context.WithTimeout(context.Background(), 650*time.Millisecond)
	defer cancel()
	c.flushSettings(ctx)
	c.flushSnapshot(ctx)
	if len(c.pendingSettings) != 0 || c.snapshot != c.savedSnapshot {
		diagnostics.Default.Record(logging.Entry{Action: "退出时未能保存悬浮宠物设置或工具状态", Level: logging.Warn, Source: "backend.petOverlay", Namespace: "system.petOverlay.shutdown", Handler: logging.System})
	}
}
