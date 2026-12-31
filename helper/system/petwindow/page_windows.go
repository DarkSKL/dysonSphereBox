package petwindow

// 文件职责：在专属 STA 上维护页面显隐、交互和两条独立下行通道。
// 使用：原生消息循环驱动。边界：初始化布局只通过 Options 首次注入，实时业务帧按批发送。

import (
	"encoding/json"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"time"
)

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
		if message.Action == "card-focus" && host.pageVisible {
			host.focusedCard = message.Value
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
		if !wanted || passive {
			host.focusedCard = ""
			host.inputFocus = false
		}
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
		Passthrough: host.passthrough, Size: options.Size, Motion: options.Motion,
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

// flushSurface 职责：一次唤醒交付一批 JSON；使用：页面可见且可交互时；边界：不拼接业务脚本，不在队列锁内调用 WebView2。
func (host *windowHost) flushSurface(queue *SurfaceQueue) error {
	if !host.pageReady || !host.pageVisible || host.passthrough {
		return nil
	}
	if host.inputFocus {
		host.inputFocus = false
		if host.editable() && host.browser.controller != nil {
			_ = host.browser.controller.MoveFocus(edge.COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
		}
	}
	batch := queue.Take()
	if len(batch) == 0 {
		return nil
	}
	data, err := json.Marshal(batch)
	if err != nil {
		return hostFailure("悬浮卡片消息编码失败")
	}
	if err := host.browser.view.ExecuteScript("window.__dsboxPetSurface?.("+string(data)+")", nil); err != nil {
		return hostFailure("悬浮卡片消息投递失败")
	}
	return nil
}

// editable 职责：判定交互式输入场景；使用：鼠标激活与焦点转交；边界：球体、监控和穿透模式不抢键盘。
func (host *windowHost) editable() bool {
	return host.pageVisible && !host.passthrough && (host.focusedCard == "brain" || host.focusedCard == "notes")
}
