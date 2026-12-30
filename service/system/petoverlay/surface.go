package petoverlay

// 文件职责：按可见性和当前卡片裁剪唯一主控的只读事件。
// 使用：App 注入窄接口，外窗控制器只报告显隐和焦点。边界：对话与游戏操作由原服务处理，不经 Options 转发实时消息。

import (
	"context"
	"encoding/json"
	"sync"

	"DysonSphereBox/helper/gamebridge"
	"DysonSphereBox/helper/system/petwindow"
)

// AgentSurface 职责：限制外窗能访问的主控操作；使用：由未绑定的服务组实现；边界：不暴露工具执行、任意会话切换或模型配置。
type AgentSurface interface {
	SurfaceSnapshot(card string) (string, any, error)
	SurfaceStage() string
	SurfaceReleased()
	SurfaceCommand(context.Context, string, string, string) error
}

// BridgeSurface 职责：读取单例状态和复检；使用：监控卡；边界：不提供查询和写操作。
type BridgeSurface interface {
	GetStatus() gamebridge.BridgeSnapshot
	Reconnect() (gamebridge.BridgeSnapshot, error)
}

// surfaceChange 职责：封装一次锁外投递的不可变数据；使用：合并队列；边界：不捕获执行函数。
type surfaceChange struct {
	kind, id string
	value    any
}

// SurfaceHub 职责：统一外窗的裁剪和重同步；使用：每个应用一个实例；边界：锁只管理短状态与内存批次，读取快照、执行命令和编码全部在锁外。
type SurfaceHub struct {
	agent                     AgentSurface
	bridge                    BridgeSurface
	cancel                    context.CancelFunc
	done                      sync.WaitGroup
	out                       *petwindow.SurfaceQueue // 独立的 STA 下行邮箱。
	wake                      chan struct{}           // 合并生产者唤醒。
	commands                  chan surfaceCommand     // 受限上行命令，不能挤占急停。
	emergency                 chan struct{}           // 独立的急停唤醒。
	mu                        sync.Mutex
	visible, refresh, closed  bool            // 显隐、待校准和生命周期。
	card, session, expression string          // 只有当前焦点可收业务数据。
	lastExpression            string          // 当前外窗已收到的表情。
	release                   bool            // 仅外窗聚焦的会话需要在收起时释放。
	epoch, seq                uint64          // 每次换卡、换会话或溢出重建代次。
	pending                   []surfaceChange // 最多保留一个短窗口。
}

// Start 职责：绑定只借用的服务；使用：数据库就绪后启动一次；边界：不主动创建聊天、模型或窗口。
func (h *SurfaceHub) Start(parent context.Context, agent AgentSurface, bridge BridgeSurface) {
	ctx, cancel := context.WithCancel(parent)
	h.cancel, h.agent, h.bridge = cancel, agent, bridge
	h.out = petwindow.NewSurfaceQueue()
	h.wake = make(chan struct{}, 1)
	h.commands = make(chan surfaceCommand, 12)
	h.emergency = make(chan struct{}, 1)
	h.done.Add(3)
	go h.dispatch(ctx)
	go h.route(ctx)
	go h.stopLoop(ctx)
}

// Stop 职责：停止接收并收回全部消费者；使用：先停止外窗，再释放主控；边界：不关闭原服务。
func (h *SurfaceHub) Stop() {
	if h.cancel == nil {
		return
	}
	h.mu.Lock()
	h.closed = true
	h.pending = nil
	h.out.Take()
	h.mu.Unlock()
	h.cancel()
	h.done.Wait()
}

// notifyLocked 职责：合并窗口变更；使用：短临界区；边界：不等待消费者。
func (h *SurfaceHub) notifyLocked() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// resetLocked 职责：作废旧代次并清空窗口；使用：显隐、聚焦、换会话和溢出；边界：隐藏时零投递。
func (h *SurfaceHub) resetLocked() {
	h.epoch++
	h.seq = 0
	h.session = ""
	h.refresh = h.visible
	h.pending = nil
	for _, discarded := range h.out.Take() {
		if discarded.Kind == "expression" {
			h.lastExpression = ""
		}
	}
	if h.visible {
		h.notifyLocked()
	}
}

// Visible 职责：同步实际可交互窗口状态；使用：原生控制器；边界：隐藏时清除焦点与未投递数据。
func (h *SurfaceHub) Visible(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.visible == on {
		return
	}
	h.visible = on
	if !on {
		h.card = ""
		h.release = true
		h.lastExpression = ""
		h.notifyLocked()
	}
	h.resetLocked()
}

// Focus 职责：切换卡片或重新校准当前卡片；使用：页面回报有效白名单标识；边界：同一卡片重复请求表示丢帧重读。
func (h *SurfaceHub) Focus(card string) {
	if !petwindow.ValidSurfaceAction("card-focus", card) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	if (h.card == "brain" || h.card == "notes") && card != "brain" && card != "notes" {
		h.release = true
		h.notifyLocked()
	}
	h.card = card
	h.resetLocked()
}

// acceptsLocked 职责：裁剪当前页面需要的主题；使用：投递前；边界：收起时只有表情，静态卡片不获得对话和游戏数据。
func (h *SurfaceHub) acceptsLocked(kind string) bool {
	switch kind {
	case "expression":
		return true
	case "error", "result":
		return h.card == "brain" || h.card == "notes" || h.card == "monitor"
	case "delta", "action", "companion":
		return h.card == "brain"
	case "bridge", "stage":
		return h.card == "monitor"
	case "board":
		return h.card == "notes"
	}
	return false
}

// Publish 职责：接收主控、游戏和伴随的内存更新；使用：Wails 同源事件的第二出口；边界：无网络、无数据库、无阻塞队列。
func (h *SurfaceHub) Publish(kind, id string, data any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	if kind == "expression" {
		expr, ok := data.(string)
		if !ok || expr == h.expression {
			return
		}
		h.expression = expr
	}
	if !h.visible {
		return
	}
	if kind == "focus" {
		if h.card == "brain" || h.card == "notes" {
			h.resetLocked()
		}
		return
	}
	if !h.acceptsLocked(kind) {
		return
	}
	if len(h.pending) >= 32 {
		h.resetLocked()
		return
	}
	h.pending = append(h.pending, surfaceChange{kind, id, data})
	h.notifyLocked()
}

// dispatch 职责：先取焦点快照，再投递同代增量；使用：独立消费者；边界：切换时丢弃在途旧快照，不在锁内调用服务。
func (h *SurfaceHub) dispatch(ctx context.Context) {
	defer h.done.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.wake:
		}
		h.mu.Lock()
		epoch, card, refresh, expr := h.epoch, h.card, h.refresh, h.expression
		release := h.release
		h.release = false
		changes := h.pending
		h.pending = nil
		h.refresh = false
		h.mu.Unlock()
		if release {
			h.agent.SurfaceReleased()
		}
		if refresh {
			switch card {
			case "brain", "notes":
				id, value, err := h.agent.SurfaceSnapshot(card)
				if err != nil {
					h.deliver(epoch, card, surfaceChange{"error", "", err.Error()})
				} else {
					h.deliver(epoch, card, surfaceChange{"snapshot", id, value})
				}
			case "monitor":
				h.deliver(epoch, card, surfaceChange{"snapshot", "", map[string]any{"bridge": h.bridge.GetStatus(), "stage": h.agent.SurfaceStage()}})
			}
			h.deliver(epoch, card, surfaceChange{"expression", "", expr})
		}
		for _, change := range changes {
			if refresh && change.kind == "expression" {
				continue
			}
			h.deliver(epoch, card, change)
		}
	}
}

// deliver 职责：为当前卡片编序并交给 STA；使用：只从分发协程调用；边界：过期或错会话丢弃，窗口积压时下次用新快照补齐。
func (h *SurfaceHub) deliver(epoch uint64, card string, change surfaceChange) {
	data, err := json.Marshal(change.value)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || !h.visible || h.epoch != epoch {
		return
	}
	if change.kind == "snapshot" {
		h.session = change.id
	}
	if change.kind == "expression" {
		expr, _ := change.value.(string)
		if expr == h.lastExpression {
			return
		}
		h.lastExpression = expr
	}
	if change.id != "" && change.id != h.session {
		return
	}
	if err != nil || len(data) > 1<<20 {
		if change.kind != "snapshot" {
			h.resetLocked()
			return
		}
		change.kind = "error"
		data = []byte(`"内容过长，请回主窗口查看"`)
	}
	h.seq++
	if !h.out.Offer(petwindow.SurfaceMessage{Epoch: epoch, Seq: h.seq, Card: card, SessionID: change.id, Kind: change.kind, Data: data}) {
		h.resetLocked()
	}
}
