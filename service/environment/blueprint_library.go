package environment

// 文件职责：编排蓝图库节点的移动、改名、删除与导出。
// 使用：环境页调用并按原操作类型记账。
// 边界：已启用节点的移动和改名统一经过迁移确认流程。

import (
	"fmt"
	"path/filepath"

	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/environment/blueprintlib"
	envpath "DysonSphereBox/helper/environment/pathops"
)

// RenameBlueprintItem 重命名客户端蓝图文件或文件夹。
// 职责：创建环境操作记录，并在客户端镜像资源库中执行安全重命名；已启用蓝图同步迁移游戏侧文件和同步记录。
// 使用：蓝图右键或内联重命名时调用。
// 边界：目标名称冲突、真实目录未确认或旧目标被外部修改时返回错误，不要求用户先禁用。
// @MCP:tool
// @MCP:name rename_blueprint_item
// @MCP:group blueprint
// @MCP:description 重命名本地蓝图资源库中的蓝图或文件夹；已启用蓝图会同步迁移游戏侧文件
// @MCP:displayName 重命名蓝图
// @MCP:prompt 适用场景：当用户需要「重命名蓝图」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain blueprint
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolRenameBlueprintItem
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:param name {"maxLength":100,"minLength":1,"type":"string"}
// @MCP:required itemId,name
func (service *EnvironmentManagerService) RenameBlueprintItem(itemId string, name string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("rename", "blueprint", itemId, map[string]interface{}{
		"itemId": itemId,
		"name":   name,
	}, func() (EnvironmentOperationResult, error) {
		return service.confirmBlueprintMigrationWithoutOperation(itemId, "rename", "", name)
	})
}

// renameBlueprintLibraryNode 重命名客户端蓝图镜像节点。
// 职责：封装蓝图文件或文件夹的名称校验和真实 os.Rename 调用。
// 使用：确认迁移流程在游戏侧文件和同步记录准备完成后调用。
// 边界：只移动客户端镜像，不写同步记录、不删除游戏侧旧目标；目标名称存在时返回错误。
func (service *EnvironmentManagerService) renameBlueprintLibraryNode(itemId string, name string) (string, error) {
	libraryRoot, selected, err := blueprintlib.Lookup(itemId)
	if err != nil {
		return "", err
	}
	oldPath := filepath.Join(libraryRoot, filepath.FromSlash(selected.RelativePath))
	newPath, err := blueprintlib.RenamedPath(selected, oldPath, name)
	if err != nil {
		return "", err
	}
	if filepath.Clean(oldPath) == filepath.Clean(newPath) {
		return selected.ParentID, nil
	}
	if !envpath.SameTarget(oldPath, newPath) && envpath.Occupied(newPath) {
		return "", fmt.Errorf("目标名称已存在")
	}
	if err := envpath.Rename(oldPath, newPath); err != nil {
		return "", fmt.Errorf("重命名蓝图资源失败: %w", err)
	}
	return selected.ParentID, nil
}

// MoveBlueprintItem 移动客户端蓝图文件或文件夹。
// 职责：创建环境操作记录，并在 AppData/blueprints 镜像目录内移动蓝图节点；已启用蓝图会同步迁移游戏侧文件和同步记录。
// 使用：环境页蓝图拖拽移动或移动命令调用。
// 边界：不弹出确认流程；目标冲突、复制失败、旧目标删除失败或数据库失败时返回错误并阻止本次移动。
// @MCP:tool
// @MCP:name move_blueprint_item
// @MCP:group blueprint
// @MCP:description 移动本地蓝图资源库中的蓝图或文件夹到目标文件夹；已启用蓝图会同步迁移，不能移动到自身子目录
// @MCP:displayName 移动蓝图
// @MCP:prompt 适用场景：当用户需要「移动蓝图」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain blueprint
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolMoveBlueprintItem
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:param targetParentId {"default":"","maxLength":120,"type":"string"}
// @MCP:required itemId
func (service *EnvironmentManagerService) MoveBlueprintItem(itemId string, targetParentId string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("move", "blueprint", itemId, map[string]interface{}{
		"itemId":         itemId,
		"targetParentId": targetParentId,
	}, func() (EnvironmentOperationResult, error) {
		return service.confirmBlueprintMigrationWithoutOperation(itemId, "move", targetParentId, "")
	})
}

// moveBlueprintLibraryNode 移动客户端蓝图镜像节点。
// 职责：复核移动目标、拒绝循环移动并在客户端镜像内移动节点。
// 使用：迁移预览与已启用项复核完成后，由确认流程调用。
// 边界：只处理 AppData/blueprints 内的路径，不更新游戏侧文件或数据库同步证据。
func (service *EnvironmentManagerService) moveBlueprintLibraryNode(itemId string, targetParentId string) (string, bool, error) {
	libraryRoot, resources, err := blueprintlib.Scan()
	if err != nil {
		return "", false, err
	}
	tree := blueprintlib.Index(resources)
	selected, ok := tree.Find(itemId)
	if !ok {
		return "", false, fmt.Errorf("未找到蓝图资源")
	}
	if selected.ParentID == targetParentId {
		return targetParentId, false, nil
	}
	if selected.Type == "folder" && tree.Contains(selected.ID, targetParentId) {
		return "", false, fmt.Errorf("不能把文件夹移动到自身或子文件夹中")
	}
	// 已启用项由确认流程迁移。沿用移动前的状态查询，读取失败仍须在写入前终止。
	if _, err := service.loadItemStates("blueprint"); err != nil {
		return "", false, err
	}
	targetParentPath, err := blueprintlib.FolderPath(targetParentId)
	if err != nil {
		return "", false, err
	}
	sourcePath := filepath.Join(libraryRoot, filepath.FromSlash(selected.RelativePath))
	targetPath := filepath.Join(libraryRoot, filepath.FromSlash(targetParentPath), filepath.Base(sourcePath))
	if err := environmentHelper.MovePathWithinRootSafely(libraryRoot, sourcePath, targetPath); err != nil {
		return "", false, err
	}
	return targetParentId, true, nil
}

// DeleteBlueprintItem 删除客户端蓝图文件或文件夹。
// 职责：创建环境操作记录，已启用蓝图先安全禁用，再删除客户端镜像节点。
// 使用：环境页蓝图删除操作调用。
// 边界：文件夹内存在已启用蓝图时逐个禁用，任一失败则停止删除。
// @MCP:tool
// @MCP:name delete_blueprint_item
// @MCP:group blueprint
// @MCP:description 删除本地蓝图资源库中的蓝图或文件夹；已启用蓝图会先安全禁用，删除后不可恢复
// @MCP:displayName 删除蓝图
// @MCP:prompt 适用场景：当用户需要「删除蓝图」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认目标蓝图或文件夹；删除后不可恢复，必须先根据真实回执确认结果。
// @MCP:domain blueprint
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolDeleteBlueprintItem
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:required itemId
func (service *EnvironmentManagerService) DeleteBlueprintItem(itemId string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("delete", "blueprint", itemId, map[string]interface{}{
		"itemId": itemId,
	}, func() (EnvironmentOperationResult, error) {
		return service.deleteBlueprintItemWithoutOperation(itemId)
	})
}

// deleteBlueprintItemWithoutOperation 执行蓝图删除的真实清理逻辑。
// 职责：先禁用已同步蓝图，再删除客户端镜像和数据库记录。
// 使用：DeleteBlueprintItem 登记操作后调用。
// 边界：不创建 operation 记录；任一禁用失败即停止删除。
func (service *EnvironmentManagerService) deleteBlueprintItemWithoutOperation(itemId string) (EnvironmentOperationResult, error) {
	libraryRoot, resources, err := blueprintlib.Scan()
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	tree := blueprintlib.Index(resources)
	selected, ok := tree.Find(itemId)
	if !ok {
		return EnvironmentOperationResult{}, fmt.Errorf("未找到蓝图资源")
	}
	parentId := selected.ParentID
	blueprintIDs := tree.FileIDs(selected)
	states, err := service.loadItemStates("blueprint")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	for _, blueprintID := range blueprintIDs {
		if states[blueprintID] == environmentHelper.EnvironmentStateEnabled {
			if err := service.disableSyncedItem(blueprintID, "blueprint"); err != nil {
				return EnvironmentOperationResult{}, err
			}
		}
	}
	if err := service.removeBlueprintNode(libraryRoot, selected.RelativePath, blueprintIDs); err != nil {
		return EnvironmentOperationResult{}, err
	}
	page, err := service.ListBlueprints(parentId, "")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return EnvironmentOperationResult{Message: "蓝图资源已删除", BlueprintPage: &page}, nil
}

// removeBlueprintNode 职责：删除已解除启用的镜像节点，再按顺序移除各文件的数据库记录。
// 使用：单项和批量删除在完成各自的禁用检查后调用；边界：镜像删除失败不删记录，逐项事务失败即返回首个错误。
func (service *EnvironmentManagerService) removeBlueprintNode(libraryRoot, relativePath string, blueprintIDs []string) error {
	targetPath := filepath.Join(libraryRoot, filepath.FromSlash(relativePath))
	if err := environmentHelper.RemovePathWithinRootSafely(libraryRoot, targetPath); err != nil {
		return err
	}
	for _, blueprintID := range blueprintIDs {
		if err := service.deleteEnvItemAndSyncedFiles(blueprintID, "blueprint"); err != nil {
			return err
		}
	}
	return nil
}

// ExportBlueprint 导出客户端蓝图文件到指定目录。
// 职责：创建环境操作记录，并把单个蓝图文件从客户端镜像目录复制到用户指定目录。
// 使用：环境页蓝图导出操作调用。
// 边界：只导出单个蓝图文件，不导出文件夹。
func (service *EnvironmentManagerService) ExportBlueprint(itemId string, targetDir string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("export", "blueprint", itemId, map[string]interface{}{
		"itemId":    itemId,
		"targetDir": targetDir,
	}, func() (EnvironmentOperationResult, error) {
		return service.exportBlueprintWithoutOperation(itemId, targetDir)
	})
}

// exportBlueprintWithoutOperation 执行蓝图导出的真实复制逻辑。
// 职责：定位单个客户端蓝图文件并复制到目标目录。
// 使用：ExportBlueprint 登记操作后调用。
// 边界：不创建 operation 记录，不修改源文件。
func (service *EnvironmentManagerService) exportBlueprintWithoutOperation(itemId string, targetDir string) (EnvironmentOperationResult, error) {
	libraryRoot, resources, err := blueprintlib.Scan()
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	selected, ok := blueprintlib.FindNode(resources, itemId, "")
	if !ok || selected.Type != "blueprint" {
		return EnvironmentOperationResult{}, fmt.Errorf("只能导出单个蓝图文件")
	}
	sourcePath := filepath.Join(libraryRoot, filepath.FromSlash(selected.RelativePath))
	if _, err := environmentHelper.ImportFilesIntoRootSafely([]string{sourcePath}, targetDir); err != nil {
		return EnvironmentOperationResult{}, err
	}
	return EnvironmentOperationResult{Message: "蓝图已导出"}, nil
}
