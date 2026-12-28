package agent

// 文件职责：按会话历史筛选模型可见的可执行工具，处理会话内的分组加载与未加载/受限/隐藏工具调用分流。
// 使用：每轮从 currentToolDefs 构造；边界：不修改共享 Host 或持久化业务参数定义；隐藏工具不进入目录，受限工具不作为可执行定义发送。
import (
	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/toolkit"
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
)

// toolCatalog 职责：保存本轮可执行工具定义；使用：构造请求并限制调用；边界：仅当前轮有效。
type toolCatalog struct{ all []llm.ToolDef }

// groupSelection 职责：描述加载请求及确认结果；使用：恢复会话分组；边界：仅包含分组名。
type groupSelection struct {
	Groups []string `json:"groups"`
}

// visible 职责：恢复最近使用的两个业务组和当前任务涉及的全部组。
// 使用：逆序读取本地工具记录；边界：仅信任加载器的成功回执，百科常驻，可执行性以本轮快照为准。
func (c toolCatalog) visible(messages []ChatMessage, turn string, running ...string) []llm.ToolDef {
	byName := map[string]string{}
	available := map[string]bool{}
	for _, t := range c.all {
		byName[t.Name] = t.Group
		if t.Group != "" && t.Group != "encyclopedia" {
			available[t.Group] = true
		}
	}
	active := map[string]bool{}
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role != "tool" || m.IsError {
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
			if available[g] && (len(active) < 2 || (turn != "" && m.GroupID == turn)) {
				active[g] = true
			}
		}
	}
	for _, g := range running {
		if available[g] {
			active[g] = true
		}
	}
	loaded := []string{"encyclopedia"}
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
	if len(names) > 0 {
		tools = append(tools, llm.ToolDef{Name: "load_tools", Description: "加载一个或多个业务组，下一轮生效。仅限当前权限。已加载：" + strings.Join(loaded, ","), Parameters: toolkit.Schema(map[string]any{"groups": map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": names}}}, "groups")})
	}
	for _, t := range c.all {
		if t.Group == "encyclopedia" || active[t.Group] {
			tools = append(tools, t)
		}
	}
	return tools
}

// call 职责：校验本轮工具名并处理加载请求；使用：模型调用循环；边界：业务操作仍通过 MCP 与统一权限网关执行。
func (c toolCatalog) call(ctx context.Context, s *AgentService, visible []llm.ToolDef, name string, args json.RawMessage) (string, bool, error) {
	visibleContains := slices.ContainsFunc(visible, func(t llm.ToolDef) bool { return t.Name == name })
	if name == "load_tools" {
		if !visibleContains {
			return `{"error":"工具未加载或不可用，请检查本轮工具目录"}`, true, nil
		}
		var selection groupSelection
		if !json.Valid(args) || toolkit.Decode(args, &selection) != nil || len(selection.Groups) == 0 {
			return `{"error":"请提供非空的 groups 分组数组"}`, true, nil
		}
		seen := map[string]bool{}
		for _, g := range selection.Groups {
			if g == "" || g == "encyclopedia" || seen[g] || !slices.ContainsFunc(c.all, func(t llm.ToolDef) bool { return t.Group == g }) {
				return `{"error":"分组重复或不可用，请按本轮目录选择"}`, true, nil
			}
			seen[g] = true
		}
		result, _ := json.Marshal(selection)
		return string(result), false, nil
	}
	if visibleContains {
		return s.callMCPTool(ctx, name, args)
	}
	// 未出现在可执行目录中的调用按存在性、隐藏与权限分类返回，保证受限工具可感知但不可执行、隐藏工具不泄露。
	spec, exists := s.findToolSpec(name)
	if !exists {
		return toolUnavailableJSON(), true, nil
	}
	snapshot, err := s.loadVisibilitySnapshot()
	if err != nil {
		decision := s.authorizeToolCall(ctx, name, args)
		if !decision.Allowed {
			return decision.Content, true, nil
		}
		return permissionDeniedJSON(spec), true, nil
	}
	if snapshot.isHidden(spec) {
		return toolUnavailableJSON(), true, nil
	}
	if !s.isToolExecutable(spec) {
		decision := s.authorizeToolCall(ctx, name, args)
		if !decision.Allowed {
			return decision.Content, true, nil
		}
	}
	if slices.ContainsFunc(c.all, func(t llm.ToolDef) bool { return t.Name == name }) {
		return `{"error":"工具未加载或不可用，请检查本轮工具目录"}`, true, nil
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
