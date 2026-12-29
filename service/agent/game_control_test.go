package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/helper/agent/llm"
	agentMCP "DysonSphereBox/helper/agent/mcp"
	"DysonSphereBox/helper/agent/store"
	"DysonSphereBox/helper/gamebridge"
	"github.com/gorilla/websocket"
)

// TestDefenseWakeOnce 职责：验证程序触发防御查询并合并同一轮敌情；使用：模拟模型与实时能力目录；边界：只发只读查询。
func TestDefenseWakeOnce(t *testing.T) {
	setupAgentSessionDB(t)
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	group := &ServiceGroup{}
	group.RegisterServices()
	defer group.Shutdown()
	g := &group.GameAssistantService
	caps := []gamebridge.Capability{{Name: "game.darkfog.status", Kind: "query", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	g.owner, g.id, g.lastTask, g.loaded = "local", "defense-goal", "defense-group", true
	g.goal = GameGoalView{ID: g.id, Objective: "保护机甲", BoundSessionID: "save-1"}
	g.world = gamebridge.WorldObservation{SessionID: "save-1", Phase: "running", Mode: "single", Tick: "100", ObservedAt: time.Now().UnixMilli(), Capabilities: caps}
	g.worldStatus, g.controlMode = "ready", "defense"
	_, cancelMonitor := context.WithCancel(t.Context())
	g.monitorCancel = cancelMonitor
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
		reply := llm.Message{Role: "assistant", Content: "已核查防御风险"}
		if last.Role != "tool" {
			if len(input.Tools) != 1 || input.Tools[0].Function.Name != "query_game_darkfog_status" {
				t.Errorf("防御唤醒出现越权工具：%+v", input.Tools)
			}
			reply.ToolCalls = []llm.ToolCall{{ID: "defense-query", Type: "function", Function: llm.ToolCallFunction{Name: "query_game_darkfog_status", Arguments: `{}`}}}
			reply.Content = ""
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": reply}}})
	}))
	defer server.Close()
	if _, err := group.AgentService.SaveSettings(SaveSettingsRequest{Provider: "custom", BaseURL: server.URL, Model: "test"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serveSpecialistPlugin(ctx, root, caps, 3101, "query") }()
	g.maybeStartDefenseCheck()
	waitForAssistant(t, func() bool { return !g.GetSnapshot().Running })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	snapshot := g.GetSnapshot()
	if len(snapshot.Messages) != 1 || snapshot.Messages[0].Status != "done" || snapshot.Messages[0].ToolName != "防御与战斗" {
		t.Fatalf("未收到防御角色结果：%+v", snapshot.Messages)
	}
	g.maybeStartDefenseCheck()
	if g.GetSnapshot().Running || len(g.GetSnapshot().Messages) != 1 {
		t.Fatal("同一场敌情重复唤醒防御角色")
	}
}

// TestDirectGameActionJournal 职责：核对工具助手直聊也经过写入仲裁和持久化；使用：统一 MCP Handler 集成测试；边界：仅模拟插件。
func TestDirectGameActionJournal(t *testing.T) {
	service, session := newPermissionTestService(t, "")
	setTestAgentConfig(t, agentConstant.ConfigKeyAllowGameWrite, "true")
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	ctx, cancel := context.WithTimeout(agentMCP.WithAgentSessionID(t.Context(), session), 20*time.Second)
	defer cancel()
	id := "direct-op-1"
	done := make(chan error, 1)
	go func() { done <- serveActionProtocol(ctx, root, id, "applied") }()
	raw := json.RawMessage(`{"name":"game.mining.place","args":{"siteId":9},"sessionId":"save-1","operationId":"direct-op-1"}`)
	content, isError, err := service.callMCPTool(ctx, "execute_game_action", raw)
	if pluginErr := <-done; pluginErr != nil {
		t.Fatal(pluginErr)
	}
	if err != nil || isError || !strings.Contains(content, "applied") {
		t.Fatalf("直接调用失败：%s %v %v", content, isError, err)
	}
	a, err := store.LoadGameAction("local", id)
	if err != nil || a.Status != "applied" {
		t.Fatalf("直聊动作台账异常：%+v %v", a, err)
	}
	_, isError, err = service.callMCPTool(ctx, "execute_game_action", raw)
	if err != nil || !isError {
		t.Fatal("重复操作未拒绝")
	}
}

// TestGameActionControlRoundTrip 职责：核对动作审批、敌情停发、未知结果与原编号恢复；使用：模拟插件协议集成测试；边界：不会修改真实存档。
func TestGameActionControlRoundTrip(t *testing.T) {
	setupAgentSessionDB(t)
	setTestAgentConfig(t, agentConstant.ConfigKeyAllowGameWrite, "true")
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	group := &ServiceGroup{}
	group.RegisterServices()
	defer group.Shutdown()
	g := &group.GameAssistantService
	world := gamebridge.WorldObservation{SessionID: "save-1", Phase: "running", Mode: "single", Tick: "100", ObservedAt: time.Now().UnixMilli()}
	g.owner, g.id, g.loaded = "local", "goal-1", true
	g.goal = GameGoalView{ID: g.id, Objective: "建造矿机", BoundSessionID: world.SessionID}
	g.world, g.worldStatus = world, "ready"
	propose := func() string {
		id, err := g.specialistActionProposal("local", g.id, "task-1", "gathering", world)(t.Context(), "game.mining.place", map[string]any{"siteId": 9}, map[string]any{"data": map[string]any{"executable": true}})
		if err != nil || id == "" {
			t.Fatalf("创建预演失败：%s %v", id, err)
		}
		return id
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	runPlugin := func(id, mode string, call func() error) error {
		done := make(chan error, 1)
		go func() { done <- serveActionProtocol(ctx, root, id, mode) }()
		err := call()
		if pluginErr := <-done; pluginErr != nil {
			t.Fatal(pluginErr)
		}
		return err
	}
	first := propose()
	if err := runPlugin(first, "applied", func() error { return g.ApproveGameAction(first) }); err != nil {
		t.Fatal(err)
	}
	a, err := store.LoadGameAction("local", first)
	if err != nil || a.Status != "applied" {
		t.Fatalf("执行回执未持久化：%+v %v", a, err)
	}
	if err := g.ApproveGameAction(first); err == nil {
		t.Fatal("重复审批被接受")
	}
	second := propose()
	if err := runPlugin(second, "disconnect", func() error { return g.ApproveGameAction(second) }); err == nil {
		t.Fatal("断线未报告错误")
	}
	a, err = store.LoadGameAction("local", second)
	if err != nil || a.Status != "unknown" {
		t.Fatalf("未知结果未持久化：%+v %v", a, err)
	}
	third := propose()
	if err := g.ApproveGameAction(third); err == nil {
		t.Fatal("未决动作未锁定资源")
	}
	if err := runPlugin(second, "recover", func() error { return g.RecoverGameAction(second) }); err != nil {
		t.Fatal(err)
	}
	a, err = store.LoadGameAction("local", second)
	if err != nil || a.Status != "applied" {
		t.Fatalf("原编号恢复失败：%+v %v", a, err)
	}
	if err := runPlugin(third, "threat", func() error { return g.ApproveGameAction(third) }); err == nil {
		t.Fatal("满值敌情未阻止执行")
	}
	a, err = store.LoadGameAction("local", third)
	if err != nil || a.Status != "blocked" || g.GetSnapshot().Control.Mode != "defense" {
		t.Fatalf("防御状态不正确：%+v %v", a, err)
	}
	fourth := propose()
	g.Stop()
	if err := g.ApproveGameAction(fourth); err == nil {
		t.Fatal("停止后的旧控制权仍有效")
	}
}

// serveActionProtocol 职责：模拟动作提交、满值敌情、断线和原操作查询；使用：P7 集成测试；边界：收到意外执行包即失败。
func serveActionProtocol(ctx context.Context, root, id, mode string) error {
	path := filepath.Join(root, "DysonSphereBox", "bridge", "endpoint.json")
	var endpoint struct{ Port int }
	for endpoint.Port == 0 {
		raw, _ := os.ReadFile(path)
		_ = json.Unmarshal(raw, &endpoint)
		if endpoint.Port > 0 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, fmt.Sprintf("ws://127.0.0.1:%d/bridge", endpoint.Port), nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(deadline)
	if err := conn.WriteJSON(map[string]any{"msgType": "seq", "opcode": 1, "seq": 1, "data": map[string]any{"protocolVersion": 1}}); err != nil {
		return err
	}
	var hello map[string]any
	if err := conn.ReadJSON(&hello); err != nil {
		return err
	}
	opcodes := []int{2, 3, 3101, 3102, 3, 3101}
	if mode == "recover" {
		opcodes = []int{2, 5}
	} else if mode == "threat" {
		opcodes = []int{2, 3, 3101, 3102}
	}
	state := map[string]any{"sessionId": "save-1", "phase": "running", "mode": "single", "tick": "100", "planetId": nil, "saveRef": nil}
	for i, opcode := range opcodes {
		var req struct {
			Opcode, Seq int
			Data        map[string]any
		}
		if err := conn.ReadJSON(&req); err != nil {
			return err
		}
		if req.Opcode != opcode {
			return fmt.Errorf("want %d got %d", opcode, req.Opcode)
		}
		var response any = state
		switch opcode {
		case 2:
			response = map[string]any{"revision": 1, "services": []map[string]any{{"name": "game.mining.place", "kind": "action", "opcode": 3101, "inputSchema": map[string]any{}, "outputSchema": map[string]any{}}, {"name": "game.darkfog.status", "kind": "query", "opcode": 3102, "inputSchema": map[string]any{}, "outputSchema": map[string]any{}}}, "nextCursor": nil}
		case 3101:
			if i == 2 {
				if req.Data["phase"] != "preview" {
					return fmt.Errorf("expected preview")
				}
				response = map[string]any{"executable": true}
			}
			if i == 5 {
				if req.Data["phase"] != "execute" || req.Data["operationId"] != id || req.Data["sessionId"] != "save-1" {
					return fmt.Errorf("wrong operation: %v", req.Data)
				}
				if mode == "disconnect" {
					return nil
				}
				response = map[string]any{"sessionId": "save-1", "operationId": id, "status": "applied", "message": "已放置", "facts": map[string]any{"entityId": 1}}
			}
		case 3102:
			response = map[string]any{"tick": "100", "reason": "OK", "combatMode": false}
			if mode == "threat" {
				response = map[string]any{"tick": "101", "reason": "OK", "combatMode": true, "planetId": 101, "starId": 1, "groundBases": []any{map[string]any{"baseId": 1, "threat": 100, "maxThreat": 100, "waves": 0}}, "spaceHives": []any{}}
			}
		case 5:
			if req.Data["operationId"] != id || req.Data["sessionId"] != "save-1" {
				return fmt.Errorf("wrong recovery: %v", req.Data)
			}
			response = map[string]any{"sessionId": "save-1", "operationId": id, "status": "applied", "message": "原回执"}
		}
		if err := conn.WriteJSON(map[string]any{"msgType": "ack", "opcode": opcode, "ack": req.Seq, "code": 0, "data": response}); err != nil {
			return err
		}
	}
	if mode == "threat" {
		var extra any
		if err := conn.ReadJSON(&extra); err == nil {
			return fmt.Errorf("敌情后收到额外请求：%v", extra)
		}
	}
	return nil
}
