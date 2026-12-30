package agent

// 文件职责：将模型累计文本换算成有序增量。
// 使用：每轮创建一个观察器，首片即发，随后按 50 毫秒窗口合并。边界：终态复用消息标识，旧轮次和删除后的计时器不能再发布。

import (
	"DysonSphereBox/agent/llm"
	"strings"
	"time"
)

// streamUpdateInterval 职责：限制文本事件频率；使用：连续流片；边界：不延迟首片或终态。
const streamUpdateInterval = 50 * time.Millisecond

// sessionStream 职责：保存累计预览和上次发送基线；使用：仅在会话锁内读写；边界：不进入模型历史或持久化消息。
type sessionStream struct {
	message            ChatMessage
	content, reasoning string
	lastEmit           time.Time
	pending            *time.Timer
}

// stopStreamTimerLocked 职责：回收尚未执行的定时器；使用：提前刷帧、删除、终态；边界：已启动回调自行归还等待计数。
func (st *sessionState) stopStreamTimerLocked() {
	if stream := st.stream; stream != nil && stream.pending != nil {
		if stream.pending.Stop() {
			st.runs.Done()
		}
		stream.pending = nil
	}
}

// streamObserver 职责：接收当前轮的累计文本和思考；使用：模型流式回调；边界：重复片段不推进版本，计时器包含在会话退出屏障。
func (s *AgentService) streamObserver(st *sessionState) llm.StreamObserver {
	stream := &sessionStream{}
	s.mu.Lock()
	if s.sessions[st.id] == st {
		st.stopStreamTimerLocked()
		st.stream = stream
	}
	s.mu.Unlock()
	return func(reply llm.Message) {
		reasoning := reply.ReasoningText()
		s.mu.Lock()
		defer s.unlockSessions()
		m := &stream.message
		if s.closed || s.sessions[st.id] != st || st.stream != stream || m.Content == reply.Content && m.ReasoningContent == reasoning {
			return
		}
		if m.ID == "" {
			*m = ChatMessage{ID: s.nextID("message"), GroupID: st.activeGroupID, CreatedAt: time.Now().UnixMilli(), Role: "assistant", Kind: "final", Status: "running"}
		}
		m.Content, m.ReasoningContent = reply.Content, reasoning
		st.revision++
		if stream.pending != nil {
			return
		}
		delay := streamUpdateInterval - time.Since(stream.lastEmit)
		if delay <= 0 {
			s.flushStreamLocked(st)
			return
		}
		st.runs.Add(1)
		var timer *time.Timer
		timer = time.AfterFunc(delay, func() {
			defer st.runs.Done()
			s.mu.Lock()
			defer s.unlockSessions()
			if s.sessions[st.id] == st && st.stream == stream && stream.pending == timer {
				stream.pending = nil
				s.flushStreamLocked(st)
			}
		})
		stream.pending = timer
	}
}

// flushStreamLocked 职责：将未发送的两段后缀合为一帧；使用：节流、状态切换或快照读取；边界：上游修订正文时仅替换这一条消息。
func (s *AgentService) flushStreamLocked(st *sessionState) {
	stream := st.stream
	if stream == nil || stream.message.ID == "" || st.sent == st.revision {
		return
	}
	st.stopStreamTimerLocked()
	m := stream.message
	d := st.deltaLocked(m)
	if strings.HasPrefix(m.Content, stream.content) && strings.HasPrefix(m.ReasoningContent, stream.reasoning) {
		d.ContentDelta = m.Content[len(stream.content):]
		d.ReasoningDelta = m.ReasoningContent[len(stream.reasoning):]
	} else {
		d.Message = &m
	}
	stream.content, stream.reasoning = m.Content, m.ReasoningContent
	stream.lastEmit = time.Now()
	s.changes = append(s.changes, sessionChange{frame: d})
}

// appendStreamTerminalLocked 职责：立即合并未发增量和完整终态；使用：完成、工具调用、取消及错误；边界：取消和失败保留已输出的部分回复。
func (s *AgentService) appendStreamTerminalLocked(st *sessionState, message ChatMessage) (ChatMessage, error) {
	if stream := st.stream; stream != nil {
		st.stopStreamTimerLocked()
		st.stream = nil
		message.ID = stream.message.ID
		if message.ReasoningContent == "" {
			message.ReasoningContent = stream.message.ReasoningContent
		}
		if message.Status == "canceled" || message.Status == "error" {
			if partial := strings.TrimSpace(stream.message.Content); partial != "" {
				message.Content = partial + "\n\n" + message.Content
			}
		}
	}
	m, err := s.appendMessageLocked(st, message)
	if err == nil && m.Role == "assistant" && m.Status == "done" && m.Kind == "final" && !m.IsError && !st.permissionAborted {
		st.answerRevision = st.revision
		s.changes[len(s.changes)-1].completed = true
	}
	return m, err
}
