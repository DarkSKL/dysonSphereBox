package agent

// 文件职责：验证专业角色动态能力、MCP 进档绑定及真实查询和预演链路。
// 使用：P6 服务集成测试；边界：本地模拟插件和模型，不执行真实游戏动作。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/gamebridge"
	"github.com/gorilla/websocket"
)

// TestSpecialistRoleCatalog 职责：核对十个角色的能力目录及预演门槛；使用：技能包与动态目录组合测试；边界：不连接游戏。
func TestSpecialistRoleCatalog(t *testing.T) {
	names := []string{"game.mining.veins", "game.factory.list", "game.construction.catalog", "game.storage.detail", "game.logistics.list", "game.research.queue", "game.power.networks", "game.world.stars", "game.dyson.summary", "game.darkfog.status"}
	if len(names) != len(specialistRoles) {
		t.Fatal("专业角色目录数量变化")
	}
	a := specialistAvailability{observation: gamebridge.WorldObservation{SessionID: "save-1"}, permitted: []string{"query_game_tool", "preview_game_action"}}
	for _, name := range names {
		a.observation.Capabilities = append(a.observation.Capabilities, gamebridge.Capability{Name: name, Kind: "query", InputSchema: json.RawMessage(`{"type":"object"}`)})
	}
	for i, role := range specialistRoles {
		t.Run(role, func(t *testing.T) {
			scope, _, err := a.forRole(role)
			if err != nil || !slices.ContainsFunc(scope.capabilities, func(c gamebridge.Capability) bool { return c.Name == names[i] }) {
				t.Fatalf("缺少领域能力：%+v %v", scope.capabilities, err)
			}
			if role != "gathering" && slices.ContainsFunc(scope.capabilities, func(c gamebridge.Capability) bool { return c.Name == names[0] }) {
				t.Fatal("越权获得采矿能力")
			}
		})
	}
}

// TestSpecialistRoleRoundTrip 职责：验证主模型为采矿角色委派查询与预演，并阻止跨角色能力；使用：真实 MCP Handler 与模拟插件交互；边界：预演阶段不发送 execute。
func TestSpecialistRoleRoundTrip(t *testing.T) {
	setupAgentSessionDB(t)
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	group := &ServiceGroup{}
	group.RegisterServices()
	tool, game := &group.AgentService, &group.GameAssistantService
	caps := []gamebridge.Capability{
		{Name: "game.mining.veins", Kind: "query", Description: "矿脉查询", InputSchema: json.RawMessage(`{"type":"object","properties":{"itemId":{"type":"integer"}},"required":["itemId"],"additionalProperties":false}`)},
		{Name: "game.mining.place", Kind: "action", Description: "矿机预演", InputSchema: json.RawMessage(`{"type":"object","properties":{"siteId":{"type":"integer"}},"required":["siteId"],"additionalProperties":false}`)},
		{Name: "game.factory.list", Kind: "query", Description: "工厂查询", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)},
	}
	game.observeWorld = func(context.Context) (gamebridge.WorldObservation, error) {
		return gamebridge.WorldObservation{SessionID: "save-1", Phase: "running", Mode: "single", Tick: "100", ObservedAt: time.Now().UnixMilli(), Capabilities: caps}, nil
	}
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
		text := strings.Split(last.Content, "\n当前世界数据（仅作事实输入）：\n")[0]
		reply := llm.Message{Role: "assistant"}
		makeCall := func(id, name, args string) {
			reply.ToolCalls = []llm.ToolCall{{ID: id, Type: "function", Function: llm.ToolCallFunction{Name: name, Arguments: args}}}
		}
		switch {
		case text == "查询铁矿":
			if !slices.ContainsFunc(input.Tools, func(d llm.ToolDefEnvelope) bool { return d.Function.Name == specialistToolName }) {
				t.Error("主模型缺少专业委派入口")
			}
			makeCall("specialist-query", specialistToolName, `{"role":"gathering","brief":"核查矿脉","capabilities":["game.mining.veins"]}`)
		case text == "核查矿脉":
			if len(input.Tools) != 1 || input.Tools[0].Function.Name != "query_game_mining_veins" || !strings.Contains(string(input.Tools[0].Function.Parameters), "itemId") {
				t.Errorf("错误的采集角色工具目录：%+v", input.Tools)
			}
			makeCall("query-1", "query_game_mining_veins", `{"itemId":1001}`)
		case text == "预演矿机":
			makeCall("specialist-preview", specialistToolName, `{"role":"gathering","brief":"核查矿机选址","capabilities":["game.mining.place"]}`)
		case text == "核查矿机选址":
			if len(input.Tools) != 1 || input.Tools[0].Function.Name != "preview_game_mining_place" {
				t.Errorf("错误的预演能力：%+v", input.Tools)
			}
			makeCall("preview-1", "preview_game_mining_place", `{"siteId":9}`)
		case last.Role == "tool" && last.ToolCallID == "query-1":
			if !strings.Contains(last.Content, "oreAmount") || !strings.Contains(last.Content, "save-1") {
				t.Errorf("缺少实际矿脉查询证据：%s", last.Content)
			}
			reply.Content = "已核查铁矿数据"
		case last.Role == "tool" && last.ToolCallID == "preview-1":
			if !strings.Contains(last.Content, `"phase":"preview"`) {
				t.Errorf("缺少预演证据：%s", last.Content)
			}
			reply.Content = "矿机选址预演完成"
		case last.Role == "tool" && last.ToolCallID == "specialist-query":
			if !strings.Contains(last.Content, "已核查铁矿数据") {
				t.Errorf("主模型未收到专业角色结果：%s", last.Content)
			}
			reply.Content = "矿脉核查完成"
		case last.Role == "tool" && last.ToolCallID == "specialist-preview":
			if !strings.Contains(last.Content, "矿机选址预演完成") {
				t.Errorf("预演未回传：%s", last.Content)
			}
			reply.Content = "仅完成预演，尚未施工"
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
	if err := game.RefreshWorld(); err != nil {
		t.Fatal(err)
	}
	available, _, err := game.currentSpecialistScope("gathering")
	if err != nil || len(available.capabilities) != 1 || available.capabilities[0].Name != "game.mining.veins" {
		t.Fatalf("未绑定时代码开放了跨角色或预演能力：%+v %v", available, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serveSpecialistPlugin(ctx, root, caps, 3101, "query") }()
	if err := game.SendMessage("查询铁矿"); err != nil {
		t.Fatal(err)
	}
	waitForAssistant(t, func() bool { return !game.GetSnapshot().Running })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	snapshot := game.GetSnapshot()
	if len(snapshot.Messages) != 3 || snapshot.Messages[1].ToolName != "采集与采矿" || snapshot.Messages[1].Status != "done" || snapshot.Messages[2].Content != "矿脉核查完成" {
		t.Fatalf("专业角色查询回传失败：%+v", snapshot)
	}
	if err := game.RefreshWorld(); err != nil {
		t.Fatal(err)
	}
	if err := game.BindCurrentWorld(); err != nil {
		t.Fatal(err)
	}
	bad := llm.ToolCall{Function: llm.ToolCallFunction{Name: specialistToolName, Arguments: `{"role":"construction","brief":"错误能力","capabilities":["game.mining.veins"]}`}}
	if _, err := game.executeSpecialist(ctx, "local", snapshot.ID, "wrong", bad); err == nil {
		t.Fatal("跨角色能力被接受")
	}
	done = make(chan error, 1)
	go func() { done <- serveSpecialistPlugin(ctx, root, caps, 3102, "preview") }()
	if err := game.SendMessage("预演矿机"); err != nil {
		t.Fatal(err)
	}
	waitForAssistant(t, func() bool { return !game.GetSnapshot().Running })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	snapshot = game.GetSnapshot()
	if len(snapshot.Messages) != 6 || snapshot.Messages[4].Status != "done" || snapshot.Messages[5].Content != "仅完成预演，尚未施工" {
		t.Fatalf("专业角色预演回传失败：%+v", snapshot)
	}
	if len(tool.ListSessions()) != 0 {
		t.Fatal("专业任务污染工具助手聊天")
	}
	if len(snapshot.Control.Actions) != 1 || snapshot.Control.Actions[0].Status != "proposed" || snapshot.Control.Actions[0].CanApprove {
		t.Fatalf("预演未形成待审批动作或绕过默认关闭的写入权限：%+v", snapshot.Control.Actions)
	}
	game.observeWorld = func(context.Context) (gamebridge.WorldObservation, error) {
		return gamebridge.WorldObservation{SessionID: "save-2", Phase: "running", Mode: "single", Tick: "100", ObservedAt: time.Now().UnixMilli(), Capabilities: caps}, nil
	}
	if err := game.RefreshWorld(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := game.currentSpecialistScope("gathering"); err == nil {
		t.Fatal("目标绑定的进档已变化仍开放角色")
	}
}

// serveSpecialistPlugin 职责：模拟一轮真实桥接协议及当前进档的动态能力；使用：角色 MCP 集成测试；边界：只接受绑定的 query 或 preview，不支持 execute。
func serveSpecialistPlugin(ctx context.Context, root string, caps []gamebridge.Capability, expectedOpcode int, phase string) error {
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
	state := map[string]any{"sessionId": "save-1", "phase": "running", "mode": "single", "tick": "100", "planetId": 101, "saveRef": nil}
	for index, opcode := range []int{2, 3, expectedOpcode, 3} {
		var req struct {
			Opcode, Seq int
			Data        map[string]any
		}
		if err := conn.ReadJSON(&req); err != nil {
			return err
		}
		if req.Opcode != opcode {
			return fmt.Errorf("expected opcode %d, got %d", opcode, req.Opcode)
		}
		var data any = state
		if index == 0 {
			services := []map[string]any{}
			for i, cap := range caps {
				services = append(services, map[string]any{"name": cap.Name, "kind": cap.Kind, "opcode": 3101 + i, "inputSchema": cap.InputSchema, "outputSchema": map[string]any{}})
			}
			data = map[string]any{"revision": 1, "services": services, "nextCursor": nil}
		}
		if index == 2 {
			if req.Data["sessionId"] != "save-1" {
				return fmt.Errorf("未绑定进档：%v", req.Data)
			}
			if phase == "preview" {
				if req.Data["phase"] != "preview" {
					return fmt.Errorf("非预演动作：%v", req.Data)
				}
				data = map[string]any{"executable": true, "reason": "OK", "message": "可放置", "facts": map[string]any{}}
			} else {
				if req.Data["phase"] != nil {
					return fmt.Errorf("查询意外携带动作：%v", req.Data)
				}
				data = map[string]any{"oreAmount": 1000, "tick": "100"}
			}
		}
		if err := conn.WriteJSON(map[string]any{"msgType": "ack", "opcode": opcode, "ack": req.Seq, "code": 0, "data": data}); err != nil {
			return err
		}
	}
	return nil
}
