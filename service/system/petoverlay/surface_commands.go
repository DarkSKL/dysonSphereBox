package petoverlay

// 文件职责：将悬浮卡片白名单命令交给主控和游戏桥原有入口。使用：窗口回调仅入队。边界：急停单独传递，不允许由页面指定会话或任意工具。

import (
	"DysonSphereBox/helper/system/petwindow"
	"context"
)

// surfaceCommand 职责：绑定受理时的前台身份；使用：消费前再核对代次；边界：不持有游戏存档和授权凭据。
type surfaceCommand struct {
	epoch                  uint64
	session, action, value string
}

// Command 职责：校验焦点与上行参数；使用：原生动作回调；边界：不阻塞 STA，不接受隐藏窗口的交互。
func (h *SurfaceHub) Command(action, value string) bool {
	if !petwindow.ValidSurfaceAction(action, value) {
		return false
	}
	if action == "card-focus" {
		h.Focus(value)
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || !h.visible {
		return false
	}
	switch action {
	case "game-stop":
		select {
		case h.emergency <- struct{}{}:
		default:
		}
		return true
	case "bridge-reconnect", "game-stage":
		if h.card != "monitor" {
			return false
		}
	case "planning-toggle":
		if h.card != "notes" {
			return false
		}
	default:
		if h.card != "brain" {
			return false
		}
	}
	select {
	case h.commands <- surfaceCommand{h.epoch, h.session, action, value}:
		return true
	default:
		return false
	}
}

// route 职责：按受理顺序调用后端；使用：单个控制协程；边界：焦点变更前排队的命令不得借用新会话。
func (h *SurfaceHub) route(ctx context.Context) {
	defer h.done.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case cmd := <-h.commands:
			h.mu.Lock()
			valid := h.visible && !h.closed && h.epoch == cmd.epoch && h.session == cmd.session
			h.mu.Unlock()
			if !valid || ctx.Err() != nil {
				continue
			}
			var err error
			if cmd.action == "bridge-reconnect" {
				var state any
				state, err = h.bridge.Reconnect()
				if err == nil {
					h.Publish("bridge", "", state)
				}
			} else {
				err = h.agent.SurfaceCommand(ctx, cmd.action, cmd.value, cmd.session)
			}
			if err != nil {
				h.Publish("error", cmd.session, err.Error())
			} else {
				h.Publish("result", cmd.session, cmd.action)
			}
		}
	}
}

// stopLoop 职责：优先受理独立急停；使用：避免等候正在执行的审批；边界：调用同一个主控急停入口，不重放已发动作。
func (h *SurfaceHub) stopLoop(ctx context.Context) {
	defer h.done.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.emergency:
			if err := h.agent.SurfaceCommand(ctx, "game-stop", "", ""); err != nil {
				h.Publish("error", "", err.Error())
			} else {
				h.Publish("result", "", "game-stop")
			}
		}
	}
}
