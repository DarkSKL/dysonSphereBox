package environment

// 文件职责：提交蓝图镜像节点变化及新旧同步记录。
// 使用：迁移流程保存回滚路径、复扫新身份并执行数据库事务。
// 边界：不在事务内删除游戏文件，失败交由调用方按顺序回滚。

import (
	"fmt"
	"path/filepath"
	"time"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/environment/blueprintlib"
	envpath "DysonSphereBox/helper/environment/pathops"
	environmentModel "DysonSphereBox/model/environment"

	"gorm.io/gorm"
)

// blueprintLibraryMigrationResult 描述客户端蓝图镜像节点迁移结果。
// 职责：保存迁移前后节点路径和迁移后应刷新的目录 ID。
// 使用：确认迁移流程在数据库失败时尝试回滚客户端镜像，并在成功后刷新列表。
// 边界：只描述客户端镜像节点，不包含游戏侧文件和同步记录。
type blueprintLibraryMigrationResult struct {
	// OldPath 职责：保存迁移前客户端镜像节点绝对路径；使用：失败回滚；边界：执行成功后通常不存在。
	OldPath string
	// NewPath 职责：保存迁移后客户端镜像节点绝对路径；使用：失败回滚和诊断；边界：路径是否存在由调用方检查。
	NewPath string
	// RefreshParentID 职责：保存迁移成功后前端应刷新的目录 ID；使用：ListBlueprints 调用；边界：根目录为空字符串。
	RefreshParentID string
	// Changed 职责：标记客户端镜像是否真实移动；使用：决定是否需要回滚；边界：false 表示路径未变化。
	Changed bool
}

// applyBlueprintLibraryMigration 执行客户端蓝图镜像移动或重命名。
// 职责：在游戏侧新目标和同步记录准备完成后，移动 AppData/blueprints 下的真实节点。
// 使用：confirmBlueprintMigrationWithoutOperation 调用。
// 边界：只处理客户端镜像；循环移动和命名冲突仍由既有无 operation 方法校验。
func (service *EnvironmentManagerService) applyBlueprintLibraryMigration(itemId string, operation string, targetParentId string, targetName string) (EnvironmentOperationResult, error) {
	result, err := service.applyBlueprintLibraryMigrationNode(itemId, operation, targetParentId, targetName)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	page, err := service.ListBlueprints(result.RefreshParentID, "")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	if !result.Changed {
		return EnvironmentOperationResult{Message: "蓝图位置未变化", BlueprintPage: &page}, nil
	}
	return EnvironmentOperationResult{Message: "蓝图资源已迁移", BlueprintPage: &page}, nil
}

// applyBlueprintLibraryMigrationNode 执行客户端蓝图镜像节点迁移。
// 职责：确认迁移时复核节点、执行镜像移动或改名并返回回滚路径。
// 使用：confirmBlueprintMigrationWithoutOperation 和无已启用条目的确认迁移调用。
// 边界：只移动客户端镜像，不写数据库；失败时调用方必须保持弹窗确认态。
func (service *EnvironmentManagerService) applyBlueprintLibraryMigrationNode(itemId string, operation string, targetParentId string, targetName string) (blueprintLibraryMigrationResult, error) {
	libraryRoot, node, err := blueprintlib.Lookup(itemId)
	if err != nil {
		return blueprintLibraryMigrationResult{}, err
	}
	beforePath := filepath.Join(libraryRoot, filepath.FromSlash(node.RelativePath))
	switch operation {
	case "move":
		targetParentPath, err := blueprintlib.FolderPath(targetParentId)
		if err != nil {
			return blueprintLibraryMigrationResult{}, err
		}
		afterPath := filepath.Join(filepath.Dir(beforePath), filepath.Base(beforePath))
		if root, rootErr := (environmentHelper.Resolver{}).LibraryRoot("blueprints"); rootErr == nil {
			afterPath = filepath.Join(root, filepath.FromSlash(targetParentPath), filepath.Base(beforePath))
		}
		refreshParentID, changed, err := service.moveBlueprintLibraryNode(itemId, targetParentId)
		if err != nil {
			return blueprintLibraryMigrationResult{}, err
		}
		if !changed {
			afterPath = beforePath
		}
		return blueprintLibraryMigrationResult{OldPath: beforePath, NewPath: afterPath, RefreshParentID: refreshParentID, Changed: changed}, nil
	case "rename":
		afterPath, changed := envpath.RenamedBlueprintPath(beforePath, targetName)
		refreshParentID, err := service.renameBlueprintLibraryNode(itemId, targetName)
		if err != nil {
			return blueprintLibraryMigrationResult{}, err
		}
		return blueprintLibraryMigrationResult{OldPath: beforePath, NewPath: afterPath, RefreshParentID: refreshParentID, Changed: changed}, nil
	default:
		return blueprintLibraryMigrationResult{}, fmt.Errorf("不支持的蓝图迁移操作: %s", operation)
	}
}

// loadSyncedBlueprintRecord 读取迁移前单个蓝图的旧同步记录。
// 职责：按蓝图资源 ID 和旧目标路径定位唯一同步证据。
// 使用：确认迁移执行前复核旧 hash 和旧目标文件状态。
// 边界：数据库未初始化、记录缺失或同一路径多记录都会返回错误，避免迁移误删。
func (service *EnvironmentManagerService) loadSyncedBlueprintRecord(itemId string, oldTargetPath string) (environmentModel.EnvSyncedFile, error) {
	records, err := service.loadSyncedFilesByItem(itemId, "blueprint")
	if err != nil {
		return environmentModel.EnvSyncedFile{}, err
	}
	for _, record := range records {
		if envpath.SameRecordedPath(record.TargetPath, oldTargetPath) {
			return record, nil
		}
	}
	return environmentModel.EnvSyncedFile{}, fmt.Errorf("未找到旧蓝图同步记录: %s", oldTargetPath)
}

// attachBlueprintMigrationNewResources 绑定迁移后扫描出的蓝图资源。
// 职责：在客户端镜像已移动后，用新相对路径重新扫描资源 ID、父节点和展示信息。
// 使用：确认迁移提交数据库前调用，确保路径派生 ID 被正确迁移。
// 边界：只读取客户端镜像；找不到新文件时返回错误并由调用方尝试回滚镜像移动。
func (service *EnvironmentManagerService) attachBlueprintMigrationNewResources(libraryRoot string, commitEntries []blueprintMigrationCommitEntry) error {
	resources, err := environmentHelper.ScanBlueprints(libraryRoot)
	if err != nil {
		return err
	}
	resourcesByRelativePath := make(map[string]environmentHelper.BlueprintResource, len(resources))
	for _, resource := range resources {
		resourcesByRelativePath[filepath.ToSlash(filepath.Clean(resource.RelativePath))] = resource
	}
	for index := range commitEntries {
		newRelativePath := filepath.ToSlash(filepath.Clean(commitEntries[index].PreviewEntry.NewRelativePath))
		resource, ok := resourcesByRelativePath[newRelativePath]
		if !ok || resource.Type != "blueprint" {
			return fmt.Errorf("迁移后未找到客户端蓝图镜像: %s", newRelativePath)
		}
		commitEntries[index].NewResource = resource
		commitEntries[index].NewPlan.SourcePath = filepath.Join(libraryRoot, filepath.FromSlash(newRelativePath))
	}
	return nil
}

// commitBlueprintMigrationRecords 提交蓝图迁移后的数据库记录。
// 职责：把旧路径派生的 EnvItem 和同步记录迁移到新路径派生的资源 ID。
// 使用：确认迁移在客户端镜像移动完成后调用。
// 边界：只提交数据库，不删除旧游戏侧文件；失败时调用方决定是否回滚客户端镜像。
func (service *EnvironmentManagerService) commitBlueprintMigrationRecords(commitEntries []blueprintMigrationCommitEntry, targetRoot string) error {
	if core.GLOBAL.DB == nil {
		return fmt.Errorf("database is not initialized")
	}
	now := time.Now()
	return core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		for _, commitEntry := range commitEntries {
			previousItem := environmentModel.EnvItem{}
			if err := tx.Where("id = ? AND kind = ?", commitEntry.PreviewEntry.ItemID, "blueprint").First(&previousItem).Error; err != nil {
				return err
			}
			if !envpath.SameRecordedPath(commitEntry.OldRecord.TargetPath, commitEntry.PreviewEntry.OldTargetPath) {
				return fmt.Errorf("旧同步记录目标路径不一致: %s", commitEntry.PreviewEntry.OldTargetPath)
			}
			if !envpath.SameRecordedPath(commitEntry.NewPlan.TargetPath, commitEntry.PreviewEntry.NewTargetPath) {
				return fmt.Errorf("新同步记录目标路径不一致: %s", commitEntry.PreviewEntry.NewTargetPath)
			}
			newItem := blueprintlib.ItemRecord(commitEntry.NewResource, environmentHelper.EnvironmentStateEnabled, previousItem.SourceType)
			newItem.OriginPath = previousItem.OriginPath
			newItem.MetadataJSON = previousItem.MetadataJSON
			newItem.CreatedAt = previousItem.CreatedAt
			newItem.UpdatedAt = now
			if newItem.CreatedAt.IsZero() {
				newItem.CreatedAt = now
			}
			if previousItem.ID != newItem.ID {
				if err := tx.Where("id = ? AND kind = ?", newItem.ID, "blueprint").Delete(&environmentModel.EnvItem{}).Error; err != nil {
					return err
				}
			}
			if err := tx.Save(&newItem).Error; err != nil {
				return err
			}
			if previousItem.ID != newItem.ID {
				if err := tx.Where("id = ? AND kind = ?", previousItem.ID, "blueprint").Delete(&environmentModel.EnvItem{}).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("item_id = ? AND kind = ? AND target_path = ?", commitEntry.OldRecord.ItemID, "blueprint", commitEntry.OldRecord.TargetPath).Delete(&environmentModel.EnvSyncedFile{}).Error; err != nil {
				return err
			}
			newRecord := environmentModel.EnvSyncedFile{
				ItemID:         newItem.ID,
				Kind:           "blueprint",
				SourcePath:     commitEntry.NewPlan.SourcePath,
				TargetPath:     commitEntry.NewPlan.TargetPath,
				TargetRootPath: targetRoot,
				RelativePath:   commitEntry.NewPlan.RelativePath,
				SHA256:         commitEntry.NewPlan.SHA256,
				FileSize:       commitEntry.NewPlan.FileSize,
				SyncedAt:       now,
			}
			if err := tx.Create(&newRecord).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
