package agent

// 文件职责：按会话历史筛选模型可见的可执行工具，处理会话内的分组加载与未加载/受限/隐藏工具调用分流。
// 使用：每轮从 currentToolDefs 构造；边界：不修改共享注册表 或持久化业务参数定义；隐藏工具不进入目录，受限工具不作为可执行定义发送。
import (
	"DysonSphereBox/agent/llm"
	"DysonSphereBox/agent/toolkit"
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
)

// toolCatalog 职责：保存本轮可执行工具定义；使用：构造请求并限制调用；边界：仅当前轮有效。
type toolCatalog struct {
	enhanced bool // 单项投影允许按需显式加载百科。
	all      []llm.ToolDef
	selected []string
	singles  []string // 动态单项仅归属当前用户请求组。
}

// groupSelection 职责：描述加载请求及确认结果；使用：恢复会话分组；边界：仅包含分组名。
type groupSelection struct {
	Groups []string `json:"groups,omitempty"`
	Tools  []string `json:"tools,omitempty"` // 仅增强入口按本轮别名授权。
}

// visible 职责：恢复最近使用的两个业务组和当前任务涉及的全部组。
// 使用：逆序读取本地工具记录；边界：仅信任加载器的成功回执，百科常驻，可执行性以本轮快照为准。
func (c toolCatalog) visible(messages []ChatMessage, turn string, running ...string) []llm.ToolDef {
	byName := map[string]string{}
	available := map[string]bool{}
	for _, t := range c.all {
		byName[t.Name] = t.Group
		if t.Name != "read_game_skill" && t.Group != "" && (c.enhanced || t.Group != "encyclopedia") {
			available[t.Group] = true
		}
	}
	active := map[string]bool{}
	// 显式选择从下批起替换本次请求的完整工作集，不受普通工具调用顺序影响。
	selected := c.selectedGroups(messages, turn)
	if c.enhanced && len(c.singles) > 0 {
		selected = []string{}
	}
	for _, g := range selected {
		if available[g] {
			active[g] = true
		}
	}
	// 新请求只恢复最近两组，永远从当前可执行目录取定义。
	for i := len(messages) - 1; selected == nil && i >= 0 && len(active) < 2; i-- {
		m := messages[i]
		if m.Role != "tool" || m.IsError {
			continue
		}
		if m.ToolName == "read_game_skill" || m.ToolName == resultReader {
			continue
		}
		groups := []string{byName[m.ToolName]}
		if m.ToolName == "load_tools" {
			var result groupSelection
			if json.Unmarshal([]byte(m.Content), &result) != nil {
				continue
			}
			groups = result.Groups
		}
		for _, g := range groups {
			if available[g] && len(active) < 2 {
				active[g] = true
			}
		}
	}
	for _, g := range running {
		if available[g] {
			active[g] = true
		}
	}
	var loaded []string
	if !c.enhanced && slices.ContainsFunc(c.all, func(d llm.ToolDef) bool { return d.Group == "encyclopedia" }) {
		loaded = append(loaded, "encyclopedia")
	}
	for g := range active {
		loaded = append(loaded, g)
	}
	sort.Strings(loaded)
	names := make([]string, 0, len(available))
	for g := range available {
		names = append(names, g)
	}
	sort.Strings(names)
	tools := make([]llm.ToolDef, 0, len(c.all)+1)
	if c.enhanced && len(c.all) > 0 {
		tools = append(tools, dynamicLoader(names))
	} else if len(names) > 0 {
		tools = append(tools, llm.ToolDef{Name: "load_tools", Description: "选最小组集，下一批起替换并保持到换组，需保留的组一并列出，运行中任务组常驻。已加载：" + strings.Join(loaded, ","), Parameters: toolkit.Schema(map[string]any{"groups": map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": names}}}, "groups")})
	}
	for _, t := range c.all {
		if t.Name == "read_game_skill" || !c.enhanced && t.Group == "encyclopedia" || active[t.Group] || c.enhanced && slices.Contains(c.singles, t.Name) {
			tools = append(tools, t)
		}
	}
	return tools
}

// call 职责：校验本轮工具名并处理加载请求；使用：模型调用循环；边界：业务操作仍通过内核统一鉴权。
func (c toolCatalog) call(ctx context.Context, s *AgentService, visible []llm.ToolDef, name string, args json.RawMessage) (string, bool, error) {
	visibleContains := slices.ContainsFunc(visible, func(t llm.ToolDef) bool { return t.Name == name })
	if name == "load_tools" {
		if !visibleContains {
			return `{"error":"工具未加载或不可用，请检查本轮工具目录"}`, true, nil
		}
		if host := s.kernel.Load(); host != nil {
			q := s.invocation(ctx, name, args)
			if !c.enhanced {
				c.all = s.currentToolDefs(q.SessionID)
			} else if q.RegistryVersion == 0 || host.rt.Version() != q.RegistryVersion || !s.gatewaySessionValid(q.SessionID) {
				return s.unavailableJSON(), true, nil
			}
		}
		selection, ok := parseToolSelection(args, c.enhanced)
		if !ok || !c.permitted(selection) {
			return `{"error":"目录项无效、重复或不可用，请按本轮加载协议选择"}`, true, nil
		}
		result, _ := json.Marshal(loadReceipt{groupSelection: selection, Loaded: true, Next: "查看当前工具列表继续，回执不含定义。"})
		return string(result), false, nil
	}
	if visibleContains {
		return s.invokeTool(ctx, name, args)
	}
	if failure := s.checkUnloadedTool(ctx, name, args); failure != nil {
		raw, err := json.Marshal(failure)
		return string(raw), true, err
	}
	return `{"error":"工具未加载或不可用，请检查本轮工具目录"}`, true, nil
}

// runningGroups 职责：保留本会话未结束的异步任务所需分组。
// 使用：每轮构造目录前读取任务快照；边界：结束后按普通历史淘汰。
func (s *AgentService) runningGroups(sessionID string) []string {
	var groups []string
	for _, task := range s.tasks.list() {
		if task.OwnerSessionID == sessionID && !task.terminal() {
			groups = append(groups, "blueprint")
			break
		}
	}
	for _, task := range s.seedTasks.list() {
		if task.OwnerSessionID == sessionID && !task.terminal() {
			groups = append(groups, "seed")
			break
		}
	}
	return groups
}
