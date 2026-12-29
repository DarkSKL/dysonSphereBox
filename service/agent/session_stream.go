package agent

// 文件职责：节流刷新模型流式预览并将它与终态消息原子转换。
// 使用：会话循环每次推理获得预览回调；成功、取消和失败共用收尾。
// 边界：中间帧只驻留内存，终态使用既有消息追加事务，不保存未完成的工具参数。

import (
	"strings"
	"time"

	"DysonSphereBox/helper/agent/llm"
)

// streamUpdateInterval 职责：限制预览事件频率；使用：会话流式更新；边界：末帧可由终态事件立即发布。
const streamUpdateInterval = 100 * time.Millisecond

// sessionStream 职责：保存单轮预览和合并事件的计时器；使用：会话展示与终态转换；边界：必须持有 AgentService.mu 访问。
type sessionStream struct {
	message  ChatMessage
	lastEmit time.Time
	pending  *time.Timer
}

// streamObserver 职责：为当前模型轮次登记预览入口；使用：发出推理请求前；边界：旧轮次的计时器不能刷新下一轮。
func (s *AgentService) streamObserver(state *sessionState) llm.StreamObserver {
	stream := &sessionStream{}
	s.mu.Lock()
	state.stream = stream
	s.mu.Unlock()
	return func(reply llm.Message) {
		s.mu.Lock()
		if s.sessions[state.id] != state || state.stream != stream {
			s.mu.Unlock()
			return
		}
		if stream.message.ID == "" {
			stream.message = ChatMessage{
				ID: s.nextID("message"), GroupID: state.activeGroupID, CreatedAt: time.Now().UnixMilli(),
				Role: "assistant", Kind: "final", Status: "running",
			}
		}
		stream.message.Content = reply.Content
		stream.message.ReasoningContent = reply.ReasoningText()

		now := time.Now()
		delay := streamUpdateInterval - now.Sub(stream.lastEmit)
		if stream.pending != nil {
			s.mu.Unlock()
			return
		}
		if delay > 0 {
			stream.pending = time.AfterFunc(delay, func() {
				s.mu.Lock()
				current := s.sessions[state.id] == state && state.stream == stream
				if current {
					stream.lastEmit = time.Now()
					stream.pending = nil
				}
				s.mu.Unlock()
				if current {
					s.emitSessionUpdated(state.id)
				}
			})
			s.mu.Unlock()
			return
		}
		stream.lastEmit = now
		s.mu.Unlock()
		s.emitSessionUpdated(state.id)
	}
}

// appendStreamTerminalLocked 职责：用同一标识替换流式预览；使用：终态与完整工具调用消息；边界：仅一次 SQLite 追加，写失败时清理预览。
func (s *AgentService) appendStreamTerminalLocked(state *sessionState, message ChatMessage) (ChatMessage, error) {
	if stream := state.stream; stream != nil {
		state.stream = nil
		if stream.pending != nil {
			stream.pending.Stop()
		}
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
	return s.appendMessageLocked(state, message)
}
