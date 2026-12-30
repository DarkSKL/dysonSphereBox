package agent

// 文件职责：处理游戏主智能体的内部工具委派请求，并向所属规划会话发布任务状态。
// 使用：游戏模型返回 delegate_tool_assistant 调用时；边界：只按当前玩家权限委派白名单只读工具，不开放写入或游戏控制。

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/registry"
	"DysonSphereBox/helper/agent/skill"
	"DysonSphereBox/helper/agent/toolkit"
)

// delegateToolName 职责：标识主 Agent 内部委派能力；使用：模型目录与分发；边界：不注册为普通 MCP 工具。
const delegateToolName = "delegate_tool_assistant"

// delegationArgs 职责：声明有限工具委派请求；使用：校验主模型工具参数；边界：不接受模型提供的身份、权限、任务 ID 或世界 ID。
type delegationArgs struct {
	Brief string   `json:"brief"`
	Tools []string `json:"tools"`
}

// delegationTools 职责：构造主模型本轮可发现的只读委派范围；使用：每轮请求及实际委派前重新读取；边界：动态过滤不可执行或非白名单工具。
func (g *GameAssistantService) delegationTools() []string {
	names := make([]string, 0, len(delegatedReadTools))
	for _, spec := range g.shared.enabledToolSpecs() {
		if spec.ReadOnly && spec.Group != "game" && slices.Contains(delegatedReadTools, spec.Name) {
			// 种子工具需要应用前端 Worker 桥接服务；未注入时不向模型承诺可用。
			if (spec.Name == "start_seed_galaxy_query_task" || spec.Name == "start_seed_search_task") && g.shared.Deps.Seed == nil {
				continue
			}
			names = append(names, spec.Name)
		}
	}
	slices.Sort(names)
	return names
}

// delegationDefinition 职责：向主模型提供一个受限内部工具；使用：运行器构造请求；边界：只暴露白名单名称，子智能体内部再获取真实 MCP Schema。
func (g *GameAssistantService) delegationDefinition() []llm.ToolDef {
	names := g.delegationTools()
	if len(names) == 0 {
		return nil
	}
	return []llm.ToolDef{{Name: delegateToolName, Description: "委派工具助手完成独立的只读盒子查询。等待真实结果后返回。图鉴查询可用 search_encyclopedia 等；种子查询与搜索需要选择相应 start_seed 工具。请在 brief 中包含玩家实际需求和约束。", Parameters: toolkit.Schema(map[string]any{
		"brief": map[string]any{"type": "string", "minLength": 1, "maxLength": 4000},
		"tools": map[string]any{"type": "array", "minItems": 1, "maxItems": len(names), "uniqueItems": true, "items": map[string]any{"type": "string", "enum": names}},
	}, "brief", "tools")}}
}

// executeDelegation 职责：验证主模型提出的委派并回传结构化终态；使用：主 Agent 工具调用循环；边界：授权只来自当前会话身份及动态允许范围，独立查询从新任务链开始。
func (g *GameAssistantService) executeDelegation(ctx context.Context, owner, goalID, groupID string, call llm.ToolCall) (string, error) {
	if call.Function.Name != delegateToolName {
		return "", errors.New("当前规划不支持该工具")
	}
	var args delegationArgs
	if err := toolkit.Decode(json.RawMessage(call.Function.Arguments), &args); err != nil {
		return "", err
	}
	args.Brief = strings.TrimSpace(args.Brief)
	if args.Brief == "" || len([]rune(args.Brief)) > 4000 || len(args.Tools) == 0 {
		return "", errors.New("委派任务内容或工具范围无效")
	}
	current, valid := gameOwnerIdentity()
	if !valid || current != owner {
		return "", errors.New("游戏助手身份已变化")
	}
	available := g.delegationTools()
	seen := make(map[string]bool, len(args.Tools))
	for _, name := range args.Tools {
		if seen[name] || !slices.Contains(available, name) {
			return "", errors.New("委派请求包含重复或未授权工具")
		}
		seen[name] = true
	}
	taskID := g.shared.nextID("game_delegate")
	g.publishDelegation(goalID, groupID, taskID, "running", "正在查询："+args.Brief)
	// 独立工具请求各自持有任务链，交付时释放已结算的会话；审计及回传结果仍关联原规划轮次。
	defer g.registry.ForgetChain(owner, taskID)
	result, err := g.executeToolAssistant(ctx, registry.Request{
		Owner: owner, World: "planning", Chain: taskID, TaskID: taskID, Brief: args.Brief,
		Signature: registry.Signature{Action: "tool_query", Parent: groupID}, Player: skill.Scope{BoxTools: available}, Requested: skill.Scope{BoxTools: args.Tools},
	})
	if err != nil {
		status := "error"
		if ctx.Err() != nil {
			status = "canceled"
		}
		g.publishDelegation(goalID, groupID, taskID, status, err.Error())
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		payload, _ := json.Marshal(map[string]any{"taskId": taskID, "status": status, "error": err.Error(), "evidence": delegationEvidenceSummary(result.Evidence)})
		return string(payload), nil
	}
	g.publishDelegation(goalID, groupID, taskID, "done", result.Output)
	output, _ := toolkit.TruncateBytes(result.Output, 8000, "\n[已截断，完整结果见工具助手消息]")
	payload, marshalErr := json.Marshal(map[string]any{"taskId": taskID, "status": result.Status, "output": output, "evidence": delegationEvidenceSummary(result.Evidence)})
	return string(payload), marshalErr
}

// publishDelegation 职责：在所属游戏规划对话中更新一个独立委派状态条目；使用：委派开始及终态；边界：重复终态不可覆盖，旧目标的消息不写入新目标。
func (g *GameAssistantService) publishDelegation(goalID, groupID, taskID, status, content string) {
	g.publishDelegationRole(goalID, groupID, taskID, "工具助手", status, content)
}

// publishDelegationRole 职责：标记发起会话中的角色任务进度；使用：专业及工具委派；边界：不修改其他任务消息。
func (g *GameAssistantService) publishDelegationRole(goalID, groupID, taskID, role, status, content string) {
	g.mu.Lock()
	if g.id != goalID || g.lastTask != groupID {
		g.mu.Unlock()
		return
	}
	found := false
	for i := range g.messages {
		item := &g.messages[i]
		if item.Kind == "delegation" && item.TaskID == taskID && item.GroupID == groupID {
			if item.Status != "running" {
				g.mu.Unlock()
				return
			}
			item.Status, item.Content, item.IsError = status, content, status == "error"
			found = true
			break
		}
	}
	if !found {
		g.appendLocked(ChatMessage{ID: g.shared.nextID("game_delegate_message"), Role: "notification", Kind: "delegation", ToolName: role, GroupID: groupID, TaskID: taskID, Status: status, Content: content, IsError: status == "error", CreatedAt: time.Now().UnixMilli()})
	}
	if status == "running" {
		g.status = agentConstant.StatusCallingTool
	} else {
		g.status = agentConstant.StatusThinking
	}
	_ = g.persistGoalLocked()
	g.mu.Unlock()
	g.emitUpdated()
}

// delegationEvidenceSummary 职责：限制交接给主模型的证据体积；使用：委派终态响应；边界：裁剪内容并保留原始工具标识及错误状态，完整证据由工具助手审计保存。
func delegationEvidenceSummary(evidence []delegatedEvidence) []delegatedEvidence {
	if len(evidence) > 6 {
		evidence = evidence[len(evidence)-6:]
	}
	result := slices.Clone(evidence)
	for i := range result {
		result[i].Content, _ = toolkit.TruncateBytes(result[i].Content, 1200, "\n[已截断]")
	}
	return result
}
