package mod

// 文件职责：管理资源库中的 Mod 条目。使用：按条目 ID 启用、停用或删除。边界：不以市场包键替代条目 ID。

import (
	"context"
	"strings"

	"DysonSphereBox/agent/toolkit"
	resource "DysonSphereBox/agent/tools/environment"
	"DysonSphereBox/service/environment"
)

// environmentModArgs 职责：资源库 Mod 查询参数；使用：list_environment_mods；边界：query 可为空。
type environmentModArgs struct {
	// Query 职责：名称过滤关键词；使用：ListMods；边界：可为空。
	Query string `json:"query"`
}

// ToolListEnvironmentMods 职责：查询本地 Mod。使用：按关键词筛选。边界：只投影前 100 项。
func (s Tools) ToolListEnvironmentMods() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Guard: toolkit.Require(s.Environment != nil, "环境管理服务不可用")}, nil,
		func(_ context.Context, in environmentModArgs) ([]environment.EnvironmentModItem, error) {
			return s.Environment.ListMods(strings.TrimSpace(in.Query))
		},
		func(mods []environment.EnvironmentModItem) any {
			items, cut := toolkit.ClipSlice(mods, 100, func(v environment.EnvironmentModItem) map[string]any {
				return map[string]any{"itemId": v.ID, "name": v.Name, "version": v.Version, "state": v.State, "supported": v.Supported, "installerManaged": v.InstallerManaged}
			})
			return map[string]any{"items": items, "total": len(mods), "truncated": cut}
		})
}

// checkItem 职责：验证资源库条目标识。使用：所有本地写入。边界：空值提示正确的查询工具。
func checkItem(in *resource.ItemID) error {
	return resource.NormalizeID(&in.ItemID, "list_environment_mods")
}

// toggle 职责：共享启停校验与回执。使用：以期望开关为准。边界：不在内存中伪造条目状态。
func (s Tools) toggle(enabled bool) toolkit.Handler {
	return toolkit.Adapt(s.mutation(s.Environment != nil, "环境管理服务不可用"), checkItem, func(_ context.Context, in resource.ItemID) (map[string]any, error) {
		itemID := in.ItemID
		var result environment.EnvironmentOperationResult
		var err error
		if enabled {
			result, err = s.Environment.EnableMod(itemID)
		} else {
			result, err = s.Environment.DisableMod(itemID)
		}
		if err != nil {
			return nil, err
		}
		payload := map[string]any{
			"itemId": itemID, "enabled": enabled,
			"message": result.Message, "operationId": result.OperationID,
		}
		if result.Mod != nil {
			payload["mod"] = map[string]any{
				"itemId": result.Mod.ID, "name": result.Mod.Name, "version": result.Mod.Version,
				"state": result.Mod.State, "supported": result.Mod.Supported, "installerManaged": result.Mod.InstallerManaged,
			}
		}
		return payload, nil
	}, nil)
}

// ToolEnableMod 职责：启用条目。使用：按 ID 调用。边界：由环境服务决定可用性。
func (s Tools) ToolEnableMod() toolkit.Handler { return s.toggle(true) }

// ToolDisableMod 职责：停用条目。使用：按 ID 调用。边界：不卸载安装包。
func (s Tools) ToolDisableMod() toolkit.Handler { return s.toggle(false) }

// ToolDeleteMod 职责：删除本地 Mod。使用：按 ID 调用。边界：只返回操作摘要。
func (s Tools) ToolDeleteMod() toolkit.Handler {
	return toolkit.Adapt(s.mutation(s.Environment != nil, "环境管理服务不可用"), checkItem,
		func(_ context.Context, in resource.ItemID) (environment.EnvironmentOperationResult, error) {
			return s.Environment.DeleteMod(in.ItemID)
		}, resource.OperationSummary)
}
