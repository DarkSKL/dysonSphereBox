package environment

// 文件职责：编排蓝图迁移的预览、确认和失败回滚。
// 使用：移动与重命名入口在写入前重算预览并检查旧证据。
// 边界：分清提交前回滚与提交后旧文件清理失败，不覆盖已有目标。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/environment/blueprintlib"
	envpath "DysonSphereBox/helper/environment/pathops"
	environmentModel "DysonSphereBox/model/environment"
)

// blueprintMigrationCommitEntry 描述确认迁移阶段单个已启用蓝图的提交计划。
// 职责：保存预览条目、旧同步证据、新文件证据和迁移后的资源身份。
// 使用：confirmBlueprintMigrationWithoutOperation 在复制、移动和事务更新之间传递一致上下文。
// 边界：仅用于服务内部编排，不暴露给前端，也不直接执行文件删除。
type blueprintMigrationCommitEntry struct {
	// PreviewEntry 职责：保存重新生成的迁移预览条目；使用：执行路径和失败提示；边界：执行前仍需结合数据库旧证据复核。
	PreviewEntry EnvironmentBlueprintMigrationEntry
	// OldRecord 职责：保存迁移前的同步记录；使用：旧目标 hash 删除和旧记录定位；边界：找不到记录时迁移拒绝继续。
	OldRecord environmentModel.EnvSyncedFile
	// NewPlan 职责：保存复制到新游戏侧目标后的证据；使用：写入新的 EnvSyncedFile；边界：客户端镜像移动前 SourcePath 仍需重定向。
	NewPlan environmentHelper.SyncedFilePlan
	// NewResource 职责：保存客户端镜像迁移后扫描出的蓝图资源；使用：迁移 EnvItem 身份、父节点和展示字段；边界：扫描不到时数据库不提交成功。
	NewResource environmentHelper.BlueprintResource
}

// PreviewBlueprintMigration 预览蓝图移动或重命名对游戏侧已启用文件的影响。
// 职责：生成已启用蓝图的新旧真实路径和潜在冲突清单，供前端在迁移前展示确认。
// 使用：环境页拖拽移动、重命名已启用蓝图或包含已启用蓝图的文件夹前调用。
// 边界：只读扫描和同步记录，不移动、不删除、不写数据库；operation 仅支持 move/rename。
func (service *EnvironmentManagerService) PreviewBlueprintMigration(itemId string, operation string, targetParentId string, targetName string) (EnvironmentBlueprintMigrationPreview, error) {
	resolver := environmentHelper.Resolver{}
	_, resources, err := blueprintlib.Scan()
	if err != nil {
		return EnvironmentBlueprintMigrationPreview{}, err
	}
	tree := blueprintlib.Index(resources)
	selected, ok := tree.Find(itemId)
	if !ok {
		return EnvironmentBlueprintMigrationPreview{}, fmt.Errorf("未找到蓝图资源")
	}
	normalizedOperation := strings.ToLower(strings.TrimSpace(operation))
	preview := EnvironmentBlueprintMigrationPreview{
		ItemID:         itemId,
		Operation:      normalizedOperation,
		TargetParentID: targetParentId,
		TargetName:     targetName,
		Entries:        []EnvironmentBlueprintMigrationEntry{},
	}
	states, err := service.loadItemStates("blueprint")
	if err != nil {
		return EnvironmentBlueprintMigrationPreview{}, err
	}
	newBaseRelativePath, err := tree.MigrationBase(selected, normalizedOperation, targetParentId, targetName)
	if err != nil {
		return EnvironmentBlueprintMigrationPreview{}, err
	}
	affectedResources := tree.EnabledFiles(selected, states)
	if len(affectedResources) == 0 {
		return preview, nil
	}
	blueprintRoot := resolver.ResolveBlueprintRoot()
	if blueprintRoot.Path == "" || blueprintRoot.NeedConfirm {
		return EnvironmentBlueprintMigrationPreview{}, fmt.Errorf("蓝图目录尚未确认")
	}
	for _, blueprintResource := range affectedResources {
		oldRelativePath := filepath.ToSlash(filepath.Clean(blueprintResource.RelativePath))
		newRelativePath := blueprintlib.RemapRelativePath(selected, oldRelativePath, newBaseRelativePath)
		if oldRelativePath == newRelativePath {
			continue
		}
		entry := EnvironmentBlueprintMigrationEntry{
			ItemID:          blueprintResource.ID,
			Name:            blueprintResource.Name,
			OldRelativePath: oldRelativePath,
			NewRelativePath: newRelativePath,
			OldTargetPath:   filepath.Join(blueprintRoot.Path, filepath.FromSlash(oldRelativePath)),
			NewTargetPath:   filepath.Join(blueprintRoot.Path, filepath.FromSlash(newRelativePath)),
		}
		if !envpath.SameTarget(entry.OldTargetPath, entry.NewTargetPath) && envpath.Occupied(entry.NewTargetPath) {
			entry.Conflict = true
			entry.ConflictReason = "目标路径已存在"
			preview.Conflicts++
		}
		preview.Entries = append(preview.Entries, entry)
	}
	preview.EnabledBlueprints = len(preview.Entries)
	preview.RequiresConfirmation = preview.EnabledBlueprints > 0
	return preview, nil
}

// ConfirmBlueprintMigration 执行用户确认后的蓝图迁移。
// 职责：重新生成迁移预览，迁移已启用蓝图的游戏侧文件和同步记录，再移动或重命名客户端镜像。
// 使用：环境页蓝图迁移预览弹窗确认后调用。
// 边界：目标冲突、复制失败、旧目标删除失败都会返回错误；旧目标删除失败时资源进入 conflict，不能伪装成功。
func (service *EnvironmentManagerService) ConfirmBlueprintMigration(request EnvironmentBlueprintMigrationRequest) (EnvironmentOperationResult, error) {
	normalizedOperation := strings.ToLower(strings.TrimSpace(request.Operation))
	return service.runRecordedEnvironmentOperation("migrate", "blueprint", request.ItemID, map[string]interface{}{
		"itemId":         request.ItemID,
		"operation":      normalizedOperation,
		"targetParentId": request.TargetParentID,
		"targetName":     request.TargetName,
	}, func() (EnvironmentOperationResult, error) {
		return service.confirmBlueprintMigrationWithoutOperation(request.ItemID, normalizedOperation, request.TargetParentID, request.TargetName)
	})
}

// confirmBlueprintMigrationWithoutOperation 执行蓝图迁移的文件与数据库提交。
// 职责：按预览条目复制或原地大小写重命名游戏侧文件、移动客户端镜像、刷新同步记录并安全删除旧游戏侧文件。
// 使用：ConfirmBlueprintMigration 登记操作后调用。
// 边界：不创建 operation 记录；任意复制、镜像移动或数据库提交失败会回滚本轮新写入的游戏侧文件与原地重命名，避免遗留孤儿文件；旧文件清理失败时按新 ItemID 标记 conflict。
// 逻辑流：1. 重新生成并校验迁移预览 => 2. 逐项校验旧文件指纹并复制或原地重命名游戏侧目标（记录回滚清单）=> 3. 迁移客户端镜像并绑定新 ItemID => 4. 提交数据库事务（失败则回滚镜像与游戏侧）=> 5. 安全删除旧游戏侧目标（失败按新 ItemID 标冲突）。
func (service *EnvironmentManagerService) confirmBlueprintMigrationWithoutOperation(itemId string, operation string, targetParentId string, targetName string) (EnvironmentOperationResult, error) {
	preview, err := service.PreviewBlueprintMigration(itemId, operation, targetParentId, targetName)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	if preview.Conflicts > 0 {
		return EnvironmentOperationResult{}, fmt.Errorf("迁移目标存在冲突，请处理后重试")
	}
	if len(preview.Entries) == 0 {
		return service.applyBlueprintLibraryMigration(itemId, operation, targetParentId, targetName)
	}
	resolver := environmentHelper.Resolver{}
	libraryRoot, err := resolver.LibraryRoot("blueprints")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	blueprintRoot := resolver.ResolveBlueprintRoot()
	if blueprintRoot.Path == "" || blueprintRoot.NeedConfirm {
		return EnvironmentOperationResult{}, fmt.Errorf("蓝图目录尚未确认")
	}
	commitEntries := make([]blueprintMigrationCommitEntry, 0, len(preview.Entries))
	copiedPlans := make([]environmentHelper.SyncedFilePlan, 0, len(preview.Entries))
	renamedTargets := make([]envpath.RenameStep, 0)
	renamedSegments := make(map[string]struct{})
	rollbackGameTargets := func() {
		for index := len(copiedPlans) - 1; index >= 0; index-- {
			copied := copiedPlans[index]
			_ = environmentHelper.RemoveFileIfHashMatches(copied.TargetPath, copied.SHA256)
			_ = environmentHelper.RemoveEmptyParents(blueprintRoot.Path, filepath.Dir(copied.TargetPath))
		}
		envpath.UndoRenames(renamedTargets)
	}

	for _, entry := range preview.Entries {
		oldRecord, err := service.loadSyncedBlueprintRecord(entry.ItemID, entry.OldTargetPath)
		if err != nil {
			rollbackGameTargets()
			return EnvironmentOperationResult{}, err
		}
		if oldRecord.SHA256 == "" {
			rollbackGameTargets()
			_ = service.markEnvItemState(entry.ItemID, "blueprint", environmentHelper.EnvironmentStateConflict)
			return EnvironmentOperationResult{}, fmt.Errorf("缺少旧同步 hash，拒绝迁移: %s", entry.OldTargetPath)
		}
		oldHash, oldSize, err := environmentHelper.HashFileWhenVisible(entry.OldTargetPath)
		if err != nil {
			rollbackGameTargets()
			if os.IsNotExist(err) {
				_ = service.markEnvItemState(entry.ItemID, "blueprint", environmentHelper.EnvironmentStateMissing)
				return EnvironmentOperationResult{}, fmt.Errorf("旧游戏侧蓝图不存在，已标记为不可用，请复核状态后重新启用或解除同步记录: %s", entry.OldTargetPath)
			}
			_ = service.markEnvItemState(entry.ItemID, "blueprint", environmentHelper.EnvironmentStateConflict)
			return EnvironmentOperationResult{}, fmt.Errorf("读取旧游戏侧蓝图失败，拒绝迁移: %w", err)
		}
		if oldHash != oldRecord.SHA256 {
			rollbackGameTargets()
			_ = service.markEnvItemState(entry.ItemID, "blueprint", environmentHelper.EnvironmentStateConflict)
			return EnvironmentOperationResult{}, fmt.Errorf("旧游戏侧蓝图已被修改，拒绝迁移: %s", entry.OldTargetPath)
		}
		sourcePath := filepath.Join(libraryRoot, filepath.FromSlash(entry.OldRelativePath))
		var plan environmentHelper.SyncedFilePlan
		if envpath.SameTarget(entry.OldTargetPath, entry.NewTargetPath) {
			rollbacks, renameErr := envpath.RenameBlueprintSegments(blueprintRoot.Path, entry.OldRelativePath, entry.NewRelativePath, renamedSegments)
			if renameErr != nil {
				rollbackGameTargets()
				return EnvironmentOperationResult{}, fmt.Errorf("重命名游戏侧蓝图路径失败: %w", renameErr)
			}
			renamedTargets = append(renamedTargets, rollbacks...)
			plan = environmentHelper.SyncedFilePlan{
				SourcePath:   sourcePath,
				TargetPath:   entry.NewTargetPath,
				RelativePath: filepath.ToSlash(filepath.Clean(entry.NewRelativePath)),
				SHA256:       oldHash,
				FileSize:     oldSize,
			}
		} else {
			existedBeforeCopy := envpath.Occupied(entry.NewTargetPath)
			plan, err = environmentHelper.CopySingleFileSafely(sourcePath, entry.NewTargetPath, entry.NewRelativePath)
			if err != nil {
				rollbackGameTargets()
				return EnvironmentOperationResult{}, err
			}
			if !existedBeforeCopy {
				copiedPlans = append(copiedPlans, plan)
			}
		}
		commitEntries = append(commitEntries, blueprintMigrationCommitEntry{
			PreviewEntry: entry,
			OldRecord:    oldRecord,
			NewPlan:      plan,
		})
	}
	migrationResult, err := service.applyBlueprintLibraryMigrationNode(itemId, operation, targetParentId, targetName)
	if err != nil {
		rollbackGameTargets()
		return EnvironmentOperationResult{}, err
	}
	rollbackMigration := func() {
		if migrationResult.Changed {
			_ = envpath.Rename(migrationResult.NewPath, migrationResult.OldPath)
		}
		rollbackGameTargets()
	}
	if err := service.attachBlueprintMigrationNewResources(libraryRoot, commitEntries); err != nil {
		rollbackMigration()
		return EnvironmentOperationResult{}, err
	}
	migratedItemIDs := make(map[string]string, len(commitEntries))
	for _, commitEntry := range commitEntries {
		if commitEntry.NewResource.ID != "" {
			migratedItemIDs[commitEntry.PreviewEntry.ItemID] = commitEntry.NewResource.ID
		}
	}
	if err := service.commitBlueprintMigrationRecords(commitEntries, blueprintRoot.Path); err != nil {
		rollbackMigration()
		return EnvironmentOperationResult{}, err
	}
	for _, commitEntry := range commitEntries {
		entry := commitEntry.PreviewEntry
		if envpath.SameTarget(entry.OldTargetPath, entry.NewTargetPath) {
			continue
		}
		conflictItemID := migratedItemIDs[entry.ItemID]
		if conflictItemID == "" {
			conflictItemID = entry.ItemID
		}
		if err := environmentHelper.RemoveFileIfHashMatches(entry.OldTargetPath, commitEntry.OldRecord.SHA256); err != nil {
			_ = service.markEnvItemState(conflictItemID, "blueprint", environmentHelper.EnvironmentStateConflict)
			return EnvironmentOperationResult{}, fmt.Errorf("迁移已写入新目标，但清理旧目标失败: %w", err)
		}
		if err := environmentHelper.RemoveEmptyParents(blueprintRoot.Path, filepath.Dir(entry.OldTargetPath)); err != nil {
			_ = service.markEnvItemState(conflictItemID, "blueprint", environmentHelper.EnvironmentStateConflict)
			return EnvironmentOperationResult{}, fmt.Errorf("迁移已写入新目标，但清理旧目录失败: %w", err)
		}
	}
	page, err := service.ListBlueprints(migrationResult.RefreshParentID, "")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return EnvironmentOperationResult{Message: "蓝图迁移已完成", BlueprintPage: &page}, nil
}
