package agent

// 文件职责：为主模型提供有界的目标和世界观测切片。
// 使用：注册任务及只读世界查询回执；边界：完整原始数据仍保存在目标记录，裁剪时明确标注，不能把缺失字段推定为零。

import (
	"encoding/json"

	"DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/helper/gamebridge"
)

// modelGoalContext 职责：限制历史计划输入体积；使用：规划上下文；边界：完整计划保留于数据库，不删除实际阶段记录。
func modelGoalContext(goal GameGoalView) any {
	raw, _ := json.Marshal(goal)
	if len(raw) <= 5000 {
		return goal
	}
	objective, _ := toolkit.TruncateBytes(goal.Objective, 1800, "[已截断]")
	stages := make([]map[string]string, 0, len(goal.Stages))
	for _, stage := range goal.Stages {
		id, _ := toolkit.TruncateBytes(stage.ID, 100, "[已截断]")
		title, _ := toolkit.TruncateBytes(stage.Title, 120, "[已截断]")
		stages = append(stages, map[string]string{"id": id, "title": title})
	}
	return map[string]any{"id": goal.ID, "objective": objective, "planVersion": goal.PlanVersion, "stages": stages, "boundSessionId": goal.BoundSessionID, "needsReview": goal.NeedsReview, "detailsTruncated": true}
}

// modelWorldContext 职责：限制单次世界观测模型输入；使用：主模型观测与后续规划；边界：保留会话和时刻，只裁剪模型副本并明确标注遗漏内容。
func modelWorldContext(world gamebridge.WorldObservation) any {
	raw, _ := json.Marshal(world)
	if len(raw) <= 6000 {
		return world
	}
	overview := map[string]any{}
	for _, key := range []string{"tick", "gameSeconds", "paused", "mode", "planetId", "starId", "energyJ", "capacityJ", "reactorEnergyJ", "blueprintLimit", "research", "localPower", "globalPower", "dyson"} {
		if value, ok := world.Overview[key]; ok {
			encoded, _ := json.Marshal(value)
			if len(encoded) <= 400 {
				overview[key] = value
			}
		}
	}
	inventory := map[string]any{}
	for _, key := range []string{"tick", "size", "occupied", "count"} {
		if value, ok := world.Inventory[key]; ok {
			inventory[key] = value
		}
	}
	if items, ok := world.Inventory["items"].([]any); ok {
		if len(items) > 24 {
			inventory["omittedItemCount"] = len(items) - 24
			items = items[:24]
		}
		inventory["items"] = items
	}
	return map[string]any{"sessionId": world.SessionID, "saveRef": world.SaveRef, "phase": world.Phase, "mode": world.Mode, "planetId": world.PlanetID, "tick": world.Tick, "observedAt": world.ObservedAt, "overview": overview, "inventory": inventory, "detailsTruncated": true}
}
