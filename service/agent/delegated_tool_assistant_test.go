package agent

// 文件职责：验证工具助手子智能体复用真实 MCP 查询与独立运行身份。
// 使用：后端集成测试；边界：临时数据库与本地模拟模型，不访问真实外部模型或游戏存档。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/agent/llm"
	agentMCP "DysonSphereBox/helper/agent/mcp"
	"DysonSphereBox/helper/agent/registry"
	"DysonSphereBox/helper/agent/skill"
)

// TestDelegatedToolAssistant 职责：覆盖真实图鉴 Handler、并发玩家聊天和权限隔离；使用：P3 端到端服务测试；边界：模型返回受控工具调用。
func TestDelegatedToolAssistant(t *testing.T) {
	setupAgentSessionDB(t)
	group := &ServiceGroup{}
	group.RegisterServices()
	tool, game := &group.AgentService, &group.GameAssistantService
	visibilityPath := filepath.Join(t.TempDir(), "visibility.json")
	tool.visibilityFileOverride = visibilityPath
	if err := os.WriteFile(visibilityPath, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	directStarted := make(chan struct{}, 1)
	directRelease := make(chan struct{}, 1)
	delegateStarted := make(chan struct{}, 1)
	cancelStarted := make(chan struct{}, 1)
	delegateRelease := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []llm.Message         `json:"messages"`
			Tools    []llm.ToolDefEnvelope `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		last := input.Messages[len(input.Messages)-1]
		reply := llm.Message{Role: "assistant"}
		switch last.Content {
		case "玩家直聊":
			directStarted <- struct{}{}
			select {
			case <-directRelease:
			case <-r.Context().Done():
				return
			}
			reply.Content = "直聊结果"
		case "取消委派":
			cancelStarted <- struct{}{}
			<-r.Context().Done()
			return
		case "查询铁矿", "越权查询":
			if len(input.Tools) != 1 || input.Tools[0].Function.Name != "search_encyclopedia" {
				t.Errorf("委派工具范围错误：%+v", input.Tools)
			}
			for _, message := range input.Messages {
				if message.Content == "玩家直聊" {
					t.Error("委派泄露直聊历史")
				}
			}
			name := "search_encyclopedia"
			if last.Content == "越权查询" {
				name = "delete_mod"
			} else {
				delegateStarted <- struct{}{}
				select {
				case <-delegateRelease:
				case <-r.Context().Done():
					return
				}
			}
			reply.ToolCalls = []llm.ToolCall{{ID: "query-1", Type: "function", Function: llm.ToolCallFunction{Name: name, Arguments: `{"keyword":"铁矿","kind":"item","limit":1}`}}}
		default:
			if last.Role != "tool" || last.ToolCallID != "query-1" || !strings.Contains(last.Content, "铁矿") {
				t.Errorf("期望真实图鉴结果，收到 %+v", last)
			}
			reply.Content = "已查询铁矿图鉴"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": reply}}})
	}))
	defer server.Close()
	defer group.Shutdown()
	if _, err := tool.SaveSettings(SaveSettingsRequest{Provider: "custom", BaseURL: server.URL, Model: "test"}); err != nil {
		t.Fatal(err)
	}
	direct, err := tool.CreateSession("玩家测试")
	if err != nil {
		t.Fatal(err)
	}
	if err := tool.SendMessage(direct.ID, "玩家直聊"); err != nil {
		t.Fatal(err)
	}
	waitSignal := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Fatal("模型请求超时")
		}
	}
	waitSignal(directStarted)
	req := registry.Request{World: "planning", Chain: "query-chain", TaskID: "query-task", Brief: "查询铁矿", Signature: registry.Signature{Action: "encyclopedia"}, Player: skill.Scope{BoxTools: []string{"search_encyclopedia", "delete_mod"}}, Requested: skill.Scope{BoxTools: []string{"search_encyclopedia", "delete_mod"}}}
	type outcome struct {
		result delegatedToolResult
		err    error
	}
	finished := make(chan outcome, 1)
	go func() {
		result, err := game.executeToolAssistant(context.Background(), req)
		finished <- outcome{result, err}
	}()
	waitSignal(delegateStarted)
	if len(tool.ListSessions()) != 1 {
		t.Fatal("委派污染玩家聊天列表")
	}
	tool.mu.Lock()
	internalID := ""
	for id := range tool.delegatedRuns {
		internalID = id
	}
	tool.mu.Unlock()
	if internalID == "" {
		t.Fatal("没有内部 MCP 身份")
	}
	ctx := agentMCP.WithAgentGroupID(agentMCP.WithAgentSessionID(context.Background(), internalID), req.TaskID)
	denied := tool.authorizeToolCall(ctx, "get_encyclopedia_entry", json.RawMessage(`{"key":"item:iron-ore"}`))
	if denied.Allowed {
		t.Fatal("委派调用了任务范围之外的图鉴工具")
	}
	wrongGroup := agentMCP.WithAgentGroupID(ctx, "another-task")
	if tool.authorizeToolCall(wrongGroup, "search_encyclopedia", json.RawMessage(`{}`)).Allowed {
		t.Fatal("伪造任务归属被接受")
	}
	if err := os.WriteFile(visibilityPath, []byte(`{"hiddenTools":["search_encyclopedia"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, isError, err := tool.callMCPTool(ctx, "search_encyclopedia", json.RawMessage(`{}`)); err != nil || !isError {
		t.Fatal("权限撤销后旧任务仍能执行")
	}
	if err := os.WriteFile(visibilityPath, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	delegateRelease <- struct{}{}
	select {
	case done := <-finished:
		if done.err != nil || done.result.Status != "done" || done.result.Output != "已查询铁矿图鉴" || len(done.result.Evidence) != 1 || done.result.Evidence[0].IsError {
			t.Fatalf("委派失败：%+v %v", done.result, done.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("委派未结束")
	}
	if tool.authorizeToolCall(ctx, "search_encyclopedia", json.RawMessage(`{}`)).Allowed {
		t.Fatal("运行结束后仍具有 MCP 权限")
	}
	snapshot, err := tool.GetSession(direct.ID)
	if err != nil || !snapshot.Running {
		t.Fatalf("委派干扰玩家直聊：%+v %v", snapshot, err)
	}
	req.TaskID = "rejected-task"
	req.Chain = "rejected-chain"
	req.Brief = "越权查询"
	result, err := game.executeToolAssistant(context.Background(), req)
	if err == nil || result.Status != "error" || len(result.Evidence) != 0 {
		t.Fatalf("未阻止越权模型调用：%+v %v", result, err)
	}
	req.TaskID, req.Chain, req.Brief = "cancel-task", "cancel-chain", "取消委派"
	cancelCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { result, err := game.executeToolAssistant(cancelCtx, req); finished <- outcome{result, err} }()
	waitSignal(cancelStarted)
	cancel()
	select {
	case done := <-finished:
		if done.err == nil || done.result.Status != "canceled" {
			t.Fatalf("取消委派失败：%+v %v", done.result, done.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("委派取消未退出")
	}
	snapshot, err = tool.GetSession(direct.ID)
	if err != nil || !snapshot.Running {
		t.Fatal("取消委派干扰了玩家直聊")
	}
	directRelease <- struct{}{}
	waitForAssistant(t, func() bool { s, _ := tool.GetSession(direct.ID); return !s.Running })
	snapshot, err = tool.GetSession(direct.ID)
	if err != nil || len(snapshot.Messages) != 2 || snapshot.Messages[1].Content != "直聊结果" {
		t.Fatalf("玩家直聊结果错误：%+v %v", snapshot, err)
	}
}
