package environment

// 文件职责：在既有模组操作锁内衔接文件计划与环境数据库的原子提交。
// 使用：环境管理服务的启用、禁用、市场原地更新和删除入口。
// 边界：删除时保留外部改动，普通禁用及来源恢复仍严格校验，不涉及蓝图或其他资源。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DysonSphereBox/core"
	eh "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	em "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// applyModPlan 职责：同步库项并保存完整的新证据。使用：启用或持锁更新同一个库项。边界：确认失败不改动原文件，数据库写入失败逆序恢复。
// 逻辑流：核对来源及差异，确认并备份，提交游戏文件，原子替换同步记录和备份状态。
func (service *EnvironmentManagerService) applyModPlan(item eh.ModResource, layout eh.BepInExModSyncPlan) error {
	filesBefore, err := service.loadSyncedFilesByItem(item.ID, "mod")
	if err != nil {
		return err
	}
	if err := service.verifyLocalSyncRoot(layout.BepInExRoot, filesBefore); err != nil {
		return err
	}
	if err := service.checkLegacyModRecovery(); err != nil {
		return err
	}
	plan, err := modownership.NewPlan(core.GLOBAL.DB, layout.BepInExRoot)
	if err != nil {
		return fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
	}
	files, err := plan.EnableLocal(item, layout)
	if err != nil {
		return err
	}
	owned := make(map[string]bool, len(files))
	for _, file := range files {
		owned[paths.NormalizeForCompare(file.TargetPath)] = true
	}
	for _, entry := range layout.Entries {
		if entry.Tracked && !owned[paths.NormalizeForCompare(entry.TargetPath)] {
			return fmt.Errorf("目标已有同内容的外部文件，无法完整启用与禁用该模组；请先备份并移走：%s", entry.TargetPath)
		}
	}
	return plan.Execute(context.Background(), func(tx *gorm.DB) error {
		record := modProjection(item).record(eh.EnvironmentStateEnabled, "library")
		// 首次纳管项的来源记录决定重新启用时是否要保留实际游戏目录结构。
		updated := tx.Model(&em.EnvItem{}).Where("id = ? AND kind = ?", item.ID, "mod").Updates(map[string]interface{}{
			"name": record.Name, "state": record.State, "library_path": record.LibraryPath, "size_bytes": record.SizeBytes,
		})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected == 0 {
			if err := tx.Create(&record).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("item_id = ? AND kind = ?", item.ID, "mod").Delete(&em.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		if len(files) > 0 {
			return tx.CreateInBatches(&files, 100).Error
		}
		return nil
	})
}

// disableOwnedMod 职责：核验所有目标后禁用当前来源并恢复被备份的版本。使用：手动禁用。边界：没有游戏文件或来源备份时可独立更新库项状态。
// 逻辑流：拒绝暂停项，核验本轮会移除及恢复的文件，提交禁用记录，失败撤销文件变更。
func (service *EnvironmentManagerService) disableOwnedMod(id string) error {
	if err := service.checkPendingModDelete(id); err != nil {
		return err
	}
	files, err := service.loadSyncedFilesByItem(id, "mod")
	if err != nil {
		return err
	}
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return err
	}
	paused, active := status.LocalState(id)
	item, library, err := service.resolveRegisteredModMirror(id)
	if errors.Is(err, gorm.ErrRecordNotFound) && len(files) == 0 && !active && !paused {
		relative, scanErr := service.modLibraryPathByID(id)
		if scanErr != nil {
			return scanErr
		}
		library, err = (eh.Resolver{}).ResolveLibraryPath("mod", relative)
	}
	if err != nil {
		return err
	}
	if len(files) == 0 && !active && !paused {
		if err := service.checkModLibraryEvidence(status, id, library); err != nil {
			return err
		}
		return service.markEnvItemState(id, "mod", eh.EnvironmentStateDisabled)
	}
	root, err := modownership.CurrentRoot()
	if err != nil {
		if paused {
			return fmt.Errorf("本机模组正在备份中，请先恢复原游戏目录及本机来源：%w", err)
		}
		return err
	}
	if err := service.verifyLocalSyncRoot(root, files); err != nil {
		return err
	}
	if err := service.verifyLocalMirrorFiles(library, root, files); err != nil {
		return err
	}
	if err := service.checkModFramework(root); err != nil {
		return err
	}
	if err := service.checkLegacyModRecovery(); err != nil {
		return err
	}
	p, err := modownership.NewPlan(core.GLOBAL.DB, root)
	if err != nil {
		return fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
	}
	if err := p.GuardLocal(id); err != nil {
		return err
	}
	if err := p.DisableLocal(id); err != nil {
		return err
	}
	return service.commitModExit(item, p)
}

// commitModExit 职责：执行已验证的文件变更，原子释放同步关系并复位本机状态。
// 使用：已核对镜像登记的禁用流程。边界：仅在提交后回收本轮移除文件留下的空目录，失败由来源计划撤销。
// 逻辑流：复核计划并执行 => 清理同步记录和状态 => 提交成功后清理空目录。
func (service *EnvironmentManagerService) commitModExit(item em.EnvItem, p *modownership.Plan) error {
	return p.Execute(context.Background(), func(tx *gorm.DB) error {
		if err := tx.Where("item_id = ? AND kind = ?", item.ID, "mod").Delete(&em.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		result := tx.Model(&em.EnvItem{}).Where("id = ? AND kind = ? AND library_path = ?", item.ID, "mod", item.LibraryPath).
			Updates(map[string]interface{}{"state": eh.EnvironmentStateDisabled, "updated_at": time.Now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("禁用期间模组库登记已变化，已撤回本次操作")
		}
		return p.VerifyLocalExitCopies(item.ID)
	})
}

// prepareModDelete 职责：核对来源证据，生成删除库项时的游戏侧变更计划。
// 使用：单项和批量删除；边界：仅库内的资源可独立删除，涉及游戏文件的项目必须核对原根并保护待恢复的记录。
func (service *EnvironmentManagerService) prepareModDelete(id, libraryPath string) (*modownership.Plan, int, error) {
	if err := service.checkPendingModDelete(id); err != nil {
		return nil, 0, err
	}
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return nil, 0, err
	}
	paused, active := status.LocalState(id)
	if paused {
		return nil, 0, fmt.Errorf("本机模组正在备份中，请先卸载对应市场版本再删除")
	}
	files, err := service.loadSyncedFilesByItem(id, "mod")
	if err != nil {
		return nil, 0, err
	}
	if !active && len(files) == 0 {
		return nil, 0, service.checkModLibraryEvidence(status, id, libraryPath)
	}
	root, err := modownership.CurrentRoot()
	if err != nil {
		return nil, 0, err
	}
	if err := service.verifyLocalSyncRoot(root, files); err != nil {
		return nil, 0, err
	}
	if err := service.checkModFramework(root); err != nil {
		return nil, 0, err
	}
	if err := service.checkLegacyModRecovery(); err != nil {
		return nil, 0, err
	}
	p, err := modownership.NewPlan(core.GLOBAL.DB, root)
	if err != nil {
		return nil, 0, err
	}
	preserved, err := p.DeleteLocal(id)
	return p, preserved, err
}

// verifyLocalSyncRoot 职责：阻止切换游戏根后无意清掉旧同步记录；使用：禁用和删除前；边界：历史 plugins 根按现有兼容规则核对。
func (service *EnvironmentManagerService) verifyLocalSyncRoot(root string, files []em.EnvSyncedFile) error {
	for _, file := range files {
		if !envpath.MatchesSyncTarget(file, root) {
			return fmt.Errorf("当前游戏目录与模组同步记录不一致（%s），请切回原目录，或在环境管理中解除同步记录以保留旧目录文件", file.RelativePath)
		}
	}
	return nil
}

// protectModEvidence 职责：阻止冲突处理或解除同步破坏尚在使用的备份。使用：手动解除、镜像回写和游戏侧恢复。边界：暂停和已切换两种状态都不能脱离原归属。
func (service *EnvironmentManagerService) protectModEvidence(id string) error {
	if err := service.checkPendingModDelete(id); err != nil {
		return err
	}
	if err := service.checkModEvidenceRoots(id); err != nil {
		return err
	}
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return err
	}
	if paused, active := status.LocalState(id); paused || active {
		return fmt.Errorf("该模组存在来源切换备份，请先安全退出当前来源")
	}
	if err := status.CheckLocalEvidence(core.GLOBAL.DB, id); err != nil {
		return fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
	}
	return nil
}

// unlinkModSyncRecord 职责：在同一事务释放模组文件登记和启用状态；使用：已保护归属证据的手动解绑；边界：拒绝准确指向一级暂存项的登记，允许缺失镜像和孤立记录解绑。
func (service *EnvironmentManagerService) unlinkModSyncRecord(id string) (EnvironmentOperationResult, error) {
	err := core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		var item em.EnvItem
		if err := tx.Select("library_path").Where("id = ? AND kind = ?", id, "mod").Find(&item).Error; err != nil {
			return err
		}
		name := strings.ReplaceAll(strings.TrimSpace(item.LibraryPath), "\\", "/")
		if prefix, relative, _ := strings.Cut(name, "/"); strings.EqualFold(prefix, "plugins") {
			name = relative
		}
		if eh.IsModStagingName(name) && eh.ModLibraryItemID(name) == id {
			return fmt.Errorf("模组暂存路径不能解除同步记录，已保留原登记")
		}
		if err := tx.Where("item_id = ? AND kind = ?", id, "mod").Delete(&em.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		return tx.Model(&em.EnvItem{}).Where("id = ? AND kind = ?", id, "mod").
			Updates(map[string]interface{}{"state": eh.EnvironmentStateDisabled, "updated_at": time.Now()}).Error
	})
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return service.loadConflictOperationResult(id, "mod", "同步记录已解除")
}

// repairMod 职责：按用户明确确认的方向覆盖并更新同步证据。使用：环境冲突修复。边界：配置及外部归属不可回写。
func (service *EnvironmentManagerService) repairMod(id string, restoreGame bool) (EnvironmentOperationResult, error) {
	var empty EnvironmentOperationResult
	if err := service.checkPendingModDelete(id); err != nil {
		return empty, err
	}
	rows, err := service.loadSyncedFilesByItem(id, "mod")
	if err != nil {
		return empty, err
	}
	if len(rows) == 0 {
		return empty, fmt.Errorf("未找到模组同步记录，请先核对资源库与游戏目录")
	}
	item, library, err := service.resolveRegisteredModMirror(id)
	if err != nil {
		return empty, err
	}
	root, err := modownership.CurrentRoot()
	if err != nil {
		return empty, err
	}
	if err := service.checkModFramework(root); err != nil {
		return empty, err
	}
	if err := service.verifyLocalSyncRoot(root, rows); err != nil {
		return empty, err
	}
	if err := service.verifyLocalMirrorFiles(library, root, rows); err != nil {
		return empty, err
	}
	if restoreGame {
		if _, err := os.Lstat(library); os.IsNotExist(err) {
			return empty, fmt.Errorf("客户端模组镜像已丢失，可从原游戏目录恢复客户端镜像")
		} else if err != nil {
			return empty, err
		}
	}
	if err := service.checkLegacyModRecovery(); err != nil {
		return empty, err
	}
	p, err := modownership.NewPlan(core.GLOBAL.DB, root)
	if err != nil {
		return empty, fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
	}
	var missing int
	if err := p.RepairLocalAndReportMissing(library, rows, restoreGame, func(tx *gorm.DB, skipped int) error {
		missing = skipped
		state := eh.EnvironmentStateEnabled
		if missing > 0 {
			state = eh.EnvironmentStateMissing
		}
		result := tx.Model(&em.EnvItem{}).Where("id = ? AND kind = ? AND library_path = ?", id, "mod", item.LibraryPath).
			Updates(map[string]interface{}{"state": state, "updated_at": time.Now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("模组库项状态已变化，已撤回本次修复")
		}
		return nil
	}); err != nil {
		return empty, err
	}
	message := "客户端镜像已用游戏侧更新"
	if restoreGame {
		message = "游戏侧已用客户端镜像恢复"
	} else if missing > 0 {
		message = fmt.Sprintf("已回写仍可读取的游戏文件，另有 %d 个游戏侧文件缺失，已保留同步记录", missing)
	}
	return service.loadConflictOperationResult(id, "mod", message)
}

// resolveRegisteredModMirror 职责：从原登记定位镜像，即使镜像已消失；使用：禁用和同步修复；边界：库根、一级库路径和库项编号必须相符。
func (service *EnvironmentManagerService) resolveRegisteredModMirror(id string) (em.EnvItem, string, error) {
	var item em.EnvItem
	if err := core.GLOBAL.DB.Where("id = ? AND kind = ?", id, "mod").Take(&item).Error; err != nil {
		return item, "", fmt.Errorf("无法核对原模组库索引，已保留游戏侧文件：%w", err)
	}
	resolver := eh.Resolver{}
	library, err := resolver.ResolveLibraryPath("mod", item.LibraryPath)
	if err != nil {
		return item, "", err
	}
	root, err := resolver.LibraryRoot("plugins")
	if err != nil {
		return item, "", err
	}
	if !paths.Equal(filepath.Dir(library), root) || eh.ModLibraryItemID(filepath.Base(library)) != id {
		return item, "", fmt.Errorf("模组库索引与原目录不一致，已保留两侧文件")
	}
	return item, library, nil
}

// verifyLocalMirrorFiles 职责：确认每条同步行的源坐标仍在原库项内；使用：已核对游戏根后；边界：允许普通路径缺失，拒绝越界、链接及源目标指向同一路径。
func (service *EnvironmentManagerService) verifyLocalMirrorFiles(library, gameRoot string, rows []em.EnvSyncedFile) error {
	appData := filepath.Dir(filepath.Dir(library))
	for _, row := range rows {
		rel, err := filepath.Rel(gameRoot, row.TargetPath)
		if err != nil {
			return err
		}
		if modownership.IsConfig(rel) {
			continue
		}
		if !filepath.IsAbs(row.SourcePath) || !fileops.IsSubPath(library, row.SourcePath) || paths.Equal(row.SourcePath, row.TargetPath) ||
			paths.Equal(row.SourcePath, library) && !strings.EqualFold(filepath.Ext(library), ".dll") {
			return fmt.Errorf("模组的原始镜像路径已变化，已保留游戏侧文件：%s", row.SourcePath)
		}
		if err := modownership.CheckLibraryFile(appData, row.SourcePath); err != nil {
			return err
		}
	}
	return nil
}
