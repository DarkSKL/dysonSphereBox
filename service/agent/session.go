package agent

// 文件职责：维护主控会话状态和用户输入。使用：Wails 对话及内部续轮。边界：短锁内提交内存变更，锁外异步写回。

import (
	"DysonSphereBox/agent/audit"
	agentConstant "DysonSphereBox/agent/constant"
	agentStore "DysonSphereBox/agent/store"
	"DysonSphereBox/core"
	"context"
	"errors"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"strings"
	"sync"
	"time"
)

// sessionState 描述单个会话的内存运行时状态。
// 使用：AgentService.sessions 作为缓存保存，标题和消息通过有界队列异步持久化；边界：所有字段访问必须持有 AgentService.mu。
type sessionState struct {
	// generation 隔离会话实例，revision 和 sent 分别表示内存版本与已发版本。
	generation, revision, sent uint64
	answerRevision             uint64         // 最近一次正常完成的回复版本，迟到预测不能借用新问题。
	boardRevision              uint64         // 单独跟踪黑板序列，拒绝迟到通知。
	runs                       sync.WaitGroup // 在会话入口关闭前登记 Fast，删除与退出时等待。
	// id 职责：会话标识；使用：映射 key；边界：创建后不变。
	id            string
	assistantType string
	// title 职责：会话标题；使用：列表展示；边界：创建时确定，空标题会话由首条用户任务自动命名。
	title string
	// autoTitle 职责：标识标题是否等待首条用户任务替换；使用：SendMessage 首次写入任务标题；边界：显式传入标题时为 false。
	autoTitle bool
	// systemPromptSent 职责：兼容既有会话记录；使用：记录曾构造提示词；边界：不控制后续发送。
	systemPromptSent bool
	// status 职责：运行状态；使用：前端展示；边界：idle/thinking/calling_tool/error。
	status string
	// running 职责：是否正在运行；使用：单会话单飞；边界：与 cancel 同步维护。
	running bool
	// cancel 职责：取消当前运行的函数；使用：CancelSession/DeleteSession/Shutdown；边界：无运行时为 nil。
	cancel context.CancelFunc
	// messages 职责：消息历史；使用：展示与模型上下文；边界：最多 DefaultMaxMessages 条。
	messages []ChatMessage
	// stream 职责：保留当前推理轮次的流式预览；使用：GetSession 和终态持久化；边界：不写入模型历史。
	stream *sessionStream
	// model 职责：固定本次用户请求的连接；使用：后台任务自动恢复；边界：下次发送时替换。
	model runModel
	// pendingTaskNotices 职责：运行中收到、等待在下一轮模型推理前合并的任务通知；使用：避免插入到 tool_calls 与 tool 结果之间；边界：随轮次边界清空。
	pendingTaskNotices []ChatMessage
	// autoResumePaused 职责：用户停止后挂起自动恢复；使用：直到用户再次发送消息才解除。
	autoResumePaused bool
	// autoResumeCount 职责：当前用户消息轮次内已触发自动恢复次数；使用：恢复次数上限保护。
	autoResumeCount int
	// permissionAborted 职责：标识本会话是否因权限不足中止过敏感操作；使用：阻止任务终态自动恢复恢复受限操作；边界：用户发送新消息时重置。
	permissionAborted bool
	// autoResumePending 职责：会话空闲但等待自动恢复槽位；使用：全局单飞占用时排队。
	autoResumePending bool
	// autoResumeQueuedAt 职责：进入自动恢复等待的时间戳（毫秒）；使用：等待超时降级为仅展示通知。
	autoResumeQueuedAt int64
	// activeGroupID 职责：当前用户请求的消息组标识；使用：为模型过程消息补充关联字段；边界：下一次用户请求开始时替换。
	activeGroupID string
	// createdAt 职责：创建时间戳（毫秒）；使用：排序；边界：不变。
	createdAt int64
	// updatedAt 职责：最近更新时间戳（毫秒）；使用：排序与刷新；边界：每次追加消息更新。
	updatedAt int64
}

// toDTO 将内存会话转换为前端 DTO。
// 使用：CreateSession/GetSession 在持锁状态下调用；边界：复制消息切片，工具参数与结果按 UI 上限裁剪后返回，避免调用方并发修改。
func (state *sessionState) toDTO() SessionDTO {
	// 预览独立于落盘窗口。满 200 条时可临时显示一条，取消与正常结束都原位替换同一个 ID。
	messages := make([]ChatMessage, 0, len(state.messages)+1)
	for _, message := range state.messages {
		messages = append(messages, message.forView())
	}
	if state.stream != nil && state.stream.message.ID != "" {
		messages = append(messages, state.stream.message)
	}
	return SessionDTO{
		ID: state.id, AssistantType: state.assistantType,
		Generation: state.generation,
		Revision:   state.revision,
		Title:      state.title,
		Running:    state.running,
		Status:     state.status,
		Messages:   messages,
		CreatedAt:  state.createdAt,
		UpdatedAt:  state.updatedAt,
	}
}

// appendMessageLocked 职责：原子追加内存消息并捕获写回和增量；使用：用户、工具和终态提交；边界：先核实实例身份，锁内无 SQLite、IPC 或回调。
func (s *AgentService) appendMessageLocked(state *sessionState, message ChatMessage) (ChatMessage, error) {
	if s.sessions[state.id] != state {
		return ChatMessage{}, errors.New("会话不存在")
	}
	if message.ID == "" {
		message.ID = s.nextID("message")
	}
	if message.CreatedAt == 0 {
		message.CreatedAt = time.Now().UnixMilli()
	}
	if message.GroupID == "" {
		message.GroupID = state.activeGroupID
	}
	row, err := s.messageModel(state.id, message)
	if err != nil {
		return ChatMessage{}, err
	}
	s.flushStreamLocked(state)
	state.revision++
	row.Revision = state.revision
	state.messages = append(state.messages, message)
	state.updatedAt = message.CreatedAt
	d := state.deltaLocked(message)
	d.RemovedMessageIDs = state.trimMessagesLocked()
	view := message.forView()
	d.Message = &view
	event := sessionChange{row: state.toModel(state.updatedAt), message: &row, frame: d}
	if message.Role == "user" {
		d.Title = state.title
		event.listID = state.id
	}
	if message.Role == "notification" {
		event.listID = state.id
	}
	s.changes = append(s.changes, event)
	return message, nil
}

// emitSessionUpdated 职责：通知侧栏和终态版本；使用：新增、标题、忙闲或删除时；边界：仅含标识与版本，供最后一帧丢失时核对。
func (s *AgentService) emitSessionUpdated(change sessionChange) {
	if ctx := core.GLOBAL.RuntimeContext; ctx != nil {
		generation, revision := change.row.Generation, change.row.Revision
		if change.frame != nil {
			generation, revision = change.frame.Generation, change.frame.Revision
		}
		runtime.EventsEmit(ctx, agentConstant.EventSessionUpdated, map[string]any{"sessionId": change.listID, "generation": generation, "revision": revision, "deleted": change.deleted})
	}
}

// SendMessage 追加用户消息并异步启动一轮对话。
// 使用：前端发送按钮；边界：空文本、会话不存在、未配置、会话或全局忙碌时返回中文错误且不改变历史。
func (s *AgentService) SendMessage(sessionID string, text string) error {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return errors.New("消息内容不能为空")
	}
	if len([]rune(trimmed)) > 4000 {
		return errors.New("消息内容过长，请控制在 4000 字以内")
	}
	id := strings.TrimSpace(sessionID)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("AI 助手正在关闭")
	}
	var previous runModel
	if current := s.sessions[id]; current != nil {
		previous = current.model
	}
	s.mu.Unlock()
	model, err := s.snapshotRunModel(previous)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.unlockSessions()
		return errors.New("AI 助手正在关闭")
	}
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		s.unlockSessions()
		return err
	}
	state, ok := s.sessions[id]
	if !ok {
		s.unlockSessions()
		return errors.New("会话不存在")
	}
	if state.running {
		s.unlockSessions()
		return errors.New("当前会话正在运行，请等待完成或先停止")
	}
	if s.runningID != "" {
		s.unlockSessions()
		return errors.New("已有会话正在运行，请等待完成或先停止")
	}
	if err := s.flushPendingTaskNoticesLocked(state); err != nil {
		s.unlockSessions()
		return errors.New("保存待处理任务通知失败：" + err.Error())
	}
	previousTitle := state.title
	previousAutoTitle := state.autoTitle
	previousGroupID := state.activeGroupID
	// 未显式命名的会话使用首条用户任务作为标题，取首行并压缩空白，长度与创建接口保持一致。
	if state.autoTitle {
		title := trimmed
		if lineEnd := strings.IndexAny(title, "\r\n"); lineEnd >= 0 {
			title = title[:lineEnd]
		}
		title = strings.Join(strings.Fields(title), " ")
		if title != "" {
			if len([]rune(title)) > 60 {
				title = string([]rune(title)[:60])
			}
			state.title = title
			state.autoTitle = false
		}
	}
	groupID := s.nextID("group")
	state.activeGroupID = groupID
	userMessage, err := s.appendMessageLocked(state, ChatMessage{
		Role:    "user",
		Content: trimmed,
		Kind:    "user",
		Status:  "done",
		GroupID: groupID,
	})
	if err != nil {
		state.title = previousTitle
		state.autoTitle = previousAutoTitle
		state.activeGroupID = previousGroupID
		s.unlockSessions()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.statusLocked(state, true, agentConstant.StatusThinking)
	state.runs.Add(1)
	state.cancel = cancel
	state.model = model
	state.autoResumePaused = false
	state.autoResumeCount = 0
	state.autoResumePending = false
	state.autoResumeQueuedAt = 0
	state.permissionAborted = false
	s.runningID = id
	s.lastChat = id
	s.unlockSessions()
	s.coord.NewInstruction(id)
	if model.provider != agentConstant.AccountProvider {
		audit.RecordUserInput(id, groupID, userMessage.ID, trimmed)
	}
	go s.runLoop(ctx, state, model)
	return nil
}

// trimMessagesLocked 在真实追加超限时计算一次同进同出的窗口。按原顺序生成淘汰表，
// 供当前消息帧和写回任务共用。流式片段、状态和快照不参与裁剪。
func (state *sessionState) trimMessagesLocked() []string {
	if len(state.messages) <= agentConstant.DefaultMaxMessages {
		return nil
	}
	entries := make([]agentStore.HistoryEntry, len(state.messages))
	for i, m := range state.messages {
		entries[i] = agentStore.HistoryEntry{Role: m.Role, Calls: len(m.ToolCalls) > 0, Important: agentStore.ImportantHistory(m.TaskID, m.Status, m.IsError)}
	}
	indices := agentStore.HistoryWindow(entries, agentConstant.DefaultMaxMessages)
	kept := make([]ChatMessage, 0, len(indices))
	removed := make([]string, 0, len(entries)-len(indices))
	for i, message := range state.messages {
		if len(kept) < len(indices) && indices[len(kept)] == i {
			kept = append(kept, message)
		} else {
			removed = append(removed, message.ID)
		}
	}
	state.messages = kept
	return removed
}
