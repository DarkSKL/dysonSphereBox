package environment

// 文件职责：裁剪资源库和操作响应。使用：Mod 与蓝图工具共用写结果。边界：不改变实际资源和业务状态。

import (
	"time"

	"DysonSphereBox/agent/toolkit"
	envdata "DysonSphereBox/helper/environment"
	svc "DysonSphereBox/service/environment"
)

// blueprintEntry 职责：选取资源节点摘要。使用：写入回执和回执中的目录页。边界：只保留相对路径。
func blueprintEntry(v svc.EnvironmentBlueprintItem) map[string]any {
	return map[string]any{"itemId": v.ID, "parentId": v.ParentID, "type": v.Type, "name": v.Name, "state": v.State, "relativePath": v.RelativePath}
}

// OperationSummary 职责：投影环境操作回执。使用：由各写入工具的 project 回调调用。边界：目录最多 50 项，Mod 和存档集合只保留计数。
func OperationSummary(result svc.EnvironmentOperationResult) any {
	payload := map[string]any{
		"message": result.Message, "operationId": result.OperationID,
	}
	if result.Mod != nil {
		payload["mod"] = map[string]any{
			"itemId": result.Mod.ID, "name": result.Mod.Name, "version": result.Mod.Version,
			"state": result.Mod.State, "supported": result.Mod.Supported, "installerManaged": result.Mod.InstallerManaged,
		}
	}
	if len(result.Mods) > 0 {
		payload["modCount"] = len(result.Mods)
	}
	if result.Blueprint != nil {
		payload["blueprint"] = blueprintEntry(*result.Blueprint)
	}
	if page := result.BlueprintPage; page != nil {
		items, cut := toolkit.ClipSlice(page.Items, 50, blueprintEntry)
		payload["blueprintPage"] = map[string]any{
			"parentId":        page.ParentID,
			"items":           items,
			"totalBlueprints": page.TotalBlueprints, "enabledBlueprints": page.EnabledBlueprints,
			"totalFolders": page.TotalFolders, "truncated": cut,
		}
	}
	if len(result.Saves) > 0 {
		payload["saveCount"] = len(result.Saves)
	}
	return payload
}

// blueprintDetail 职责：投影蓝图详情。使用：区分球壳和建筑统计。边界：建筑分类最多 20 组。
func blueprintDetail(detail svc.EnvironmentBlueprintDetail) any {
	updatedAt := ""
	if !detail.Item.UpdatedAt.IsZero() {
		updatedAt = detail.Item.UpdatedAt.Format(time.RFC3339)
	}
	item := map[string]any{
		"itemId": detail.Item.ID, "parentId": detail.Item.ParentID,
		"type": detail.Item.Type, "name": detail.Item.Name, "state": detail.Item.State,
		"sizeBytes": detail.Item.SizeBytes,
		"updatedAt": updatedAt, "relativePath": detail.Item.RelativePath,
		"extension":     detail.Item.Extension,
		"blueprintKind": detail.Item.BlueprintKind,
	}
	payload := map[string]any{
		"kind": detail.Kind, "item": item,
		"libraryPath": detail.LibraryPath, "codeBytes": len(detail.Code),
	}
	if detail.Kind == "sphere" && detail.Sphere != nil {
		payload["sphere"] = map[string]any{
			"type":        detail.Sphere.Type,
			"gameVersion": detail.Sphere.GameVersion,
			"layerCount":  len(detail.Sphere.Layers), "orbitCount": len(detail.Sphere.Orbits),
		}
		return payload
	}
	payload["summary"] = map[string]any{
		"areaCount":          detail.Parsed.Summary.AreaCount,
		"buildingCount":      detail.Parsed.Summary.BuildingCount,
		"connectionCount":    detail.Parsed.Summary.ConnectionCount,
		"parameterizedCount": detail.Parsed.Summary.ParameterizedCount,
		"contentCount":       detail.Parsed.Summary.ContentCount,
	}
	payload["meta"] = map[string]any{
		"title": detail.Parsed.Meta.Title, "gameVersion": detail.Parsed.Meta.GameVersion, "createdAt": detail.Parsed.Meta.CreatedAt,
	}
	groups, truncated := toolkit.ClipSlice(detail.Parsed.Summary.ItemGroups, 20, func(group envdata.BlueprintItemGroup) map[string]any {
		return map[string]any{"itemId": group.ItemID, "itemName": group.ItemName, "count": group.Count}
	})
	payload["itemGroups"], payload["itemGroupsTruncated"] = groups, truncated
	return payload
}

// operationDetail 职责：投影操作记录。使用：查询历史回执。边界：不回传超长详情。
func operationDetail(operation svc.EnvironmentOperation) any {
	payload := map[string]any{
		"id": operation.ID, "operation": operation.Operation, "kind": operation.Kind, "itemId": operation.ItemID,
		"status": operation.Status, "message": operation.Message,
		"createdAt": operation.CreatedAt.Format(time.RFC3339),
	}
	const detailLimit = 4096
	if len(operation.Detail) > 0 {
		if len(operation.Detail) > detailLimit {
			payload["detailBytes"] = len(operation.Detail)
			payload["detailTruncated"] = true
		} else {
			payload["detail"] = operation.Detail
		}
	}
	return payload
}
