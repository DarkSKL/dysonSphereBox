package agent

// 文件职责：把环境管理服务的写入结果裁剪为适合模型消费的摘要。
// 使用：环境、Mod 与蓝图写入工具统一调用；边界：不改变业务结果，不返回完整列表与绝对路径。

import "DysonSphereBox/service/environment"

// environmentOperationSummary 职责：裁剪环境操作结果，保留消息、操作 ID 与有限条目摘要。
// 使用：delete_mod、create_blueprint_folder、rename_blueprint_item、move_blueprint_item、delete_blueprint_item、enable_blueprint、disable_blueprint；边界：BlueprintPage 最多返回 50 条，Mods/Saves 只返回数量。
func (s *AgentService) environmentOperationSummary(result environment.EnvironmentOperationResult) map[string]any {
	payload := map[string]any{
		"message":     result.Message,
		"operationId": result.OperationID,
	}
	if result.Mod != nil {
		payload["mod"] = map[string]any{
			"itemId":           result.Mod.ID,
			"name":             result.Mod.Name,
			"version":          result.Mod.Version,
			"state":            result.Mod.State,
			"supported":        result.Mod.Supported,
			"installerManaged": result.Mod.InstallerManaged,
		}
	}
	if len(result.Mods) > 0 {
		payload["modCount"] = len(result.Mods)
	}
	if result.Blueprint != nil {
		payload["blueprint"] = map[string]any{
			"itemId":       result.Blueprint.ID,
			"parentId":     result.Blueprint.ParentID,
			"type":         result.Blueprint.Type,
			"name":         result.Blueprint.Name,
			"state":        result.Blueprint.State,
			"relativePath": result.Blueprint.RelativePath,
		}
	}
	if result.BlueprintPage != nil {
		const limit = 50
		items := make([]map[string]any, 0, min(len(result.BlueprintPage.Items), limit))
		for index, item := range result.BlueprintPage.Items {
			if index >= limit {
				break
			}
			items = append(items, map[string]any{
				"itemId":       item.ID,
				"parentId":     item.ParentID,
				"type":         item.Type,
				"name":         item.Name,
				"state":        item.State,
				"relativePath": item.RelativePath,
			})
		}
		payload["blueprintPage"] = map[string]any{
			"parentId":          result.BlueprintPage.ParentID,
			"items":             items,
			"totalBlueprints":   result.BlueprintPage.TotalBlueprints,
			"enabledBlueprints": result.BlueprintPage.EnabledBlueprints,
			"totalFolders":      result.BlueprintPage.TotalFolders,
			"truncated":         len(result.BlueprintPage.Items) > limit,
		}
	}
	if len(result.Saves) > 0 {
		payload["saveCount"] = len(result.Saves)
	}
	return payload
}
