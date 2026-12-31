package agent

// 文件职责：从既有授权和预算结果提取候选。使用：前台增强投影。
// 边界：纯值、独立切片，无会话锁和额外模型请求。

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	"sort"
	"strings"
)

// turnProjection 职责：保管受信映射；使用：输入与复核；边界：不向插件共享索引。
type turnProjection struct {
	adaptive  bool // 动态预算生效时处理可选附加数据。
	softBytes int  // 仅字节估算，绝不代替供应商 Token。

	evidenceIndex int                           // 补充材料位置，供实测统计。
	allowSingle   bool                          // 仅动态模式读取单项加载回执。
	byAlias       map[string]harness.Capability // 目录已核权的唯一模型别名。
	proofs        map[string]queryProof         // 只读批次原始凭证。
	input         harness.ContextInput
	offset        int
	original      []llm.ToolDef // 动态选择关闭时继续使用原组。
	dynamic       bool          // 仅当建议包含真实选集时改变加载器。
	lastGoal      string
	replay        map[string]bool
	overflow      bool
	ranges        map[string][2]int
	protected     map[string]bool
	candidates    map[string]harness.Capability
}

// addBlock 职责：绑定会话消息和受权内容版本；使用：整块裁剪后；边界：窗口滑动不复用旧引用。
func (p *turnProjection) addBlock(b historyBlock, start int) {
	raw, _ := json.Marshal(b.messages)
	id := fmt.Sprintf("block:%x", sha256.Sum256(append([]byte(b.source+"\x00"), raw...)))
	if _, duplicate := p.ranges[id]; duplicate {
		id = fmt.Sprintf("%s:%d", id, len(p.input.Blocks))
	}
	m := b.messages[0]
	x := harness.ContextBlock{GroupID: b.group, ID: id, Source: id, Kind: m.Role, Text: m.Content, Bytes: len(raw)}
	if b.goal {
		p.input.Objective = m.Content
		p.lastGoal = id
	}
	if b.notice {
		x.Kind = "notification"
	}
	if len(m.ToolCalls) > 0 {
		x.Kind = "exchange"
		x.Proof = p.readProof(b)
		x.Removable = b.removable && !b.pending && !b.linked && b.group != "" && b.group != p.input.Scope.GroupID
		x.Text = string(raw)
		for _, call := range m.ToolCalls {
			x.Dependencies = append(x.Dependencies, call.Function.Name)
		}
	}
	if b.goal || b.pending || b.linked || len(m.ToolCalls) > 0 && !b.removable {
		p.input.Protected = append(p.input.Protected, id)
		p.protected[id] = true
	}
	p.input.Blocks = append(p.input.Blocks, x)
	p.ranges[id] = [2]int{start, start + len(b.messages)}
	p.input.Allowance.Bytes += len(raw)
}

// projectCatalog 职责：拆出受权契约与文档；使用：前台检索；边界：不返回可变注册项。
func (p *turnProjection) projectCatalog(v harness.View) {
	p.candidates = map[string]harness.Capability{}
	p.byAlias = map[string]harness.Capability{}
	for _, c := range v.Capabilities {
		if !v.Enabled[c.Name] || !v.Exposed(c) || c.Hidden {
			continue
		}
		p.candidates[c.Name] = c
		p.byAlias[c.ToolName] = c
		d := harness.ContextCandidate{ID: c.Name, ToolName: c.ToolName, Group: c.Group, Provider: c.Provider, DisplayName: c.DisplayName, Description: c.Description, Schema: string(c.InputSchema), Tags: slices.Clone(c.Tags), Dependencies: slices.Clone(c.Dependencies), Kind: c.Kind, Major: c.Major}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if json.Unmarshal(c.InputSchema, &schema) == nil {
			for field := range schema.Properties {
				d.Fields = append(d.Fields, field)
			}
			sort.Strings(d.Fields)
		}
		if c.Skill != nil {
			var buf strings.Builder
			buf.WriteString(c.Skill.Guide)
			for _, ref := range c.Skill.References {
				buf.WriteString("\n" + ref.ID + " " + ref.Text)
			}
			d.Markdown = buf.String()
		}
		raw, _ := json.Marshal(d)
		d.Fingerprint = fmt.Sprintf("%x", sha256.Sum256(raw))
		d.Bytes = len(c.InputSchema) + len(c.Description)
		p.input.Candidates = append(p.input.Candidates, d)
	}
}

// selectedGroups 职责：恢复已确认分组；使用：基本与增强路径共用；边界：仅采纳本请求组的成功回执。
func (c toolCatalog) selectedGroups(messages []ChatMessage, turn string) []string {
	selected := c.selected
	if len(c.singles) > 0 {
		return nil
	}
	for i := len(messages) - 1; selected == nil && turn != "" && i >= 0; i-- {
		m := messages[i]
		if m.GroupID != turn || m.Role != "tool" || m.IsError || m.ToolName != "load_tools" {
			continue
		}
		var result groupSelection
		if json.Unmarshal([]byte(m.Content), &result) == nil && len(result.Groups) > 0 {
			selected = result.Groups
		}
	}
	return slices.Clone(selected)
}

// baselineView 职责：撤销增强工具；使用：故障或关闭；边界：不改原始目录。
func baselineView(v harness.View) harness.View {
	if !slices.ContainsFunc(v.Capabilities, func(c harness.Capability) bool { return c.Kind == harness.ContextMemory }) {
		return v
	}
	v.Capabilities = slices.DeleteFunc(slices.Clone(v.Capabilities), func(c harness.Capability) bool { return c.Kind == harness.ContextMemory })
	return v
}
