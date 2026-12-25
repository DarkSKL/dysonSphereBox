package environment

// 文件职责：把社区模组的库发布纳入环境索引与游戏归属事务。
// 使用：社区模组导入会话已持锁且已登记环境操作后。
// 边界：文件暂存、索引发布证据和原件恢复由市场 helper 管理。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"DysonSphereBox/core"
	eh "DysonSphereBox/helper/environment"
	market "DysonSphereBox/helper/market"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	em "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// modImportCommit 职责：固定一次库发布的操作编号、旧项和游戏同步计划；使用：只在当前导入会话中准备和提交；边界：不可跨操作复用。
type modImportCommit struct {
	// operationID、target、replacing 保存审计编号、正式库路径和经索引核验的替换意图。
	operationID uint
	target      string
	replacing   bool
	// publication 持有已暂存的包及磁盘恢复证据。
	publication *market.ModPublication
	// item、previous 保存待登记的新摘要和提交前的旧索引行。
	item     eh.ModResource
	previous em.EnvItem
	// game、synced 保存启用项的同步计划和正式目录对应的同步记录。
	game   *modownership.Plan
	synced []em.EnvSyncedFile
	// unknown 职责：保留 SQLite 暂时无法核对的提交证据；使用：事务返回异常后；边界：此时不写失败状态或回滚磁盘。
	unknown bool
}

// execute 职责：按归属选择仅入库或同步更新，并在事务内提交成功标志；使用：暂存完成后；边界：事务失败时还原库和索引。
func (commit *modImportCommit) execute(ctx context.Context, service *EnvironmentManagerService) (err error) {
	var committed bool
	defer func() {
		if !committed && !commit.unknown && !errors.Is(err, fileops.ErrRollbackFailed) {
			if restoreErr := commit.publication.Finish(false); restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("恢复原社区模组失败：%w", restoreErr))
			}
		}
	}()

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := commit.prepare(service); err != nil {
		return err
	}
	root := ""
	if commit.game != nil {
		root = commit.game.Root
	}
	if err := commit.publication.BindRoot(root); err != nil {
		return err
	}
	var enteredSave bool
	save := func(tx *gorm.DB) error {
		enteredSave = true
		return commit.save(ctx, tx)
	}
	if commit.game != nil {
		err = commit.game.Execute(ctx, save)
	} else {
		err = core.GLOBAL.DB.WithContext(ctx).Transaction(save)
	}
	if err == nil {
		committed = true
	} else if enteredSave {
		// SQLite 返回提交错误后，以事务外可读取的同一提交标记裁定，避免撤销已生效的新版。
		var op em.EnvOperation
		readErr := core.GLOBAL.DB.WithContext(context.Background()).Select("status").
			Where("id = ? AND operation = ? AND kind = ? AND item_id = ?",
				commit.operationID, "import", "mod", "market:"+filepath.Base(commit.target)).Take(&op).Error
		if readErr != nil {
			commit.unknown = true
			return errors.Join(err, fmt.Errorf("无法核对社区模组提交结果，已保留恢复证据：%w", readErr))
		}
		if op.Status == envOperationStatusSuccess {
			committed = true
			return nil
		}
	}
	return err
}

// prepare 职责：从暂存包解析库项，核对旧登记和启用状态；使用：正式发布前；边界：无有效旧记录的包只允许入库。
func (commit *modImportCommit) prepare(service *EnvironmentManagerService) error {
	if err := commit.scanStaged(); err != nil {
		return err
	}
	id := commit.item.ID
	if err := service.checkModItemWrite(id, commit.operationID); err != nil {
		return err
	}
	db := core.GLOBAL.DB
	if err := db.Where("id = ? AND kind = ?", id, "mod").Take(&commit.previous).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	files, err := service.loadSyncedFilesByItem(id, "mod")
	if err != nil {
		return err
	}
	enabled := commit.replacing && commit.previous.State == eh.EnvironmentStateEnabled
	if !enabled {
		if len(files) > 0 || commit.previous.State == eh.EnvironmentStateEnabled {
			return fmt.Errorf("原模组仍有游戏同步记录，请在环境管理中恢复启用状态或解除同步后再更新")
		}
		status, err := modownership.ReadStatus(db)
		if err != nil {
			return err
		}
		if paused, active := status.LocalState(id); paused || active {
			return fmt.Errorf("原模组仍涉及来源切换，已保留原件，请重新进入“资源”页重试恢复")
		}
		if err := service.checkModLibraryEvidence(status, id, commit.target); err != nil {
			return err
		}
	}
	if commit.replacing && commit.previous.ID != "" && !paths.Equal(commit.previous.LibraryPath, commit.item.LibraryPath) {
		return fmt.Errorf("待替换模组的库路径已变化，请重新导入")
	}
	if enabled {
		return commit.planEnabledReplacement(service, files)
	}
	return nil
}

// scanStaged 职责：确认暂存副本符合既有模组扫描规则；使用：读取包摘要之前拒绝链接；边界：正式库项的身份沿用目标目录名。
func (commit *modImportCommit) scanStaged() error {
	staged := commit.publication.StagedPath()
	actual, err := filepath.EvalSymlinks(staged)
	if err != nil {
		return err
	}
	if !paths.Equal(actual, staged) {
		return fmt.Errorf("社区模组暂存目录包含链接")
	}
	items, err := eh.ScanMods(filepath.Dir(staged))
	if err != nil {
		return err
	}
	name := filepath.Base(commit.target)
	for _, item := range items {
		if strings.EqualFold(eh.ModLibraryDirName(item.LibraryPath), name) {
			if !item.Supported {
				return fmt.Errorf("无法确认导入的模组：%s", item.Warning)
			}
			commit.item = item
			return nil
		}
	}
	return fmt.Errorf("未找到指定的模组目录：%s", name)
}

// planEnabledReplacement 职责：基于暂存包计算旧启用项的替换差异；使用：已核验同一库项后；边界：归属计划复核游戏根，同步源登记在最终库目录。
func (commit *modImportCommit) planEnabledReplacement(service *EnvironmentManagerService, oldFiles []em.EnvSyncedFile) error {
	root, err := modownership.CurrentRoot()
	if err != nil {
		return err
	}
	if err := service.verifyLocalSyncRoot(root, oldFiles); err != nil {
		return err
	}
	if err := service.checkModFramework(root); err != nil {
		return err
	}
	name := filepath.Base(commit.target)
	if len(oldFiles) == 0 {
		oldLayout, err := eh.PlanBepInExModSync(commit.target, root, name)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(oldLayout.Entries, func(entry eh.BepInExModSyncEntry) bool { return entry.Tracked }) {
			return fmt.Errorf("原模组已启用，但缺少游戏文件登记，请核对游戏内的旧版文件并解除同步后重试")
		}
	}
	staged := commit.publication.StagedPath()
	layout, err := eh.PlanBepInExModSync(staged, root, name)
	if err != nil {
		return err
	}
	commit.game, err = modownership.NewPlan(core.GLOBAL.DB, root)
	if err != nil {
		return fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
	}
	stagedLibrary, err := filepath.Rel(filepath.Dir(commit.target), staged)
	if err != nil {
		return err
	}
	item := commit.item
	item.LibraryPath = filepath.ToSlash(filepath.Join("plugins", stagedLibrary))
	commit.synced, err = commit.game.EnableLocal(item, layout)
	if err != nil {
		return err
	}
	owned := make(map[string]bool, len(commit.synced))
	for _, file := range commit.synced {
		owned[paths.NormalizeForCompare(file.TargetPath)] = true
	}
	for _, entry := range layout.Entries {
		if entry.Tracked && !owned[paths.NormalizeForCompare(entry.TargetPath)] {
			return fmt.Errorf("目标已有同内容的外部文件，无法完整更新与禁用该模组；请先备份并移走：%s", entry.TargetPath)
		}
	}
	for i := range commit.synced {
		rel, err := filepath.Rel(staged, commit.synced[i].SourcePath)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return fmt.Errorf("社区模组同步源超出暂存目录")
		}
		commit.synced[i].SourcePath = filepath.Join(commit.target, rel)
	}
	return nil
}

// successMessage 职责：描述本次发布的基础成功结果；使用：事务提交和导入回执；边界：详细的另存提示及收尾诊断由调用方追加。
func (commit *modImportCommit) successMessage() string {
	message := "已导入 1 个 Mod"
	if commit.replacing {
		message += "，已原地更新"
	}
	if commit.game != nil {
		message += "，已保持启用状态"
	}
	return message
}

// save 职责：保存库项、发布市场文件并写入成功状态与基础消息；使用：游戏文件已准备就绪后的事务回调；边界：操作状态是跨进程恢复的提交依据。
func (commit *modImportCommit) save(ctx context.Context, tx *gorm.DB) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := commit.saveLibrary(tx); err != nil {
		return err
	}
	if err := commit.publication.Publish(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	result := tx.Model(&em.EnvOperation{}).Where("id = ? AND operation = ? AND kind = ? AND status = ?", commit.operationID, "import", "mod", envOperationStatusRunning).
		UpdateColumns(map[string]interface{}{"status": envOperationStatusSuccess, "message": commit.successMessage()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("社区模组导入记录状态已变化")
	}
	return nil
}

// saveLibrary 职责：保留原状态并写入新库摘要和同步清单；使用：与提交标志同一事务；边界：新库项保持默认状态。
func (commit *modImportCommit) saveLibrary(tx *gorm.DB) error {
	item, previous := commit.item, commit.previous
	if previous.ID == "" {
		record := modProjection(item).record(eh.EnvironmentStateDefault, "import_dir")
		return tx.Create(&record).Error
	}
	fields := map[string]interface{}{"name": item.Name, "library_path": item.LibraryPath, "size_bytes": item.SizeBytes, "updated_at": time.Now()}
	if !commit.replacing {
		// 空库位置可复用旧行，但已核对没有任何游戏同步证据，新副本应处于默认状态。
		fields["state"] = eh.EnvironmentStateDefault
		fields["source_type"] = "import_dir"
		fields["origin_path"] = ""
	}
	result := tx.Model(&em.EnvItem{}).Where("id = ? AND kind = ? AND state = ? AND updated_at = ?", item.ID, "mod", previous.State, previous.UpdatedAt).Updates(fields)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("社区模组更新时，原库项状态已变化")
	}
	if commit.synced == nil {
		return nil
	}
	if err := tx.Where("item_id = ? AND kind = ?", item.ID, "mod").Delete(&em.EnvSyncedFile{}).Error; err != nil {
		return err
	}
	if len(commit.synced) > 0 {
		return tx.CreateInBatches(&commit.synced, 100).Error
	}
	return nil
}
