package agent

// 文件职责：将会话副本转换为模型历史。使用：每轮按最新权限重建。边界：不回放孤立回执或失权数据，仅账号通道回放思考块。

import (
	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	game "DysonSphereBox/agent/plugins/gamebridge"
	agentStore "DysonSphereBox/agent/store"
	"encoding/json"
	"fmt"
	"strings"
)

// historySnapshotLocked 职责：固定模型历史并更新兼容标记；使用：组装请求前；边界：工具过滤和大文本裁剪在锁外进行。
func (st *sessionState) historySnapshotLocked() []ChatMessage {
	st.systemPromptSent = true
	return append([]ChatMessage(nil), st.messages...)
}

// historyAccess 职责：跟踪当前可见工具和已核验来源；使用：正序转换单次请求；边界：不跨请求缓存权限。
type historyAccess struct {
	dynamic       bool            // 启用显式单项加载时才回放该回执。
	memory        map[string]bool // 会话内前台专用工具。
	tools, groups map[string]bool
	sources       map[historySource]string
	skills        game.Knowledge
	tasks         map[string]bool
}

// historyFor 职责：按当前权限还原完整对话；使用：模型准备阶段；边界：系统提示独立于历史预算，运行器按调用标识补回同轮推理。
// 逻辑流：统计重复标识 => 核验连续回执与权限 => 压缩可见结果 => 按整组预算回放。
func (s *AgentService) historyFor(messages []ChatMessage, systemPrompt string, view harness.View, provider string) []llm.Message {
	return s.projectedHistory(messages, systemPrompt, view, provider, nil)
}

// projectedHistory 职责：共享原权限过滤；使用：前台单轮；边界：已失效记忆整组不重播。
func (s *AgentService) projectedHistory(messages []ChatMessage, systemPrompt string, view harness.View, provider string, p *turnProjection) []llm.Message {
	history := make([]llm.Message, 0, len(messages)+1)
	if strings.TrimSpace(systemPrompt) != "" {
		history = append(history, llm.Message{Role: "system", Content: systemPrompt})
	}
	access := historyAccess{tools: map[string]bool{}, groups: map[string]bool{}, sources: map[historySource]string{}, tasks: map[string]bool{}}
	visible := view
	visible.Capabilities = nil
	seenQuery := make(map[string]bool)
	memory := map[string]bool{}
	access.memory = memory
	access.dynamic = p != nil && p.allowSingle
	for _, c := range view.Capabilities {
		if c.Kind == harness.ContextMemory {
			memory[c.ToolName] = true
		}
		if c.Kind != harness.ContextMemory && view.Exposed(c) && view.Enabled[c.Name] && !c.Hidden {
			visible.Capabilities = append(visible.Capabilities, c)
			access.tools[c.ToolName] = true
			if (c.Kind == harness.GameQuery || c.Kind == harness.BoxRead) && c.ToolName != game.SkillTool {
				seenQuery[c.ToolName] = false
			}
			if c.Group != "" && c.ToolName != "read_game_skill" {
				access.groups[c.Group] = true
			}
		}
	}
	access.skills = game.NewKnowledge(visible)
	var blocks historyBlocks
	// 依赖在预算裁剪之前按原始授权批次绑定，禁越权补查。
	sources := map[historySource]int{}
	blocked := false
	// 旧记录缺 ID 时仅生成当前快照内的内容序号，绝不跨窗口承认证据来源。
	occurrences := map[string]int{}
	for i := 0; i < len(messages); i++ {
		m := messages[i]
		start := len(blocks)
		switch m.Role {
		case "user":
			blocked = false
			blocks = append(blocks, historyBlock{messages: []llm.Message{{Role: "user", Content: m.Content}}, goal: true, group: m.GroupID})
		case "notification":
			if m.TaskID != "" && !access.tasks[m.TaskID] {
				blocked = true
				continue
			}
			blocks = append(blocks, historyBlock{messages: []llm.Message{{Role: "user", Content: m.Content}}, notice: true, important: true})
		case "assistant":
			if len(m.ToolCalls) == 0 {
				if !blocked && strings.TrimSpace(m.Content) != "" {
					entry := llm.Message{Role: "assistant", Content: m.Content}
					replayReasoning(provider, m, &entry)
					blocks = append(blocks, historyBlock{messages: []llm.Message{entry}, important: true, group: m.GroupID})
				}
				break
			}
			startIndex := i
			end := i + 1
			for end < len(messages) && messages[end].Role == "tool" {
				end++
			}
			for _, item := range messages[i+1 : end] {
				if memory[item.ToolName] {
					access.tools[item.ToolName] = p != nil && p.replay[item.ID] && view.Enabled[item.ToolName] && item.GroupID == p.input.Scope.GroupID
				}
			}
			block, complete := access.exchange(m, messages[i+1:end])
			if len(block.messages) > 0 {
				replayReasoning(provider, m, &block.messages[0])
			}
			if p != nil && complete && !blocked && end == i+2 && m.Content == "" && m.GroupID == p.input.Scope.GroupID {
				block.receipt = messages[i+1].ID
			}
			i = end - 1

			if !complete {
				blocked = true
			}
			if len(block.messages) == 0 {
				continue
			}
			if blocked {
				block.messages[0].Content = ""
			}
			for _, item := range messages[startIndex+1 : end] {
				switch item.Status {
				case "pending", "approval_required", "unknown", "partial", "running", "queued", "saving":
					block.pending = true
				}
			}
			if p != nil {
				block.removable = complete && !blocked && p.retirable(m, messages[startIndex+1:end])
				for _, call := range block.messages[0].ToolCalls {
					if call.Function.Name == resultReader {
						var link struct{ SourceCallID string }
						if json.Unmarshal([]byte(call.Function.Arguments), &link) == nil {
							if origin, ok := sources[historySource{m.GroupID, link.SourceCallID}]; ok {
								blocks[origin].linked = true
								blocks[origin].removable = false
								block.linked = true
							}
						}
					} else {
						sources[historySource{m.GroupID, call.ID}] = len(blocks)
					}
				}
			}
			blocks = append(blocks, block)
		case "tool":
			blocked = true
		}
		if p != nil && len(blocks) > start {
			blocks[start].source = m.ID
			if m.ID == "" {
				key := m.GroupID + "\x00" + m.Role + "\x00" + m.Content
				occurrences[key]++
				blocks[start].source = fmt.Sprintf("legacy:%s:%s:%d", m.GroupID, m.Role, occurrences[key])
			}
			blocks[start].group = m.GroupID
		}
	}
	if p != nil {
		p.offset = len(history)
	}
	return append(history, blocks.fitProjected(seenQuery, p)...)
}

// replayReasoning 职责：仅在账号通道回填思考块；使用：复用助手历史消息时；边界：其他协议不携带推理内容与签名。
func replayReasoning(provider string, source ChatMessage, entry *llm.Message) {
	if provider != agentConstant.DSHProvider {
		return
	}
	entry.ReasoningContent, entry.ReasoningSignature = source.ReasoningContent, source.ReasoningSignature
}

// historySource 职责：限定回看来源；使用：按用户组与调用编号联合定位；边界：不同轮用户请求允许重用相同编号。
type historySource struct{ group, id string }

// exchange 职责：核验紧邻的整批回执并按调用顺序重排；使用：仅回放独立完整配对；边界：批内重复编号一律隔离，混合授权时移除助手原文。
func (a historyAccess) exchange(m ChatMessage, results []ChatMessage) (historyBlock, bool) {
	counts := map[string]int{}
	for _, call := range m.ToolCalls {
		counts[call.ID]++
	}
	byID := make(map[string]ChatMessage, len(results))
	for _, result := range results {
		counts[result.ToolCallID]++
		byID[result.ToolCallID] = result
	}
	assistant := llm.Message{Role: "assistant", Content: m.Content}
	block := historyBlock{messages: make([]llm.Message, 1, len(results)+1), group: m.GroupID}
	for _, call := range m.ToolCalls {
		result, ok := byID[call.ID]
		if !ok || result.GroupID != m.GroupID || strings.TrimSpace(call.ID) == "" || counts[call.ID] != 2 || result.ToolName != call.Name || !a.allowed(call, result) {
			continue
		}
		args := call.Arguments
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		if !json.Valid([]byte(args)) {
			continue
		}
		assistant.ToolCalls = append(assistant.ToolCalls, llm.ToolCall{ID: call.ID, Type: "function", Function: llm.ToolCallFunction{Name: call.Name, Arguments: args}})
		block.messages = append(block.messages, llm.Message{Role: "tool", ToolCallID: call.ID, Name: call.Name, Content: modelHistoryResult(result)})
		block.pending = block.pending || a.memory[call.Name]
		block.important = block.important || agentStore.ImportantHistory(result.TaskID, result.Status, result.IsError)
	}
	if len(assistant.ToolCalls) == 0 {
		return historyBlock{}, false
	}
	block.messages[0] = assistant
	for _, entry := range block.messages[1:] {
		result := byID[entry.ToolCallID]
		if result.ToolName != "read_tool_result" {
			a.sources[historySource{m.GroupID, result.ToolCallID}] = result.ToolName
		}
		if result.TaskID != "" {
			a.tasks[result.TaskID] = true
		}
	}
	return block, len(assistant.ToolCalls) == len(m.ToolCalls) && len(results) == len(m.ToolCalls)
}

// allowed 职责：复核调用及间接读取的实际目标；使用：每组入选前；边界：本地读取器不可借历史别名越权，来源必须先通过完整组校验。
func (a historyAccess) allowed(call ToolCallInfo, result ChatMessage) bool {
	switch call.Name {
	case "load_tools":
		if valid, handled := a.validSingleLoad(call, result); handled {
			return valid
		}
		var selected groupSelection
		if json.Unmarshal([]byte(call.Arguments), &selected) != nil || len(selected.Groups) == 0 {
			return false
		}
		for _, g := range selected.Groups {
			if !a.groups[g] {
				return false
			}
		}
		if !result.IsError {
			var receipt groupSelection
			if json.Unmarshal([]byte(result.Content), &receipt) != nil {
				return false
			}
			for _, g := range receipt.Groups {
				if !a.groups[g] {
					return false
				}
			}
		}
		return true
	case "read_game_skill", "read_tool_result":
		var args struct{ Tool, SourceCallID string }
		if json.Unmarshal([]byte(call.Arguments), &args) != nil || args.Tool == "" {
			return false
		}
		if call.Name == "read_game_skill" {
			target, ok := a.skills.Resolve(args.Tool)
			return a.tools[call.Name] && ok && a.tools[target.ToolName]
		}
		return a.tools[args.Tool] && args.SourceCallID != "" && a.sources[historySource{result.GroupID, args.SourceCallID}] == args.Tool
	default:
		return a.tools[call.Name]
	}
}

// modelHistoryResult 只对模型副本应用旧版单次上限，前端和任务仍使用完整种子回执。
func modelHistoryResult(result ChatMessage) string {
	if result.ToolName == "get_seed_task" && len(result.Content) > 32<<10 {
		return historyPayload(result.Content).summary()
	}
	return result.Content
}
