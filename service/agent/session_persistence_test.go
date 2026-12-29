package agent

// 文件职责：验证 AI 会话与消息经 SQLite 持久化后的重启恢复、标题更新、历史裁剪、删除清理与数据库未就绪保护。
// 使用：go test ./service/agent；依赖临时 SQLite，不访问网络或真实用户数据库。
// 边界：不验证真实 LLM 推理、MCP 工具执行与前端渲染。

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	agentLLM "DysonSphereBox/helper/agent/llm"
	agentStore "DysonSphereBox/helper/agent/store"
	agentModel "DysonSphereBox/model/agent"
	systemModel "DysonSphereBox/model/system"
)

// setupAgentSessionDB 创建含配置与会话消息表的临时 SQLite，并接管全局数据库引用。
// 职责：为会话持久化测试提供单连接内存外 SQLite 与自动清理。
// 使用：会话持久化相关测试入口调用；边界：仅测试期间替换 core.GLOBAL.DB，结束后恢复原引用并关闭连接。
func setupAgentSessionDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "agent-session-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&systemModel.Config{}, &agentModel.Session{}, &agentModel.Message{}, &agentModel.GameGoal{}, &agentModel.GameAction{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	previous := core.GLOBAL.DB
	core.GLOBAL.DB = db
	t.Cleanup(func() {
		core.GLOBAL.DB = previous
		_ = sqlDB.Close()
	})
	return db
}

// TestAgentSessionPersistenceRoundTrip 验证会话、消息与工具调用在服务重建后完整恢复。
// 职责：覆盖空白会话复用、创建落库、自动标题更新时间、完整工具参数保留与运行态重置。
// 使用：会话持久化回归测试；边界：不启动后台模型循环。
func TestAgentSessionPersistenceRoundTrip(t *testing.T) {
	db := setupAgentSessionDB(t)
	first := &AgentService{}

	created, err := first.CreateSession("")
	if err != nil {
		t.Fatalf("create blank session: %v", err)
	}
	if created.Title != "新对话 1" || created.Running || created.Status != agentConstant.StatusIdle {
		t.Fatalf("unexpected created session: %+v", created)
	}
	reused, err := first.CreateSession("   ")
	if err != nil {
		t.Fatalf("reuse blank session: %v", err)
	}
	if reused.ID != created.ID {
		t.Fatalf("blank session reused %q, want %q", reused.ID, created.ID)
	}

	var stored agentModel.Session
	if err := db.Where("id = ?", created.ID).First(&stored).Error; err != nil {
		t.Fatalf("load created session row: %v", err)
	}
	if !stored.AutoTitle || stored.Title != "新对话 1" || stored.CreatedAt != created.CreatedAt || stored.UpdatedAt != created.UpdatedAt {
		t.Fatalf("stored session mismatch: %+v, created: %+v", stored, created)
	}

	explicit, err := first.CreateSession("  显式会话  ")
	if err != nil {
		t.Fatalf("create explicit session: %v", err)
	}
	if explicit.Title != "显式会话" {
		t.Fatalf("explicit session title = %q", explicit.Title)
	}

	fullArguments := `{"itemId":42,"padding":"` + strings.Repeat("x", 1200) + `"}`
	fullToolContent := `{"planId":"plan_1","detail":"` + strings.Repeat("y", 5000) + `"}`
	var (
		userMessage      ChatMessage
		assistantMessage ChatMessage
		toolMessage      ChatMessage
	)
	first.mu.Lock()
	state := first.sessions[created.ID]
	state.title = "检查蓝图"
	state.autoTitle = false
	state.activeGroupID = "group_persist"
	userMessage, err = first.appendMessageLocked(state, ChatMessage{
		Role:    "user",
		Content: "检查蓝图",
		Kind:    "user",
		Status:  "done",
	})
	if err == nil {
		assistantMessage, err = first.appendMessageLocked(state, ChatMessage{
			Role:      "assistant",
			Content:   "准备调用工具",
			Kind:      "intermediate",
			Status:    "running",
			ToolCalls: []ToolCallInfo{{ID: "call_1", Name: "solve_production", Arguments: fullArguments}},
		})
	}
	if err == nil {
		toolMessage, err = first.appendMessageLocked(state, ChatMessage{
			Role:       "tool",
			ToolName:   "solve_production",
			ToolCallID: "call_1",
			Content:    fullToolContent,
			Kind:       "tool",
			TaskID:     "task_1",
			Status:     "waiting_background",
		})
	}
	first.mu.Unlock()
	if err != nil {
		t.Fatalf("append session messages: %v", err)
	}
	if userMessage.ID == "" || userMessage.GroupID != "group_persist" || toolMessage.GroupID != "group_persist" {
		t.Fatalf("appended messages missing identity/group: user=%+v tool=%+v", userMessage, toolMessage)
	}
	if err := db.Where("id = ?", created.ID).First(&stored).Error; err != nil {
		t.Fatalf("reload updated session row: %v", err)
	}
	if stored.Title != "检查蓝图" || stored.AutoTitle || stored.UpdatedAt != toolMessage.CreatedAt {
		t.Fatalf("updated session row mismatch: %+v", stored)
	}

	reloaded := &AgentService{}
	summaries := reloaded.ListSessions()
	if len(summaries) != 2 {
		t.Fatalf("restored session summary count = %d, want 2", len(summaries))
	}
	foundCreated := false
	for _, summary := range summaries {
		if summary.ID != created.ID {
			continue
		}
		foundCreated = true
		if summary.Title != "检查蓝图" || summary.MessageCount != 3 || summary.Running || summary.Status != agentConstant.StatusIdle {
			t.Fatalf("unexpected restored summary: %+v", summary)
		}
	}
	if !foundCreated {
		t.Fatalf("restored summaries missing created session: %+v", summaries)
	}

	restoredDTO, err := reloaded.GetSession(created.ID)
	if err != nil {
		t.Fatalf("get restored session: %v", err)
	}
	if len(restoredDTO.Messages) != 3 || restoredDTO.Title != "检查蓝图" || restoredDTO.Running || restoredDTO.Status != agentConstant.StatusIdle {
		t.Fatalf("unexpected restored session DTO: %+v", restoredDTO)
	}
	if restoredDTO.Messages[0].ID != userMessage.ID || restoredDTO.Messages[0].Role != "user" || restoredDTO.Messages[0].Content != "检查蓝图" {
		t.Fatalf("unexpected restored user message: %+v", restoredDTO.Messages[0])
	}
	if got := restoredDTO.Messages[1]; len(got.ToolCalls) != 1 || got.ToolCalls[0].ID != "call_1" || got.ToolCalls[0].Name != "solve_production" {
		t.Fatalf("unexpected restored assistant tool calls: %+v", got)
	}
	if len([]rune(restoredDTO.Messages[1].ToolCalls[0].Arguments)) > 1001 {
		t.Fatalf("DTO should truncate restored tool arguments, got %d runes", len([]rune(restoredDTO.Messages[1].ToolCalls[0].Arguments)))
	}
	if got := restoredDTO.Messages[2]; got.ToolName != "solve_production" || got.ToolCallID != "call_1" || got.TaskID != "task_1" || got.Status != "waiting_background" || got.GroupID != "group_persist" {
		t.Fatalf("unexpected restored tool message: %+v", got)
	}
	if !strings.HasSuffix(restoredDTO.Messages[2].Content, "\n[已截断]") {
		t.Fatalf("DTO should truncate restored tool content, got tail %q", restoredDTO.Messages[2].Content[len(restoredDTO.Messages[2].Content)-16:])
	}

	reloaded.mu.Lock()
	restoredState := reloaded.sessions[created.ID]
	var restoredMessages []ChatMessage
	restoredAutoTitle := true
	if restoredState != nil {
		restoredMessages = append([]ChatMessage(nil), restoredState.messages...)
		restoredAutoTitle = restoredState.autoTitle
	}
	reloaded.mu.Unlock()
	if restoredState == nil || len(restoredMessages) != 3 {
		t.Fatalf("restored internal messages = %d, want 3", len(restoredMessages))
	}
	if restoredAutoTitle {
		t.Fatal("restored autoTitle = true, want false")
	}
	if restoredMessages[1].ToolCalls[0].Arguments != fullArguments {
		t.Fatal("restored internal tool arguments lost full payload")
	}
	if restoredMessages[2].Content != fullToolContent {
		t.Fatal("restored internal tool content lost full payload")
	}
	if restoredMessages[0].CreatedAt != userMessage.CreatedAt || restoredMessages[1].CreatedAt != assistantMessage.CreatedAt || restoredMessages[2].CreatedAt != toolMessage.CreatedAt {
		t.Fatal("restored message timestamps changed")
	}
}

// TestAgentSessionMessageTrimAndDeleteCascade 验证消息上限裁剪事务与会话删除清理。
// 职责：覆盖追加时刷新会话更新时间、仅保留最近消息、删除会话连同消息一起移除。
// 使用：持久化层回归测试；边界：使用固定上限 3 直接调用 helper/agent/store，避免写入 200 条消息。
func TestAgentSessionMessageTrimAndDeleteCascade(t *testing.T) {
	db := setupAgentSessionDB(t)
	now := time.Now().UnixMilli()
	sessionRow := agentModel.Session{ID: "trim_session", Title: "裁剪", CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&sessionRow).Error; err != nil {
		t.Fatalf("create trim session row: %v", err)
	}
	for index := 0; index < 5; index++ {
		row := agentModel.Message{
			MessageID: fmt.Sprintf("m_%d", index),
			SessionID: sessionRow.ID,
			Role:      "user",
			Content:   fmt.Sprintf("msg-%d", index),
			CreatedAt: now + int64(index),
		}
		updated := sessionRow
		updated.UpdatedAt = now + int64(index)
		if err := agentStore.AppendMessage(updated, row, 3); err != nil {
			t.Fatalf("append message %d: %v", index, err)
		}
	}
	var rows []agentModel.Message
	if err := db.Where("session_id = ?", sessionRow.ID).Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("load trimmed messages: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("trimmed message count = %d, want 3", len(rows))
	}
	if rows[0].MessageID != "m_2" || rows[1].MessageID != "m_3" || rows[2].MessageID != "m_4" {
		t.Fatalf("unexpected trimmed messages: %+v", rows)
	}
	var updatedSession agentModel.Session
	if err := db.Where("id = ?", sessionRow.ID).First(&updatedSession).Error; err != nil {
		t.Fatalf("load updated session row: %v", err)
	}
	if updatedSession.UpdatedAt != now+4 {
		t.Fatalf("session updatedAt = %d, want %d", updatedSession.UpdatedAt, now+4)
	}

	service := &AgentService{}
	if err := service.DeleteSession(sessionRow.ID); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	var messageCount int64
	if err := db.Model(&agentModel.Message{}).Where("session_id = ?", sessionRow.ID).Count(&messageCount).Error; err != nil {
		t.Fatalf("count deleted messages: %v", err)
	}
	if messageCount != 0 {
		t.Fatalf("deleted session left %d messages", messageCount)
	}
	var sessionCount int64
	if err := db.Model(&agentModel.Session{}).Where("id = ?", sessionRow.ID).Count(&sessionCount).Error; err != nil {
		t.Fatalf("count deleted sessions: %v", err)
	}
	if sessionCount != 0 {
		t.Fatalf("deleted session row still exists: %d", sessionCount)
	}
}

// TestAgentServiceDeleteRunningSessionSkipsAsyncPersistence 验证删除运行中会话后异步收尾不写回孤立数据。
// 职责：覆盖取消回调触发、迟到追加被拒绝、failRun/cancelRun/finishRun 对已删除会话的安全清理。
// 使用：运行态清理回归测试；边界：直接操作内存状态，不启动真实模型请求。
func TestAgentServiceDeleteRunningSessionSkipsAsyncPersistence(t *testing.T) {
	db := setupAgentSessionDB(t)
	service := &AgentService{}
	created, err := service.CreateSession("运行会话")
	if err != nil {
		t.Fatalf("create running session: %v", err)
	}
	canceled := false
	service.mu.Lock()
	state := service.sessions[created.ID]
	state.running = true
	state.status = agentConstant.StatusThinking
	state.cancel = func() { canceled = true }
	service.mu.Unlock()

	if err := service.DeleteSession(created.ID); err != nil {
		t.Fatalf("delete running session: %v", err)
	}
	if !canceled {
		t.Fatal("delete running session did not cancel run")
	}
	service.mu.Lock()
	_, appendErr := service.appendMessageLocked(state, ChatMessage{Role: "assistant", Content: "迟到消息", Kind: "final", Status: "canceled"})
	service.mu.Unlock()
	if appendErr == nil {
		t.Fatal("append to deleted session should fail")
	}
	service.cancelRun(state)
	service.failRun(state, "迟到失败")
	service.finishRun(state)

	var messageCount int64
	if err := db.Model(&agentModel.Message{}).Where("session_id = ?", created.ID).Count(&messageCount).Error; err != nil {
		t.Fatalf("count orphan messages: %v", err)
	}
	if messageCount != 0 {
		t.Fatalf("deleted running session wrote %d orphan messages", messageCount)
	}
	service.mu.Lock()
	_, stillExists := service.sessions[created.ID]
	runningID := service.runningID
	service.mu.Unlock()
	if stillExists || runningID != "" {
		t.Fatalf("deleted session state leaked: exists=%t runningID=%q", stillExists, runningID)
	}
}

// TestAgentSessionSystemPromptEveryRound 验证系统提示词在单个会话中每轮发送并兼容历史标记。
// 职责：覆盖首次构建模型历史包含 system 消息、后续请求继续包含、重启恢复后仍保持已发送标记以及不同会话互不影响。
// 使用：会话历史构建与持久化回归测试；边界：直接调用 buildLLMHistoryLocked，不发起真实模型请求。
func TestAgentSessionSystemPromptEveryRound(t *testing.T) {
	db := setupAgentSessionDB(t)
	service := &AgentService{}
	first, err := service.CreateSession("系统提示词会话")
	if err != nil {
		t.Fatalf("create first session: %v", err)
	}
	systemPrompt, promptErr := service.buildSystemPrompt("local", first.ID)
	if promptErr != nil {
		t.Fatalf("build system prompt: %v", promptErr)
	}
	if strings.TrimSpace(systemPrompt) == "" || strings.Contains(systemPrompt, "{{") {
		t.Fatalf("system prompt was not dynamically rendered: %q", systemPrompt)
	}
	service.mu.Lock()
	firstState := service.sessions[first.ID]
	_, appendErr := service.appendMessageLocked(firstState, ChatMessage{Role: "user", Content: "你好", Kind: "user", Status: "done"})
	var firstHistory []agentLLM.Message
	if appendErr == nil {
		firstHistory = service.buildLLMHistoryLocked(firstState, systemPrompt)
		_, appendErr = service.appendMessageLocked(firstState, ChatMessage{Role: "user", Content: "继续", Kind: "user", Status: "done"})
	}
	var secondHistory []agentLLM.Message
	if appendErr == nil {
		secondHistory = service.buildLLMHistoryLocked(firstState, systemPrompt)
	}
	service.mu.Unlock()
	if appendErr != nil {
		t.Fatalf("append messages: %v", appendErr)
	}
	if len(firstHistory) != 2 || firstHistory[0].Role != "system" || firstHistory[0].Content != systemPrompt {
		t.Fatalf("first request should include system prompt once: %+v", firstHistory)
	}
	if len(secondHistory) != 3 || secondHistory[0].Content != systemPrompt || secondHistory[0].Role != "system" {
		t.Fatalf("missing second prompt: %+v", secondHistory)
	}
	var stored agentModel.Session
	if err := db.Where("id = ?", first.ID).First(&stored).Error; err != nil {
		t.Fatalf("load stored session: %v", err)
	}
	if !stored.SystemPromptSent {
		t.Fatalf("stored session systemPromptSent = false, want true")
	}

	reloaded := &AgentService{}
	if _, err := reloaded.GetSession(first.ID); err != nil {
		t.Fatalf("restore first session: %v", err)
	}
	restoredPrompt, promptErr := reloaded.buildSystemPrompt("local", first.ID)
	if promptErr != nil {
		t.Fatalf("build restored system prompt: %v", promptErr)
	}
	reloaded.mu.Lock()
	restoredState := reloaded.sessions[first.ID]
	var restoredHistory []agentLLM.Message
	if restoredState != nil {
		restoredHistory = reloaded.buildLLMHistoryLocked(restoredState, restoredPrompt)
	}
	restoredFlag := restoredState != nil && restoredState.systemPromptSent
	reloaded.mu.Unlock()
	if restoredState == nil || !restoredFlag {
		t.Fatalf("restored session systemPromptSent = %t, want true", restoredFlag)
	}
	if len(restoredHistory) != 3 || restoredHistory[0].Content != restoredPrompt {
		t.Fatalf("missing restored prompt: %+v", restoredHistory)
	}
	second, err := reloaded.CreateSession("另一个会话")
	if err != nil {
		t.Fatalf("create second session: %v", err)
	}
	secondPrompt, promptErr := reloaded.buildSystemPrompt("local", second.ID)
	if promptErr != nil {
		t.Fatalf("build second system prompt: %v", promptErr)
	}
	reloaded.mu.Lock()
	secondHistory = reloaded.buildLLMHistoryLocked(reloaded.sessions[second.ID], secondPrompt)
	reloaded.mu.Unlock()
	if len(secondHistory) != 1 || secondHistory[0].Role != "system" || secondHistory[0].Content != secondPrompt {
		t.Fatalf("new session should send system prompt first: %+v", secondHistory)
	}
}

// TestAgentServiceSessionPersistenceRequiresDatabase 验证数据库未就绪时拒绝创建会话且不保留仅内存会话。
// 职责：覆盖首次加载失败、空列表降级与错误中文提示。
// 使用：启动顺序异常保护测试；边界：临时将全局数据库置空并在清理时恢复。
func TestAgentServiceSessionPersistenceRequiresDatabase(t *testing.T) {
	previous := core.GLOBAL.DB
	core.GLOBAL.DB = nil
	t.Cleanup(func() { core.GLOBAL.DB = previous })

	service := &AgentService{}
	if _, err := service.CreateSession(""); err == nil || !strings.Contains(err.Error(), "数据库") {
		t.Fatalf("create session without database error = %v", err)
	}
	if summaries := service.ListSessions(); len(summaries) != 0 {
		t.Fatalf("sessions listed without database: %+v", summaries)
	}
	service.mu.Lock()
	sessionCount := len(service.sessions)
	service.mu.Unlock()
	if sessionCount != 0 {
		t.Fatalf("in-memory sessions created without database: %d", sessionCount)
	}
}
