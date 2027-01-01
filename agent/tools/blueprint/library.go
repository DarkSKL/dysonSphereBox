package blueprint

// 文件职责：操作本地蓝图目录。使用：转发验证后的单项请求。边界：路径确认、冲突与同步由环境管理服务负责。

import (
	"context"
	"errors"
	"strings"

	"DysonSphereBox/agent/toolkit"
	resource "DysonSphereBox/agent/tools/environment"
	"DysonSphereBox/service/environment"
)

// createBlueprintFolderArgs 职责：create_blueprint_folder 参数；使用：创建蓝图文件夹；边界：parentId 为空表示根目录，name 最长 100 字符。
type createBlueprintFolderArgs struct {
	// ParentID 职责：父文件夹 ID；使用：CreateBlueprintFolder；边界：为空表示根目录。
	ParentID string `json:"parentId"`
	// Name 职责：新文件夹名称；使用：CreateBlueprintFolder；边界：必填，最长 100 字符。
	Name string `json:"name"`
}

// renameBlueprintArgs 职责：rename_blueprint_item 参数；使用：重命名蓝图或文件夹；边界：itemId 与 name 必填。
type renameBlueprintArgs struct {
	// ItemID 职责：蓝图或文件夹 ID；使用：RenameBlueprintItem；边界：必填，需来自列表查询。
	ItemID string `json:"itemId"`
	// Name 职责：新名称；使用：RenameBlueprintItem；边界：必填，最长 100 字符。
	Name string `json:"name"`
}

// moveBlueprintArgs 职责：move_blueprint_item 参数；使用：移动蓝图或文件夹；边界：itemId 必填，targetParentId 为空表示根目录。
type moveBlueprintArgs struct {
	// ItemID 职责：蓝图或文件夹 ID；使用：MoveBlueprintItem；边界：必填，需来自列表查询。
	ItemID string `json:"itemId"`
	// TargetParentID 职责：目标父文件夹 ID；使用：MoveBlueprintItem；边界：为空表示根目录。
	TargetParentID string `json:"targetParentId"`
}

// libraryOptions 职责：检查写权限和资源库服务。使用：文件夹与蓝图操作共用。边界：不直接访问游戏目录。
func (s Tools) libraryOptions() toolkit.AdaptOptions {
	return s.write(s.Environment != nil, "环境管理服务不可用")
}

// normalizeName 职责：校验文件夹和蓝图名称。使用：创建或重命名。边界：保留原名称长度限制与提示。
func normalizeName(name *string) error {
	v, err := toolkit.TrimText(*name, "name", true, 100)
	if err != nil && strings.TrimSpace(*name) != "" {
		return errors.New("name 不能超过 100 字符")
	}
	*name = v
	return err
}

// ToolCreateBlueprintFolder 职责：创建文件夹。使用：指定父目录与名称。边界：不直接写入游戏目录。
func (s Tools) ToolCreateBlueprintFolder() toolkit.Handler {
	return toolkit.Adapt(s.libraryOptions(), func(in *createBlueprintFolderArgs) error {
		in.ParentID = strings.TrimSpace(in.ParentID)
		return normalizeName(&in.Name)
	}, func(_ context.Context, in createBlueprintFolderArgs) (environment.EnvironmentOperationResult, error) {
		return s.Environment.CreateBlueprintFolder(in.ParentID, in.Name)
	}, resource.OperationSummary)
}

// ToolRenameBlueprintItem 职责：重命名蓝图或目录。使用：传入原条目标识。边界：冲突处理交由环境服务。
func (s Tools) ToolRenameBlueprintItem() toolkit.Handler {
	return toolkit.Adapt(s.libraryOptions(), func(in *renameBlueprintArgs) error {
		if err := resource.NormalizeID(&in.ItemID, "list_blueprints"); err != nil {
			return err
		}
		return normalizeName(&in.Name)
	}, func(_ context.Context, in renameBlueprintArgs) (environment.EnvironmentOperationResult, error) {
		return s.Environment.RenameBlueprintItem(in.ItemID, in.Name)
	}, resource.OperationSummary)
}

// ToolMoveBlueprintItem 职责：移动蓝图或目录。使用：指定目标父目录。边界：空目标表示根目录。
func (s Tools) ToolMoveBlueprintItem() toolkit.Handler {
	return toolkit.Adapt(s.libraryOptions(), func(in *moveBlueprintArgs) error {
		in.TargetParentID = strings.TrimSpace(in.TargetParentID)
		return resource.NormalizeID(&in.ItemID, "list_blueprints")
	}, func(_ context.Context, in moveBlueprintArgs) (environment.EnvironmentOperationResult, error) {
		return s.Environment.MoveBlueprintItem(in.ItemID, in.TargetParentID)
	}, resource.OperationSummary)
}

// itemAction 职责：适配单一资源标识的操作。使用：删除、启停共用。边界：不接受任意路径。
func (s Tools) itemAction(run func(string) (environment.EnvironmentOperationResult, error)) toolkit.Handler {
	return toolkit.Adapt(s.libraryOptions(), func(in *resource.ItemID) error { return resource.NormalizeID(&in.ItemID, "list_blueprints") },
		func(_ context.Context, in resource.ItemID) (environment.EnvironmentOperationResult, error) {
			return run(in.ItemID)
		}, resource.OperationSummary)
}

// ToolDeleteBlueprintItem 职责：删除指定条目。使用：按 ID 提交。边界：沿用业务保护。
func (s Tools) ToolDeleteBlueprintItem() toolkit.Handler {
	return s.itemAction(s.Environment.DeleteBlueprintItem)
}

// ToolEnableBlueprint 职责：启用蓝图。使用：按 ID 提交。边界：同步仍需真实目录核验。
func (s Tools) ToolEnableBlueprint() toolkit.Handler {
	return s.itemAction(s.Environment.EnableBlueprint)
}

// ToolDisableBlueprint 职责：停用蓝图。使用：按 ID 提交。边界：只撤回受管同步。
func (s Tools) ToolDisableBlueprint() toolkit.Handler {
	return s.itemAction(s.Environment.DisableBlueprint)
}
