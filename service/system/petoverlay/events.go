package petoverlay

// 文件职责：校验主窗命令与原生回执，按收到顺序更新宠物状态。
// 使用：事件回调只入队，协调循环负责应用动作并向主窗发布快照。
// 边界：主窗不能伪造快捷键或实际显隐，工具快照不随状态事件广播。

import (
	"strings"
	"time"

	systemConstant "DysonSphereBox/constant/system"
	"DysonSphereBox/helper/system/petwindow"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// petOverlayEvent 职责：保留桥接动作的来源及参数；使用：串行收件队列；边界：工具快照通过单独的合并槽位交付。
type petOverlayEvent struct {
	action string
	value  string
	// native 由接收入口标记，主窗命令不能自行声明为宿主回执。
	native bool
}

// onCommand 职责：解码主前端桥接参数；使用：Wails 事件订阅；边界：动作必须已知，布尔设置只接受 true/false。
func (c *petOverlayController) onCommand(args ...interface{}) {
	if len(args) != 2 {
		return
	}
	action, actionOK := args[0].(string)
	value, valueOK := args[1].(string)
	if !actionOK || !valueOK {
		return
	}
	switch action {
	case "sync", "show", "hide", "restore":
		if value != "" {
			return
		}
	case "size":
		if !petwindow.ValidSize(value) {
			return
		}
	case "enabled", "independent", "passthrough", "motion":
		if value != "true" && value != "false" {
			return
		}
	default:
		return
	}
	c.enqueue(petOverlayEvent{action: action, value: value})
}

// onNative 职责：接收宿主动作；使用：原生 Run 的回调；边界：仅接收运行中回执，退出原因由 Run 返回，快照不积压。
func (c *petOverlayController) onNative(action, value string) {
	// 原生路径再次检查命令和值，直接交付有界上行队列，避免高频输入占据设置邮箱。
	if petwindow.ValidSurfaceAction(action, value) {
		if c.surface != nil {
			c.surface.Command(action, value)
		}
		return
	}
	switch action {
	case "snapshot":
		value = c.compactPetSnapshot(value)
		if value == "" {
			return
		}
	case "shortcutError":
		if len(value) > 512 {
			value = "悬浮宠物窗口操作失败"
		}
	case "size":
		if !petwindow.ValidSize(value) {
			return
		}
	case "independent", "passthrough", "shortcutShift":
		if value != "true" && value != "false" {
			return
		}
	case "shown", "hidden", "restore", "hide", "toggleVisible", "togglePassthrough":
		if value != "" {
			return
		}
	default:
		return
	}
	c.enqueue(petOverlayEvent{action: action, value: value, native: true})
}

// enqueue 职责：记录已校验的桥接消息；使用：Wails 和原生回调；边界：唤醒信号可合并且不阻塞，动作保持到达顺序。
func (c *petOverlayController) enqueue(event petOverlayEvent) {
	c.inboxMu.Lock()
	if event.native && event.action == "snapshot" {
		// 取消后宿主可能仍在交还最后一次拖动，退出流程会等宿主完成再取走。
		c.pendingSnapshot = event.value
	} else if c.ctx.Err() == nil {
		c.inbox = append(c.inbox, event)
	}
	c.inboxMu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// handlePending 职责：取出一批动作并接收最新快照；使用：协调循环或退出补写；边界：取消后不再调用主窗恢复或发送回执。
func (c *petOverlayController) handlePending(now time.Time) bool {
	c.inboxMu.Lock()
	events, snapshot := c.inbox, c.pendingSnapshot
	c.inbox, c.pendingSnapshot = nil, ""
	c.inboxMu.Unlock()

	if snapshot != "" {
		c.acceptSnapshot(snapshot, now)
	}
	syncState := false
	for _, event := range events {
		if event.action == "sync" {
			c.receiveState = true
			syncState = true
			continue
		}
		if !c.policy.Supported || !c.loadRetryAt.IsZero() {
			continue
		}
		if event.native || c.policy.Enabled || event.action == "enabled" || event.action == "motion" ||
			(event.action == "passthrough" && event.value == "false") {
			c.applyEvent(event, now)
		}
	}
	return syncState
}

// applyEvent 职责：执行显式动作和原生回执；使用：协调循环；边界：主窗不能伪造宿主回执，关闭功能后丢弃过时的原生动作。
// 逻辑流：1. 接收实际隐藏与冲突解除 => 2. 核对宿主和快捷键状态 => 3. 按当前模式处理设置、显隐或返回。
func (c *petOverlayController) applyEvent(event petOverlayEvent, now time.Time) {
	p := &c.policy
	if event.native {
		if event.action == "hidden" {
			p.Visible = false
			return
		}
		// 解除冲突的回执可能晚于主窗归位，必须先处理，才能再次允许开启鼠标穿透。
		if event.action == "shortcutError" && event.value == "" {
			p.ShortcutError = ""
			return
		}
		if !p.Enabled || c.updates == nil {
			return
		}
		// 注册结果与显隐动作分开处理。快速归位时，宿主的最后一次组合可能刚入队。
		switch event.action {
		case "shortcutShift":
			p.ShortcutShift = event.value == "true"
			return
		case "shortcutError":
			p.ShortcutError = strings.TrimSpace(event.value)
			if p.ShortcutError != "" {
				c.setPreference("passthrough", false)
			}
			return
		}
		if p.Hidden {
			if event.action != "toggleVisible" && !(event.action == "passthrough" && event.value == "false") {
				return
			}
		} else if !p.wantVisible() {
			return
		}
		if event.action == "shown" {
			c.awaitingFirstFrame = false
			p.Visible = true
			c.resetNativeRetry()
			return
		}
	}
	switch event.action {
	case "size":
		if petwindow.ValidSize(event.value) {
			p.Size = event.value
			c.queueSetting(systemConstant.PetSizeConfig, p.Size)
		}
	case "enabled", "independent", "passthrough":
		c.setPreference(event.action, event.value == "true")
	case "motion":
		c.motion = event.value == "true"
	case "show", "hide", "toggleVisible":
		if p.Enabled && p.Supported {
			if event.action == "hide" || (event.action == "toggleVisible" && p.wantVisible()) {
				p.Hidden = p.wantVisible() || p.Hidden
			} else {
				p.requested, p.Hidden = true, false
				p.restoreUntil, p.retryRestore = time.Time{}, time.Time{}
				c.resetNativeRetry()
				c.restoreError = ""
			}
		}
	case "togglePassthrough":
		c.setPreference("passthrough", !p.Passthrough)
	case "restore":
		if c.ctx.Err() != nil || !p.Enabled || !p.Supported || !p.restoreUntil.IsZero() {
			return
		}
		state := c.window.sample()
		if state == petMainWindowUnknown {
			c.restoreError = "无法恢复盒子主窗口，请从任务栏打开"
		} else {
			p.observe(state, now)
			p.returnToMain(now)
			c.restoreError = ""
			// Wails 2.17 的 Windows 实现会在 UI 线程检查最小化并执行 SW_RESTORE，再聚焦主窗。
			runtime.WindowShow(c.ctx)
		}
	}
}

// publishState 职责：同步主前端投影；使用：处理一批动作后；边界：除显式同步外仅在状态变化时发布，不回发命令。
func (c *petOverlayController) publishState(force bool) {
	if !c.receiveState || c.ctx.Err() != nil {
		return
	}
	state := c.policy.petOverlayState
	for _, problem := range []string{c.restoreError, c.nativeError, c.configError, c.snapshotError} {
		if problem != "" {
			state.Error = problem
			break
		}
	}
	if force || c.lastState != state {
		c.lastState = state
		runtime.EventsEmit(c.ctx, systemConstant.PetStateEvent, state)
	}
}
