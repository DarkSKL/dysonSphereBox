package registry

// 文件职责：验证注册器会话决策、并行隔离和授权交集。
// 使用：Go 回归测试；边界：使用内存注册表，不启动模型或游戏。

import (
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/skill"
)

// TestSessionDecisions 职责：覆盖六项会话判断；使用：按顺序改变任务条件；边界：不执行游戏动作，未决编号仅作为交接事实。
func TestSessionDecisions(t *testing.T) {
	cases := []struct {
		name, reason string
		modify       func(*Registry, *Request, *Result)
	}{
		{"reuse", "reuse", func(_ *Registry, _ *Request, _ *Result) {}},
		{"threshold_equal", "reuse", func(_ *Registry, n *Request, _ *Result) { n.Signature.Quantity = 200 }},
		{"context", "context_limit", func(r *Registry, _ *Request, _ *Result) { r.MaxReuseTokens = 1 }},
		{"unrelated", "not_incremental", func(_ *Registry, n *Request, _ *Result) { n.Incremental = false }},
		{"pending", "unverified", func(_ *Registry, _ *Request, result *Result) { result.Pending = []string{"op-1"} }},
		{"distance", "signature_distance", func(_ *Registry, n *Request, _ *Result) { n.Signature.Quantity = 300 }},
		{"hard_constraint", "signature_distance", func(_ *Registry, n *Request, _ *Result) { n.Signature.Region = "B" }},
		{"new_chain", "new_chain", func(_ *Registry, n *Request, _ *Result) { n.Chain = "other" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var r Registry
			first := Request{Owner: "local", World: "save", Role: "construction", Chain: "chain", TaskID: "A", Brief: "初始阶段", Signature: Signature{Action: "build", Region: "A", Quantity: 100}, ExpiresAt: time.Now().Add(time.Hour)}
			next := first
			next.TaskID = "B"
			next.PreviousTaskID = "A"
			next.Incremental = true
			next.Brief = "补齐设备"
			result := Result{Output: "规划结果", Status: "done"}
			tc.modify(&r, &next, &result)
			// 修改复用阈值只影响第二次登记。
			limit := r.MaxReuseTokens
			r.MaxReuseTokens = 0
			a, err := r.Register(first)
			if err != nil {
				t.Fatal(err)
			}
			if a.Reason != "new_chain" {
				t.Fatal(a.Reason)
			}
			if err := r.Complete(a, result); err != nil {
				t.Fatal(err)
			}
			r.MaxReuseTokens = limit
			b, err := r.Register(next)
			if err != nil {
				t.Fatal(err)
			}
			if b.Reason != tc.reason || (b.SessionID == a.SessionID) != (tc.reason == "reuse") || b.InstanceID != a.InstanceID {
				t.Fatalf("%+v", b)
			}
			if tc.name == "pending" && !strings.Contains(b.History[1].Content, "op-1") {
				t.Fatal("丢失未决操作")
			}
			if tc.name == "new_chain" && len(b.History) != 2 {
				t.Fatal("独立链泄露历史")
			}
			if err := r.Complete(a, result); err == nil {
				t.Fatal("任务重复结算")
			}
		})
	}
}

// TestIsolationAndAuthorization 职责：确认同链排斥、跨链独立及实时撤权；使用：验证外层与内层双重权限；边界：不调用实际工具。
func TestIsolationAndAuthorization(t *testing.T) {
	var r Registry
	scope := skill.Scope{BoxTools: []string{"query_game_tool", "delete_mod"}, GameCapabilities: []string{"game.mining.veins", "game.darkfog.status"}}
	req := Request{Owner: "player", World: "save", Role: "gathering", Chain: "chain", TaskID: "A", Brief: "采矿", Signature: Signature{Action: "mine", Region: "planet"}, Player: scope, Available: scope, Requested: scope, ToolDefinitions: []llm.ToolDef{{Name: "query_game_tool", Parameters: []byte(`{"type":"object"}`)}, {Name: "delete_mod", Parameters: []byte(`{"type":"object"}`)}}, ExpiresAt: time.Now().Add(time.Hour)}
	a, err := r.Register(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Tools) != 1 || a.Tools[0].Name != "query_game_tool" {
		t.Fatal("工具 Schema 过滤失败")
	}
	if !r.Allows(a, "player", "query_game_tool", "game.mining.veins", scope) || r.Allows(a, "player", "query_game_tool", "game.darkfog.status", scope) || r.Allows(a, "player", "delete_mod", "", scope) || r.Allows(a, "other", "query_game_tool", "game.mining.veins", scope) || r.Allows(a, "player", "query_game_tool", "game.mining.veins", skill.Scope{}) {
		t.Fatal("授权交集异常")
	}
	req.TaskID = "B"
	if _, err := r.Register(req); err == nil {
		t.Fatal("同链并发未阻止")
	}
	req.Chain = "other"
	b, err := r.Register(req)
	if err != nil || b.SessionID == a.SessionID || b.InstanceID != a.InstanceID {
		t.Fatalf("独立并行链失败 %v %+v", err, b)
	}
	req.TaskID = "C"
	req.Owner = "other"
	c, err := r.Register(req)
	if err != nil || c.InstanceID == a.InstanceID {
		t.Fatal("身份隔离失败")
	}
	a.Scope.GameCapabilities[0] = "game.darkfog.status"
	if r.Allows(a, "player", "query_game_tool", "game.darkfog.status", scope) {
		t.Fatal("客户端修改凭据成功")
	}
	if err := r.Complete(a, Result{Status: "done"}); err != nil {
		t.Fatal(err)
	}
	if r.Allows(a, "player", "query_game_tool", "game.mining.veins", scope) {
		t.Fatal("已完成任务仍有权限")
	}
}
