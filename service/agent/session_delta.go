package agent

// 文件职责：按版本封装会话增量和不可变落盘任务。
// 使用：锁内生成变更，unlockSessions 释放锁后依次投递。边界：不在业务锁内调用数据库、外部回调或 Wails。

import (
	a "DysonSphereBox/agent/constant"
	model "DysonSphereBox/agent/model"
	"DysonSphereBox/agent/toolkit"
	"DysonSphereBox/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// sessionDelta 职责：描述一段连续变更；使用：前端按 generation 和 fromRevision 归并；边界：正文仅包含新增片段，离散消息和终态按 ID 替换。
type sessionDelta struct {
	SessionID         string       `json:"sessionId"`                   // 聊天标识。
	Generation        uint64       `json:"generation"`                  // 会话实例代次。
	FromRevision      uint64       `json:"fromRevision"`                // 接收方应持有的基线。
	Revision          uint64       `json:"revision"`                    // 本帧应用后的版本。
	MessageID         string       `json:"messageId,omitempty"`         // 流式预览与终态公用的标识。
	GroupID           string       `json:"groupId,omitempty"`           // 当前请求组。
	Role              string       `json:"role,omitempty"`              // 消息角色。
	Kind              string       `json:"kind,omitempty"`              // 展示语义。
	Status            string       `json:"status,omitempty"`            // 消息状态。
	ContentDelta      string       `json:"contentDelta,omitempty"`      // 新增正文。
	ReasoningDelta    string       `json:"reasoningDelta,omitempty"`    // 新增思考内容。
	Message           *ChatMessage `json:"message,omitempty"`           // 新增消息或原位替换终态。
	RemovedMessageIDs []string     `json:"removedMessageIds,omitempty"` // 先按 ID 插入或替换本帧消息，再删除这些实际淘汰的记录。
	SessionStatus     string       `json:"sessionStatus"`               // 会话状态。
	Running           bool         `json:"running"`                     // 是否占用前台运行槽。
	CreatedAt         int64        `json:"createdAt,omitempty"`         // 消息创建时间。
	UpdatedAt         int64        `json:"updatedAt"`                   // 侧栏排序时间。
	Title             string       `json:"title,omitempty"`             // 自动命名时一并更新标题。
}

// sessionChange 职责：分离会话历史和展示载荷；使用：当前临界区产生的短批次；边界：不持有可变的 sessionState。
type sessionChange struct {
	completed bool // 仅正常终态触发一次语义旁路。
	deleted   bool
	row       model.Session
	message   *model.Message
	frame     *sessionDelta
	listID    string
}

// forView 职责：统一裁剪前端消息；使用：完整快照和增量终态；边界：不改变完整模型历史或持久化内容。
func (m ChatMessage) forView() ChatMessage {
	if len(m.ToolCalls) > 0 {
		m.ToolCalls = append([]ToolCallInfo(nil), m.ToolCalls...)
		for i := range m.ToolCalls {
			m.ToolCalls[i].Arguments = toolkit.Shorten(m.ToolCalls[i].Arguments, 1000)
		}
	}
	if m.Role != "tool" || len(m.Content) <= a.MaxUISummaryBytes {
		return m
	}
	// 任务卡片保留既有投影。结构化回执只裁展示副本，不按名称识别业务或授予读取权。
	if m.TaskID == "" {
		if summary, ok := toolkit.ReceiptSummary(m.Content, a.MaxUISummaryBytes); ok {
			m.Content = summary
			return m
		}
	}
	m.Content, _ = toolkit.TruncateBytes(m.Content, a.MaxUISummaryBytes, "\n[已截断]")
	return m
}

// deltaLocked 职责：创建覆盖上次发送至当前版本的帧；使用：离散消息、状态和节流流式增量；边界：所有变更先推进 revision。
func (st *sessionState) deltaLocked(m ChatMessage) *sessionDelta {
	d := &sessionDelta{
		SessionID: st.id, Generation: st.generation, FromRevision: st.sent, Revision: st.revision,
		MessageID: m.ID, GroupID: m.GroupID, Role: m.Role, Kind: m.Kind, Status: m.Status,
		Running: st.running, SessionStatus: st.status, CreatedAt: m.CreatedAt, UpdatedAt: st.updatedAt,
	}
	st.sent = st.revision
	return d
}

// statusLocked 职责：只在状态改变时生成状态帧；使用：Fast 启停、工具轮次与错误；边界：先刷出旧流内容，忙闲转换才通知侧栏。
func (s *AgentService) statusLocked(st *sessionState, running bool, status string) {
	if s.sessions[st.id] != st || st.running == running && st.status == status {
		return
	}
	s.flushStreamLocked(st)
	changed := st.running != running
	st.running, st.status = running, status
	st.revision++
	event := sessionChange{frame: st.deltaLocked(ChatMessage{})}
	if changed {
		event.listID = st.id
		if !running {
			event.row = st.toModel(st.updatedAt)
		}
	}
	s.changes = append(s.changes, event)
}

// unlockSessions 职责：释放会话锁并在锁外提交有序变更；使用：会话变更路径代替普通解锁；边界：并发生产者只追加短批，已有发送者负责顺序转发。
// 逻辑流：取得当前批次，释放锁投递内存队列和事件，回收并发追加，最后关闭退出屏障。
func (s *AgentService) unlockSessions() {
	if len(s.changes) == 0 || s.dispatchDone != nil {
		s.mu.Unlock()
		return
	}
	s.dispatchDone = make(chan struct{})
	for len(s.changes) > 0 {
		batch := s.changes
		s.changes = nil
		w := s.writer
		s.mu.Unlock()
		for _, change := range batch {
			if change.row.ID != "" && w != nil {
				var removed []string
				if change.frame != nil {
					removed = change.frame.RemovedMessageIDs
				}
				w.Put(change.row, change.message, nil, removed...)
			}
			if d := change.frame; d != nil {
				s.signalChat(*d, change.completed)
				if s.Deps.Surface != nil {
					view := *d
					view.ReasoningDelta = ""
					if view.Message != nil {
						message := *view.Message
						message.ReasoningContent, message.ToolCalls = "", nil
						message.Content, _ = toolkit.TruncateBytes(message.Content, 4096, "…")
						view.Message = &message
					}
					s.surface("delta", d.SessionID, view)
				}
				if ctx := core.GLOBAL.RuntimeContext; ctx != nil {
					runtime.EventsEmit(ctx, a.EventSessionDelta, d)
				}
			}
			if change.listID != "" {
				s.emitSessionUpdated(change)
			}
		}
		s.mu.Lock()
	}
	close(s.dispatchDone)
	s.dispatchDone = nil
	s.mu.Unlock()
}
