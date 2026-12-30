package agent

// 文件职责：提供主规划 Agent 的结构化计划登记和只读世界观测工具。
// 使用：游戏助手模型内部工具循环；边界：阶段计划只记录待执行工作，不允许模型宣称游戏任务已经完成。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/toolkit"
)

// planToolName 职责：标识结构化计划保存；使用：主助手内部工具分发；边界：不向工具助手 MCP 目录开放。
const planToolName = "update_game_plan"

// worldToolName 职责：标识真实世界观测；使用：主助手内部工具分发；边界：只读取固定能力。
const worldToolName = "observe_game_world"

// planningTools 职责：汇总委派、计划与当前授权的世界观测定义；使用：每轮请求；边界：没有游戏写入能力。
func (g *GameAssistantService) planningTools() []llm.ToolDef {
	tools := g.delegationDefinition()
	tools = append(tools, g.specialistDefinition()...)
	text := map[string]any{"type": "string", "minLength": 1, "maxLength": 500}
	id := map[string]any{"type": "string", "minLength": 1, "maxLength": 80}
	stage := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"id", "title", "objective", "dependsOn", "criteria"}, "properties": map[string]any{
		"id": id, "title": text, "objective": text, "dependsOn": map[string]any{"type": "array", "maxItems": 12, "items": id}, "criteria": map[string]any{"type": "array", "minItems": 1, "maxItems": 8, "items": text},
	}}
	tools = append(tools, llm.ToolDef{Name: planToolName, Description: "为当前长期游戏目标保存或修订结构化阶段计划。只保存待执行阶段与可验证验收标准；单次独立工具查询无需改动计划。", Parameters: toolkit.Schema(map[string]any{"stages": map[string]any{"type": "array", "minItems": 1, "maxItems": 12, "items": stage}}, "stages")})
	if g.worldReadAllowed() {
		tools = append(tools, llm.ToolDef{Name: worldToolName, Description: "读取真实游戏进档的世界概况和机甲背包。当前游戏未运行或插件失联时返回错误；与目标绑定不一致时只做现场核对。", Parameters: toolkit.Schema(map[string]any{})})
	}
	return tools
}

// applyGoalPlan 职责：校验阶段 DAG 并持久化新计划版本；使用：主模型明确提交计划；边界：所有阶段均为待执行，不修改世界绑定和实际执行证据。
func (g *GameAssistantService) applyGoalPlan(goalID, groupID string, args json.RawMessage) (string, error) {
	var input struct {
		Stages []GoalStage `json:"stages"`
	}
	if err := toolkit.Decode(args, &input); err != nil {
		return "", err
	}
	stages := input.Stages
	if err := g.validateGoalStages(stages); err != nil {
		return "", err
	}
	g.mu.Lock()
	if g.id != goalID || g.lastTask != groupID || g.done == nil {
		g.mu.Unlock()
		return "", errors.New("当前规划已失效")
	}
	previous := g.goal
	g.goal.Stages = stages
	g.goal.PlanVersion++
	if g.goal.BoundSessionID == "" || (g.worldViewLocked().Status == "ready" && g.world.SessionID == g.goal.BoundSessionID) {
		g.goal.NeedsReview = false
	}
	if err := g.persistGoalLocked(); err != nil {
		g.goal = previous
		g.mu.Unlock()
		return "", err
	}
	version := g.goal.PlanVersion
	if g.controlMode == "review" && !g.goal.NeedsReview {
		g.controlMode, g.controlMessage = "paused", "阶段计划已重新核对，等待新的动作预演"
	}
	g.mu.Unlock()
	g.emitUpdated()
	raw, err := json.Marshal(map[string]any{"status": "saved", "planVersion": version, "stageCount": len(stages), "message": "已保存阶段计划，等待执行与实际验收"})
	return string(raw), err
}

// validateGoalStages 职责：确保计划具有唯一阶段标识、已存在的依赖和非空验收标准；使用：提交计划前；边界：拒绝环路及过长输入。
func (g *GameAssistantService) validateGoalStages(stages []GoalStage) error {
	if len(stages) == 0 || len(stages) > 12 {
		return errors.New("阶段数量必须在 1 到 12 之间")
	}
	ids := make(map[string]GoalStage, len(stages))
	for i := range stages {
		stage := &stages[i]
		stage.ID, stage.Title, stage.Objective = strings.TrimSpace(stage.ID), strings.TrimSpace(stage.Title), strings.TrimSpace(stage.Objective)
		if stage.ID == "" || len([]rune(stage.ID)) > 80 || stage.Title == "" || len([]rune(stage.Title)) > 500 || stage.Objective == "" || len([]rune(stage.Objective)) > 500 || len(stage.Criteria) == 0 || len(stage.Criteria) > 8 || len(stage.DependsOn) > 12 {
			return errors.New("阶段内容或验收条件无效")
		}
		if _, exists := ids[stage.ID]; exists {
			return errors.New("阶段标识重复")
		}
		for _, criterion := range stage.Criteria {
			if strings.TrimSpace(criterion) == "" || len([]rune(criterion)) > 500 {
				return errors.New("验收条件不能为空或过长")
			}
		}
		ids[stage.ID] = *stage
	}
	state := make(map[string]int, len(ids))
	var visit func(string) bool
	visit = func(id string) bool {
		if state[id] == 1 {
			return false
		}
		if state[id] == 2 {
			return true
		}
		stage, ok := ids[id]
		if !ok {
			return false
		}
		state[id] = 1
		seen := map[string]bool{}
		for _, parent := range stage.DependsOn {
			if seen[parent] || !visit(parent) {
				return false
			}
			seen[parent] = true
		}
		state[id] = 2
		return true
	}
	for id := range ids {
		if !visit(id) {
			return errors.New("计划包含循环、重复或缺失的前置阶段")
		}
	}
	return nil
}

// observeForPlanning 职责：向主模型交付当前世界事实及其绑定关系；使用：只读观测工具；边界：不自动绑定到旧目标，跨进档返回核对提示。
func (g *GameAssistantService) observeForPlanning(ctx context.Context) (string, error) {
	view, err := g.refreshWorld(ctx)
	if err != nil {
		return "", err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	data := map[string]any{"world": view, "boundSessionId": g.goal.BoundSessionID}
	if view.Status == "ready" {
		data["observation"] = modelWorldContext(g.world)
	}
	if g.goal.BoundSessionID != "" && g.goal.BoundSessionID != view.SessionID {
		data["warning"] = "当前进档与目标绑定不同，旧计划仅供历史参考，等待玩家重新绑定并核对。"
	}
	raw, err := json.Marshal(data)
	return string(raw), err
}
