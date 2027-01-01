package environment

// 文件职责：绑定资源库列表、详情及操作记录。使用：由注册表注入同一环境管理服务。边界：只读镜像，详情不携带大段原文。

import (
	"context"
	"fmt"
	"strings"
	"time"

	"DysonSphereBox/agent/toolkit"
	svc "DysonSphereBox/service/environment"
)

// Tools 职责：借用已注册的资源库服务。使用：组装资源查询。边界：不直接访问存档文件。
type Tools struct {
	Environment *svc.EnvironmentManagerService // Environment 使用已注册的资源库服务处理条目和操作记录。
}

// ItemID 职责：统一资源主键输入。使用：详情与单项操作。边界：只接受列表返回的标识。
type ItemID struct {
	ItemID string `json:"itemId"` // ItemID 资源库条目标识，不接受本地路径。
}

// NormalizeID 职责：规范资源标识。使用：缺失时提示正确的列表来源。边界：不解析用户文件路径。
func NormalizeID(id *string, list string) error {
	*id = strings.TrimSpace(*id)
	if *id == "" {
		return fmt.Errorf("itemId 不能为空，请先调用 %s 获取", list)
	}
	return nil
}

// ready 职责：检查服务注入。使用：列表和详情。边界：依赖缺失不触发额外查盘。
func (s Tools) ready() func() error {
	return toolkit.Require(s.Environment != nil, "环境管理服务不可用")
}

// blueprintListArgs 职责：指定父目录和搜索词。使用：列出蓝图库。边界：空父目录代表根目录。
type blueprintListArgs struct {
	// ParentID 职责：父目录标识；使用：ListBlueprints；边界：可为空。
	ParentID string `json:"parentId"`
	// Query 职责：名称过滤关键词；使用：ListBlueprints；边界：最长 100 字符。
	Query string `json:"query"`
}

// ToolListBlueprints 职责：读取蓝图目录。使用：按父目录筛选。边界：保留完整总量，最多映射 50 个条目。
func (s Tools) ToolListBlueprints() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Guard: s.ready()}, nil, func(_ context.Context, in blueprintListArgs) (svc.EnvironmentBlueprintPage, error) {
		return s.Environment.ListBlueprints(strings.TrimSpace(in.ParentID), strings.TrimSpace(in.Query))
	}, func(page svc.EnvironmentBlueprintPage) any {
		items, cut := toolkit.ClipSlice(page.Items, 50, func(v svc.EnvironmentBlueprintItem) map[string]any {
			return map[string]any{"id": v.ID, "name": v.Name, "type": v.Type, "state": v.State, "updatedAt": v.UpdatedAt.Format(time.RFC3339)}
		})
		return map[string]any{"items": items, "total": len(page.Items), "truncated": cut, "page": map[string]any{
			"totalBlueprints": page.TotalBlueprints, "enabledBlueprints": page.EnabledBlueprints, "totalFolders": page.TotalFolders,
		}}
	})
}

// queryArgs 职责：指定存档关键词。使用：按名称搜索。边界：可省略。
type queryArgs struct {
	// Query 职责：名称过滤关键词；使用：传给服务查询；边界：可为空。
	Query string `json:"query"`
}

// ToolListSaves 职责：列出存档摘要。使用：查询最多 50 项。边界：不暴露存档文件路径。
func (s Tools) ToolListSaves() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Guard: s.ready()}, nil, func(_ context.Context, in queryArgs) ([]svc.EnvironmentSaveItem, error) {
		return s.Environment.ListSaves(strings.TrimSpace(in.Query))
	}, func(saves []svc.EnvironmentSaveItem) any {
		items, cut := toolkit.ClipSlice(saves, 50, func(v svc.EnvironmentSaveItem) map[string]any {
			return map[string]any{"id": v.ID, "name": v.Name, "updatedAt": v.LastModifiedAt.Format(time.RFC3339)}
		})
		return map[string]any{"items": items, "total": len(saves), "truncated": cut}
	})
}

// ToolGetModDetail 职责：读取本地 Mod 的受限详情。使用：按资源标识查询。边界：不查询远端或输出完整清单。
func (s Tools) ToolGetModDetail() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: s.ready()}, func(in *ItemID) error { return NormalizeID(&in.ItemID, "list_environment_mods") },
		func(_ context.Context, in ItemID) (svc.EnvironmentModDetail, error) {
			return s.Environment.GetModDetail(in.ItemID)
		},
		func(detail svc.EnvironmentModDetail) any {
			dependencies, cut := toolkit.ClipSlice(detail.Dependencies, 50, func(v svc.EnvironmentModDependency) map[string]any {
				return map[string]any{"name": v.Name, "version": v.Version}
			})
			return map[string]any{
				"itemId": detail.ID, "name": detail.Name, "version": detail.Version,
				"author":      detail.Author,
				"description": toolkit.Shorten(detail.Description, 500), "websiteUrl": detail.WebsiteURL,
				"dependencies": dependencies, "dependenciesTruncated": cut,
				"libraryPath": detail.LibraryPath,
				"supported":   detail.Supported, "warning": detail.Warning,
			}
		})
}

// ToolGetBlueprintDetail 职责：读取蓝图或戴森球统计。使用：按资源标识查询。边界：编码正文不进入模型。
func (s Tools) ToolGetBlueprintDetail() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: s.ready()}, func(in *ItemID) error { return NormalizeID(&in.ItemID, "list_blueprints") },
		func(_ context.Context, in ItemID) (svc.EnvironmentBlueprintDetail, error) {
			return s.Environment.GetBlueprintDetail(in.ItemID)
		}, blueprintDetail)
}

// environmentOperationIDArgs 职责：指定操作号。使用：受控查回。边界：必须为正整数。
type environmentOperationIDArgs struct {
	// ID 职责：环境操作记录 ID；使用：GetOperation；边界：必须大于 0。
	ID uint `json:"id"`
}

// ToolGetEnvironmentOperation 职责：查回环境操作。使用：按操作号读取。边界：详情超过 4 KiB 只返回长度。
func (s Tools) ToolGetEnvironmentOperation() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: s.ready()}, func(in *environmentOperationIDArgs) error { return toolkit.PositiveUint(in.ID, "id") },
		func(_ context.Context, in environmentOperationIDArgs) (svc.EnvironmentOperation, error) {
			return s.Environment.GetOperation(in.ID)
		}, operationDetail)
}
