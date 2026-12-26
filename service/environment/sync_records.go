package environment

// 文件职责：维护资源状态、同步证据和安全禁用计划。
// 使用：纳管、启停、冲突修复及蓝图迁移在原事务边界调用。
// 边界：禁用前核对目标根和指纹，数据库失败不得当作成功。

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/helper/modDependence/fileops"
	environmentModel "DysonSphereBox/model/environment"
	"DysonSphereBox/utils"

	"gorm.io/gorm"
)

// loadSyncedFilesByItem 读取指定资源的同步文件记录。
// 职责：为冲突恢复和解除同步记录复用记录读取逻辑。
// 使用：UpdateClientMirrorFromGame、RestoreGameFromClientMirror 和 UnlinkEnvironmentSyncRecord 调用。
// 边界：数据库未初始化时返回错误；不修改任何状态。
func (service *EnvironmentManagerService) loadSyncedFilesByItem(itemId string, kind string) ([]environmentModel.EnvSyncedFile, error) {
	if core.GLOBAL.DB == nil {
		return nil, fmt.Errorf("database is not initialized")
	}
	records := []environmentModel.EnvSyncedFile{}
	if err := core.GLOBAL.DB.Where("item_id = ? AND kind = ?", itemId, kind).Find(&records).Error; err != nil {
		return nil, err
	}
	return records, nil
}

// deleteEnvSyncedFiles 删除指定资源的同步记录。
// 职责：在解除同步或资源删除时清理环境同步证据。
// 使用：UnlinkEnvironmentSyncRecord 和 deleteEnvItemAndSyncedFiles 调用。
// 边界：只删除同步表记录，不改写 EnvItem。
func (service *EnvironmentManagerService) deleteEnvSyncedFiles(itemId string, kind string) error {
	if core.GLOBAL.DB == nil {
		return nil
	}
	return core.GLOBAL.DB.Where("item_id = ? AND kind = ?", itemId, kind).Delete(&environmentModel.EnvSyncedFile{}).Error
}

// replaceSyncedFileRecord 用最新的 hash 和大小替换单条同步记录。
// 职责：在用户选择用某一侧覆盖另一侧后同步刷新证据。
// 使用：冲突恢复流程在文件覆盖成功后调用。
// 边界：只更新记录证据，不决定资源状态。
func (service *EnvironmentManagerService) replaceSyncedFileRecord(record environmentModel.EnvSyncedFile) error {
	if core.GLOBAL.DB == nil {
		return fmt.Errorf("database is not initialized")
	}
	now := time.Now()
	record.ID = 0
	record.SyncedAt = now
	return core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("item_id = ? AND kind = ? AND target_path = ?", record.ItemID, record.Kind, record.TargetPath).Delete(&environmentModel.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		return tx.Create(&record).Error
	})
}

// loadItemStates 读取指定类型资源的持久化状态。
// 职责：把 environment_items 中的状态映射到列表扫描结果。
// 使用：ListMods 和 ListBlueprints 调用。
// 边界：数据库未初始化时返回错误；缺失记录由扫描结果保持 default。
func (service *EnvironmentManagerService) loadItemStates(kind string) (map[string]string, error) {
	items := []environmentModel.EnvItem{}
	if core.GLOBAL.DB == nil {
		return map[string]string{}, nil
	}
	if err := core.GLOBAL.DB.Where("kind = ?", kind).Find(&items).Error; err != nil {
		return nil, err
	}
	states := make(map[string]string, len(items))
	for _, item := range items {
		states[item.ID] = item.State
	}
	return states, nil
}

// deleteEnvItemAndSyncedFiles 删除资源状态和同步记录。
// 职责：在客户端镜像删除后清理环境管理数据库中的资源痕迹。
// 使用：DeleteMod 和 DeleteBlueprintItem 调用。
// 边界：只清理指定 kind 的记录，不删除真实文件。
func (service *EnvironmentManagerService) deleteEnvItemAndSyncedFiles(itemId string, kind string) error {
	if core.GLOBAL.DB == nil {
		return nil
	}
	return core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("item_id = ? AND kind = ?", itemId, kind).Delete(&environmentModel.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ? AND kind = ?", itemId, kind).Delete(&environmentModel.EnvItem{}).Error
	})
}

// saveEnabledItemAndFiles 保存启用资源和同步文件清单。
// 职责：在同一事务中更新 EnvItem 状态并替换该资源的同步文件记录。
// 使用：EnableMod、EnableBlueprint 和首次纳管流程调用。
// 边界：数据库提交失败时返回错误；调用方已完成的文件复制不会在这里回滚。
func (service *EnvironmentManagerService) saveEnabledItemAndFiles(item environmentModel.EnvItem, kind string, targetRoot string, plans []environmentHelper.SyncedFilePlan) error {
	if core.GLOBAL.DB == nil {
		return fmt.Errorf("database is not initialized")
	}
	now := time.Now()
	item.UpdatedAt = now
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}

	return core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&item).Error; err != nil {
			return err
		}
		if err := tx.Where("item_id = ? AND kind = ?", item.ID, kind).Delete(&environmentModel.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		records := make([]environmentModel.EnvSyncedFile, 0, len(plans))
		for _, plan := range plans {
			records = append(records, environmentModel.EnvSyncedFile{
				ItemID:         item.ID,
				Kind:           kind,
				SourcePath:     plan.SourcePath,
				TargetPath:     plan.TargetPath,
				TargetRootPath: targetRoot,
				RelativePath:   plan.RelativePath,
				SHA256:         plan.SHA256,
				FileSize:       plan.FileSize,
				SyncedAt:       now,
			})
		}
		if len(records) > 0 {
			if err := tx.Create(&records).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// disableSyncedItem 禁用已同步资源。
// 职责：根据同步记录安全删除目标文件、清理空目录并更新资源状态。
// 使用：DisableMod 和 DisableBlueprint 调用。
// 边界：无同步记录时只更新状态；hash 不匹配时返回错误并不删除记录。
func (service *EnvironmentManagerService) disableSyncedItem(itemId string, kind string) error {
	records, err := service.loadSyncedFilesByItem(itemId, kind)
	if err != nil {
		return err
	}
	currentRoot := service.currentTargetRootForKind(kind)
	if err := service.validateSyncedItemDisablePlan(itemId, kind, currentRoot, records); err != nil {
		return err
	}
	for _, record := range records {
		if err := environmentHelper.RemoveFileIfHashMatches(record.TargetPath, record.SHA256); err != nil {
			_ = service.markEnvItemState(itemId, kind, environmentHelper.EnvironmentStateConflict)
			return err
		}
		if record.TargetRootPath != "" {
			if err := environmentHelper.RemoveEmptyParents(record.TargetRootPath, filepath.Dir(record.TargetPath)); err != nil {
				return err
			}
		}
	}
	now := time.Now()
	return core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("item_id = ? AND kind = ?", itemId, kind).Delete(&environmentModel.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		update := map[string]interface{}{
			"state":      environmentHelper.EnvironmentStateDisabled,
			"updated_at": now,
		}
		return tx.Model(&environmentModel.EnvItem{}).Where("id = ? AND kind = ?", itemId, kind).Updates(update).Error
	})
}

// validateSyncedItemDisablePlan 预检同步资源禁用计划。
// 职责：在真实删除前完整检查根目录、路径边界和 hash 证据，避免多文件资源删除到一半才发现冲突。
// 使用：disableSyncedItem 在执行 RemoveFileIfHashMatches 前调用。
// 边界：只读文件系统并在冲突时标记 EnvItem.State；不删除文件、不清理同步记录、不提交禁用状态。
func (service *EnvironmentManagerService) validateSyncedItemDisablePlan(itemId string, kind string, currentRoot string, records []environmentModel.EnvSyncedFile) error {
	for _, record := range records {
		rootMatches := envpath.SameRecordedPath(record.TargetRootPath, currentRoot)
		if currentRoot == "" || !rootMatches || !fileops.IsSubPath(currentRoot, record.TargetPath) {
			_ = service.markEnvItemState(itemId, kind, environmentHelper.EnvironmentStateConflict)
			return fmt.Errorf("目标根目录已变化，拒绝按旧路径删除: %s", record.TargetPath)
		}
		if !utils.FileExists(record.TargetPath) {
			continue
		}
		if strings.TrimSpace(record.SHA256) == "" {
			_ = service.markEnvItemState(itemId, kind, environmentHelper.EnvironmentStateConflict)
			return fmt.Errorf("缺少同步 hash，拒绝删除: %s", record.TargetPath)
		}
		currentSHA256, _, err := environmentHelper.HashFile(record.TargetPath)
		if err != nil {
			_ = service.markEnvItemState(itemId, kind, environmentHelper.EnvironmentStateConflict)
			return err
		}
		if currentSHA256 != record.SHA256 {
			_ = service.markEnvItemState(itemId, kind, environmentHelper.EnvironmentStateConflict)
			return fmt.Errorf("目标文件已被修改，拒绝删除: %s", record.TargetPath)
		}
	}
	return nil
}

// markEnvItemState 更新单个资源状态。
// 职责：在安全禁用或状态复核发现异常时写入 EnvItem.State。
// 使用：disableSyncedItem 与 refreshManagedStateWithoutOperation 调用。
// 边界：数据库不可用时返回错误；不清理同步记录。
func (service *EnvironmentManagerService) markEnvItemState(itemID string, kind string, state string) error {
	if core.GLOBAL.DB == nil {
		return fmt.Errorf("database is not initialized")
	}
	return core.GLOBAL.DB.Model(&environmentModel.EnvItem{}).Where("id = ? AND kind = ?", itemID, kind).Updates(map[string]interface{}{
		"state":      state,
		"updated_at": time.Now(),
	}).Error
}
