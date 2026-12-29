package agent

// 文件职责：验证主模型委派、结果回传及后台种子任务归属。
// 使用：P4 服务集成测试；边界：模拟模型和后台回执，图鉴查询使用真实 MCP Handler。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/helper/agent/llm"
	agentMCP "DysonSphereBox/helper/agent/mcp"
	"DysonSphereBox/helper/agent/registry"
	"DysonSphereBox/helper/agent/skill"
)

// TestGameAssistantDelegationRoundTrip 职责：覆盖玩家输入、主模型委派、真实 MCP 查询及主模型续轮；使用：游戏助手端到端回归；边界：本地模型模拟器不连接真实模型服务。
func TestGameAssistantDelegationRoundTrip(t *testing.T) {
	setupAgentSessionDB(t)
	group := &ServiceGroup{}
	group.RegisterServices()
	tool, game := &group.AgentService, &group.GameAssistantService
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
		makeCall := func(id, name, args string) {
			reply.ToolCalls = []llm.ToolCall{{ID: id, Type: "function", Function: llm.ToolCallFunction{Name: name, Arguments: args}}}
		}
		switch {
		case last.Content == "帮我查询铁矿图鉴":
			if len(input.Tools) < 2 || input.Tools[0].Function.Name != delegateToolName {
				t.Error("主模型缺少委派工具")
			}
			makeCall("delegate-1", delegateToolName, `{"brief":"查铁矿","tools":["search_encyclopedia"]}`)
		case last.Content == "查铁矿":
			if len(input.Tools) != 1 || input.Tools[0].Function.Name != "search_encyclopedia" {
				t.Error("子模型工具范围不正确")
			}
			makeCall("query-1", "search_encyclopedia", `{"keyword":"铁矿","kind":"item","limit":1}`)
		case last.Role == "tool" && last.ToolCallID == "query-1":
			if !strings.Contains(last.Content, "铁矿") {
				t.Errorf("未返回真实图鉴：%s", last.Content)
			}
			reply.Content = "铁矿图鉴查询完成"
		case last.Role == "tool" && last.ToolCallID == "delegate-1":
			if !strings.Contains(last.Content, "铁矿图鉴查询完成") || !strings.Contains(last.Content, "search_encyclopedia") {
				t.Errorf("主模型未收到查询证据：%s", last.Content)
			}
			reply.Content = "已根据工具助手回执整理铁矿图鉴"
		default:
			t.Errorf("unexpected model message: %+v", last)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": reply}}})
	}))
	defer server.Close()
	defer group.Shutdown()
	if _, err := tool.SaveSettings(SaveSettingsRequest{Provider: "custom", BaseURL: server.URL, Model: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := game.SendMessage("帮我查询铁矿图鉴"); err != nil {
		t.Fatal(err)
	}
	waitForAssistant(t, func() bool { return !game.GetSnapshot().Running })
	snapshot := game.GetSnapshot()
	if len(snapshot.Messages) != 3 || snapshot.Messages[1].Kind != "delegation" || snapshot.Messages[1].Status != "done" || snapshot.Messages[2].Content != "已根据工具助手回执整理铁矿图鉴" {
		t.Fatalf("游戏助手结果未交付：%+v", snapshot)
	}
	if len(tool.ListSessions()) != 0 {
		t.Fatal("工具助手直聊列表被委派污染")
	}
}

// TestDelegatedSeedTaskRouting 职责：验证异步终态通知与取消只作用于真实归属；使用：模拟 Worker 回执；边界：不启动前端 WASM 引擎。
func TestDelegatedSeedTaskRouting(t *testing.T) {
	setupAgentSessionDB(t)
	group := &ServiceGroup{}
	group.RegisterServices()
	tool, game := &group.AgentService, &group.GameAssistantService
	scope := skill.Scope{BoxTools: []string{"start_seed_galaxy_query_task"}}
	lease, err := game.registerTask(registry.Request{Owner: "local", World: "planning", Role: "tool_assistant", TaskID: "async-query", Chain: "async-chain", Brief: "查询种子", Player: scope, Requested: scope, ExpiresAt: time.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	id, run, err := tool.attachDelegatedRun(context.Background(), &game.registry, lease, "local")
	if err != nil {
		t.Fatal(err)
	}
	defer tool.detachDelegatedRun(id, run)
	makeTask := func(taskID, owner string) {
		tool.seedTasks.add(&seedTask{ID: taskID, Kind: agentConstant.SeedTaskKindQuery, Status: agentConstant.TaskRunning, OwnerSessionID: owner})
		tool.registerTaskNotice(taskID, owner, lease.TaskID, "mcp", "start_seed_galaxy_query_task")
	}
	makeTask("seed_owned", id)
	makeTask("seed_other", "other-session")
	makeTask("seed_cancel", id)
	if !tool.seedTasks.complete("seed_owned", json.RawMessage(`{"summary":"模拟种子查询完成","seed":"00000001"}`), "完成", "完成", nil) {
		t.Fatal("模拟回执失败")
	}
	task, _ := tool.seedTasks.get("seed_owned")
	tool.handleTaskNotification(context.Background(), task.toTaskDetailed())
	tool.handleTaskNotification(context.Background(), task.toTaskDetailed())
	ctx := agentMCP.WithAgentGroupID(agentMCP.WithAgentSessionID(run.ctx, id), lease.TaskID)
	content, isError, err := tool.awaitDelegatedSeed(ctx, run, id, "seed_owned", "start_seed_galaxy_query_task")
	if err != nil || isError || !strings.Contains(content, "00000001") {
		t.Fatalf("后台回执错误：%s %v", content, err)
	}
	if _, _, err := tool.awaitDelegatedSeed(ctx, run, id, "seed_other", "start_seed_galaxy_query_task"); err == nil {
		t.Fatal("越权读取后台任务")
	}
	run.asyncMu.Lock()
	count := len(run.terminalSeeds)
	run.asyncMu.Unlock()
	if count != 1 {
		t.Fatal("终态通知重复结算")
	}
	// 模拟用户停止本次委派。
	run.cancel()
	if _, _, err := tool.awaitDelegatedSeed(ctx, run, id, "seed_cancel", "start_seed_galaxy_query_task"); err == nil {
		t.Fatal("取消后仍等待后台任务")
	}
	canceled, _ := tool.seedTasks.get("seed_cancel")
	other, _ := tool.seedTasks.get("seed_other")
	if canceled.Status != agentConstant.TaskCanceled || other.Status != agentConstant.TaskRunning {
		t.Fatalf("取消影响错误任务：%s %s", canceled.Status, other.Status)
	}
	if len(tool.ListSessions()) != 0 {
		t.Fatal("后台事件误进入直聊列表")
	}
	visible := tool.ListSeedTasks()
	if len(visible) != 1 || visible[0].TaskID != "seed_other" {
		t.Fatalf("直聊任务列表包含内部委派：%+v", visible)
	}
	if _, err := tool.GetSeedTask("seed_owned"); err == nil {
		t.Fatal("直聊任务接口读取了委派种子回执")
	}
}
