package agent

// 文件职责：维护专业角色委派的能力映射、动态参数 Schema 与进档约束。
// 使用：主 Agent 选择专业角色，注册后通过共享运行器和 MCP 网关查询或预演；边界：绝不授予游戏执行或额外派生权限。

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"DysonSphereBox/helper/agent/audit"
	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/registry"
	"DysonSphereBox/helper/agent/skill"
	"DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/helper/gamebridge"
)

// specialistToolName 职责：标识主 Agent 专业任务委派入口；使用：规划运行；边界：不向子 Agent 或普通 MCP 目录暴露。
const specialistToolName = "delegate_game_specialist"

// specialistRoles 职责：限定十类游戏专业角色；使用：后端角色校验；边界：工具助手和主规划角色使用独立入口。
var specialistRoles = []string{"gathering", "production", "construction", "storage_flow", "logistics", "research", "power", "navigation", "dyson", "defense"}

// specialistScope 职责：保存本轮可信进档及角色候选工具；使用：运行期映射与网关校验；边界：从当前观测复制，仅供查询或预演。
type specialistScope struct {
	sessionID    string
	capabilities []gamebridge.Capability
	observation  gamebridge.WorldObservation
	propose      func(context.Context, string, map[string]any, map[string]any) (string, error)
}

// specialistArgs 职责：主模型申请的专业角色、任务与能力范围；使用：内部委派入口；边界：身份、进档和任务编号由后端决定。
type specialistArgs struct {
	Role         string   `json:"role"`
	Brief        string   `json:"brief"`
	Capabilities []string `json:"capabilities"`
}

// wrapperForCapability 职责：将插件能力种类映射到已有 MCP 入口；使用：注册、模型工具调用及授权；边界：动作只允许 preview。
func wrapperForCapability(cap gamebridge.Capability) string {
	switch cap.Kind {
	case "query":
		return "query_game_tool"
	case "action":
		return "preview_game_action"
	}
	return ""
}

// capabilityFunctionName 职责：生成模型可调用的插件能力别名；使用：角色工具目录；边界：不改变插件真实名称和 Schema。
func capabilityFunctionName(cap gamebridge.Capability) string {
	prefix := "query_"
	if cap.Kind == "action" {
		prefix = "preview_"
	}
	return prefix + strings.NewReplacer(".", "_", "-", "_").Replace(cap.Name)
}

// specialistAvailability 职责：缓存当前观测、绑定及可执行 MCP 入口；使用：同一轮角色目录筛选；边界：每次委派重新获取。
type specialistAvailability struct {
	observation gamebridge.WorldObservation
	permitted   []string
	canPreview  bool
	defenseOnly bool
}

// specialistAvailability 职责：读取当前进档及外层权限；使用：角色目录及任务登记；边界：跨进档或过期观测拒绝。
func (g *GameAssistantService) specialistAvailability() (specialistAvailability, error) {
	g.mu.Lock()
	view := g.worldViewLocked()
	world := g.world
	bound := g.goal.BoundSessionID
	review := g.goal.NeedsReview
	defenseOnly := g.controlMode == "defense"
	g.mu.Unlock()
	if view.Status != "ready" || world.SessionID == "" || (bound != "" && bound != world.SessionID) {
		return specialistAvailability{}, errors.New("请先观测当前进档并核对目标绑定")
	}
	result := specialistAvailability{observation: world, canPreview: bound == world.SessionID && !review, defenseOnly: defenseOnly}
	for _, spec := range g.shared.enabledToolSpecs() {
		if spec.ReadOnly {
			result.permitted = append(result.permitted, spec.Name)
		}
	}
	return result, nil
}

// forRole 职责：从当前目录计算指定角色的实际领域范围；使用：发现和注册；边界：动态目录不扩大技能权限，预演需要绑定和复核。
func (a specialistAvailability) forRole(role string) (specialistScope, skill.Package, error) {
	if !slices.Contains(specialistRoles, role) {
		return specialistScope{}, skill.Package{}, errors.New("未知专业角色")
	}
	p, err := skill.Load(role)
	if err != nil {
		return specialistScope{}, p, err
	}
	scope := specialistScope{sessionID: a.observation.SessionID, observation: a.observation}
	for _, cap := range a.observation.Capabilities {
		wrapper := wrapperForCapability(cap)
		if wrapper == "" || !slices.Contains(a.permitted, wrapper) || !slices.Contains(p.BoxTools, wrapper) || !slices.Contains(p.GameCapabilities, cap.Name) {
			continue
		}
		if cap.Kind == "action" && (!a.canPreview || (a.defenseOnly && role != "defense")) {
			continue
		}
		if _, err := compileGatewaySchema(cap.InputSchema); err != nil {
			continue
		}
		scope.capabilities = append(scope.capabilities, cap)
	}
	return scope, p, nil
}

// currentSpecialistScope 职责：重新核对世界与角色权限；使用：单次委派前；边界：不沿用之前注册的权限快照。
func (g *GameAssistantService) currentSpecialistScope(role string) (specialistScope, skill.Package, error) {
	a, err := g.specialistAvailability()
	if err != nil {
		return specialistScope{}, skill.Package{}, err
	}
	return a.forRole(role)
}

// specialistDefinition 职责：提供主模型可委派角色与当前候选范围说明；使用：规划模型每轮工具目录；边界：目录为空时不提供特权入口。
func (g *GameAssistantService) specialistDefinition() []llm.ToolDef {
	available, err := g.specialistAvailability()
	if err != nil {
		return nil
	}
	roles := []string{}
	names := []string{}
	descriptions := []string{}
	for _, role := range specialistRoles {
		scope, p, err := available.forRole(role)
		if err != nil || len(scope.capabilities) == 0 {
			continue
		}
		roles = append(roles, role)
		caps := []string{}
		for _, cap := range scope.capabilities {
			if !slices.Contains(names, cap.Name) {
				names = append(names, cap.Name)
			}
			caps = append(caps, cap.Name+"("+wrapperForCapability(cap)+")")
		}
		descriptions = append(descriptions, p.Name+"["+role+"]："+strings.Join(caps, "、"))
	}
	if len(roles) == 0 {
		return nil
	}
	return []llm.ToolDef{{Name: specialistToolName, Description: "委派当前进档中的专业角色进行现场查询或动作预演，返回真实证据。每次只选相应角色的必要能力；预演不代表已施工。\n" + strings.Join(descriptions, "\n"), Parameters: toolkit.Schema(map[string]any{
		"role": map[string]any{"type": "string", "enum": roles}, "brief": map[string]any{"type": "string", "minLength": 1, "maxLength": 4000}, "capabilities": map[string]any{"type": "array", "minItems": 1, "maxItems": 10, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": names}},
	}, "role", "brief", "capabilities")}}
}

// executeSpecialist 职责：登记专业任务、运行独立角色并回传证据；使用：主模型委派入口；边界：拒绝跨角色能力、旧进档和过期观测，终态只更新本任务。
func (g *GameAssistantService) executeSpecialist(ctx context.Context, owner, goalID, groupID string, call llm.ToolCall) (string, error) {
	current, valid := gameOwnerIdentity()
	if !valid || current != owner {
		return "", errors.New("游戏助手身份已变化")
	}
	var args specialistArgs
	if err := toolkit.Decode(json.RawMessage(call.Function.Arguments), &args); err != nil {
		return "", err
	}
	args.Brief = strings.TrimSpace(args.Brief)
	if args.Brief == "" || len([]rune(args.Brief)) > 4000 || len(args.Capabilities) == 0 || len(args.Capabilities) > 10 {
		return "", errors.New("专业任务内容或能力范围无效")
	}
	available, p, err := g.currentSpecialistScope(args.Role)
	if err != nil {
		return "", err
	}
	selected := specialistScope{sessionID: available.sessionID, observation: available.observation}
	var outer []string
	for _, name := range args.Capabilities {
		if slices.ContainsFunc(selected.capabilities, func(c gamebridge.Capability) bool { return c.Name == name }) {
			return "", errors.New("重复申请专业能力")
		}
		index := slices.IndexFunc(available.capabilities, func(c gamebridge.Capability) bool { return c.Name == name })
		if index < 0 {
			return "", errors.New("角色未获准使用该游戏能力：" + name)
		}
		cap := available.capabilities[index]
		selected.capabilities = append(selected.capabilities, cap)
		wrapper := wrapperForCapability(cap)
		if !slices.Contains(outer, wrapper) {
			outer = append(outer, wrapper)
		}
	}
	taskID := g.shared.nextID("game_specialist")
	selected.propose = g.specialistActionProposal(owner, goalID, taskID, args.Role, selected.observation)
	scope := skill.Scope{BoxTools: outer, GameCapabilities: args.Capabilities}
	worldJSON, _ := json.Marshal(modelWorldContext(available.observation))
	lease, err := g.registerTask(registry.Request{Owner: owner, World: "session:" + selected.sessionID, Role: args.Role, Chain: taskID, TaskID: taskID, Brief: args.Brief, WorldSnapshot: string(worldJSON), Signature: registry.Signature{Action: "specialist_observation", Parent: groupID}, Player: scope, Available: scope, Requested: scope, ExpiresAt: time.Now().Add(5 * time.Minute)})
	if err != nil {
		return "", err
	}
	defer g.registry.ForgetChain(owner, taskID)
	audit.RecordTaskRegistration(lease.SessionID, lease.TaskID, lease)
	g.publishDelegationRole(goalID, groupID, taskID, p.Name, "running", "正在核查："+args.Brief)
	result, runErr := g.shared.runDelegatedRole(ctx, &g.registry, lease, owner, &selected)
	if finishErr := g.registry.Complete(lease, registry.Result{Status: result.Status, Output: result.Output}); finishErr != nil {
		runErr = errors.Join(runErr, finishErr)
	}
	if runErr != nil {
		status := "error"
		if ctx.Err() != nil {
			status = "canceled"
		}
		g.publishDelegationRole(goalID, groupID, taskID, p.Name, status, runErr.Error())
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		raw, _ := json.Marshal(map[string]any{"taskId": taskID, "role": args.Role, "status": status, "error": runErr.Error(), "evidence": delegationEvidenceSummary(result.Evidence)})
		return string(raw), nil
	}
	g.publishDelegationRole(goalID, groupID, taskID, p.Name, "done", result.Output)
	output, _ := toolkit.TruncateBytes(result.Output, 8000, "\n[已截断，完整结果见专业角色消息]")
	raw, err := json.Marshal(map[string]any{"taskId": taskID, "role": args.Role, "sessionId": selected.sessionID, "status": "done", "output": output, "evidence": delegationEvidenceSummary(result.Evidence)})
	return string(raw), err
}
