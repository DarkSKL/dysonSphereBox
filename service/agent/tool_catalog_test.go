package agent

// 文件职责：验证分组发现与会话复用；使用：本地生成契约和 MCP Host；边界：不连接模型或执行写操作。
import (
	"DysonSphereBox/helper/agent/llm"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// TestToolCatalog 验证首轮剪枝、跨轮恢复、多组加载、淘汰及越组拒绝。
func TestToolCatalog(t *testing.T) {
	s := &AgentService{}
	c := toolCatalog{}
	for _, spec := range s.allToolSpecs() {
		c.all = append(c.all, llm.ToolDef{Name: spec.Name, Group: spec.Group, Parameters: spec.InputSchema, Description: spec.Description})
	}
	has := func(tools []llm.ToolDef, name string) bool {
		return slices.ContainsFunc(tools, func(d llm.ToolDef) bool { return d.Name == name })
	}
	first := c.visible(nil, "one")
	for _, name := range []string{"load_tools", "list_datasets", "describe_dataset", "search_encyclopedia", "get_encyclopedia_entry", "search_encyclopedia_achievements"} {
		if !has(first, name) || len(first) != 6 {
			t.Fatalf("unexpected initial tools: %v", first)
		}
	}
	raw, _ := json.Marshal(first)
	all, _ := json.Marshal(c.all)
	t.Logf("tool definitions: %d -> %d bytes", len(all), len(raw))
	for _, args := range []string{`{}`, `{"groups":[]}`, `{"groups":["seed","bad"]}`, `{"groups":["mod","mod"]}`} {
		if _, failed, _ := c.call(t.Context(), s, first, "load_tools", []byte(args)); !failed {
			t.Fatal(args)
		}
	}
	if _, failed, err := c.call(t.Context(), s, first, "install_mod", nil); !failed || err != nil {
		t.Fatal("unloaded call reached host")
	}
	result, failed, err := c.call(t.Context(), s, first, "load_tools", []byte(`{"groups":["mod","blueprint","seed"]}`))
	if failed || err != nil || strings.Contains(result, "properties") {
		t.Fatal(result, err)
	}
	history := []ChatMessage{{Role: "tool", ToolName: "load_tools", Content: result, GroupID: "one"}}
	current := c.visible(history, "one")
	if !has(current, "install_mod") || !has(current, "solve_production") || !has(current, "get_seed_task") {
		t.Fatal("missing active group")
	}
	history = append(history, ChatMessage{Role: "tool", ToolName: "get_seed_task", GroupID: "one"}, ChatMessage{Role: "tool", ToolName: "search_mods", GroupID: "one"})
	next := c.visible(history, "two")
	if !has(next, "get_seed_task") || !has(next, "search_mods") || has(next, "solve_production") || !has(next, "list_datasets") {
		t.Fatal("unexpected reuse")
	}
	if !has(c.visible(history, "two", "blueprint"), "solve_production") {
		t.Fatal("lost running group")
	}
	if has(c.visible(nil, "other"), "search_mods") {
		t.Fatal("session leak")
	}
}

// TestToolCatalogPermissions 验证真实 Host 过滤后的分组和权限不会因加载而扩大。
func TestToolCatalogPermissions(t *testing.T) {
	setupAgentSessionDB(t)
	s := &AgentService{}
	if err := s.ensureHost(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer s.host.Close()
	c := toolCatalog{all: s.currentToolDefs()}
	first := c.visible(nil, "one")
	if len(first) != 6 {
		t.Fatalf("initial tools: %d", len(first))
	}
	if _, failed, _ := c.call(t.Context(), s, first, "load_tools", []byte(`{"groups":["community"]}`)); !failed {
		t.Fatal("community permission bypass")
	}
	for _, d := range c.visible(nil, "one", "mod") {
		if d.Name == "install_mod" {
			t.Fatal("mod write permission bypass")
		}
	}
}
