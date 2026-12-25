package environment

// 文件职责：保存首次纳管的发布凭据并按事务结果回收镜像。
// 使用：首次纳管及环境恢复；边界：保留游戏原件、旧库副本、已变动或归属不明的对象。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	eh "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	em "DysonSphereBox/model/environment"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	// modInitialSyncOperation 职责：标识单包发布凭据；使用：EnvOperation；边界：与外层首次同步操作独立。
	modInitialSyncOperation = "mod_initial_sync_publish"
	// modInitialSyncPrepared 职责：标记未提交的发布；使用：发布前登记；边界：尚未删除任何镜像条目。
	modInitialSyncPrepared = "mod_sync_prepared"
	// modInitialSyncPurging 职责：标记已验证并开始清理；使用：恢复自身再次中断后；边界：只接受原树中未变动的条目。
	modInitialSyncPurging = "mod_sync_purging"
)

// modInitialSyncEvidence 职责：把单包发布绑定到便携库、暂存目录和游戏原件；使用：EnvOperation 详情；边界：只认移动前的对象证据。
type modInitialSyncEvidence struct {
	eh.ModImportPublication
	// LibraryID 保存库根身份，拒绝在换盘或根替换后移动镜像。
	LibraryID string `json:"libraryId"`
	// Original 保存游戏原件的完整对象和内容快照。
	Original []tree.Entry `json:"original"`
}

// prepareModInitialSync 职责：发布前提交单包凭据；使用：首次纳管持有写入许可时；边界：复用旧镜像不进入此路径。
func (service *EnvironmentManagerService) prepareModInitialSync(db *gorm.DB, publication eh.ModImportPublication) (em.EnvOperation, modInitialSyncEvidence, error) {
	evidence := modInitialSyncEvidence{ModImportPublication: publication}
	var row em.EnvOperation
	var err error
	evidence.LibraryID, err = evidence.directoryID(filepath.Dir(evidence.Target))
	if err != nil {
		return row, evidence, err
	}
	evidence.Original, err = tree.Capture(context.Background(), evidence.Source)
	if err != nil {
		return row, evidence, err
	}
	id := eh.ModLibraryItemID(filepath.Base(evidence.Target))
	if err := evidence.checkCoordinates(id); err != nil {
		return row, evidence, err
	}
	if err := evidence.checkGameRoot(); err != nil {
		return row, evidence, err
	}
	if err := evidence.verifyParents(); err != nil {
		return row, evidence, err
	}
	if _, err := evidence.verifyMirror(evidence.Stage, false); err != nil {
		return row, evidence, err
	}
	detail, err := json.Marshal(evidence)
	if err != nil {
		return row, evidence, err
	}
	row = em.EnvOperation{Operation: modInitialSyncOperation, Kind: "mod", ItemID: id, Status: modInitialSyncPrepared,
		Message: "等待首次纳管登记", DetailJSON: datatypes.JSON(detail)}
	err = db.Create(&row).Error
	return row, evidence, err
}

// directoryID 职责：取得坐标上的普通目录身份；使用：登记和恢复前复查；边界：拒绝经过链接的父路径。
func (e modInitialSyncEvidence) directoryID(path string) (string, error) {
	actual, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || !paths.Equal(actual, path) {
		return "", fmt.Errorf("首次纳管目录经过链接或已变化：%s", path)
	}
	return fileops.FileIdentity(path)
}

// checkCoordinates 职责：验证凭据的作用域和原件清单；使用：登记和开始恢复；边界：路径重叠或证据损坏时保留现场。
func (e modInitialSyncEvidence) checkCoordinates(id string) error {
	resolver := eh.Resolver{}
	library, err := resolver.LibraryRoot("plugins")
	if err != nil {
		return err
	}
	temp, err := resolver.LibraryRoot("environment", "import-tmp")
	if err != nil {
		return err
	}
	game := filepath.Dir(e.Source)
	name := filepath.Base(e.Target)
	if !filepath.IsAbs(e.Target) || filepath.Clean(e.Target) != e.Target || !filepath.IsAbs(e.Source) || filepath.Clean(e.Source) != e.Source ||
		!paths.Equal(filepath.Dir(e.Target), library) || !e.ValidStage(temp) ||
		fileops.IsSubPath(game, library) || fileops.IsSubPath(library, game) ||
		fileops.IsSubPath(game, temp) || fileops.IsSubPath(temp, game) || !paths.Equal(filepath.Base(e.Source), name) ||
		eh.ModLibraryItemID(name) != id || e.LibraryID == "" || e.WorkspaceID == "" ||
		len(e.Entries) < 2 || len(e.Entries) != len(e.Original) || !tree.Valid(e.Entries) || !tree.Valid(e.Original) || !e.Entries[0].Dir {
		return fmt.Errorf("首次纳管凭据与当前游戏或资源库路径不一致：%s、%s、%s", e.Source, e.Target, e.Stage)
	}
	for i, entry := range e.Entries {
		original := e.Original[i]
		if original.Relative != entry.Relative || original.Dir != entry.Dir || original.Digest != entry.Digest {
			return fmt.Errorf("首次纳管副本与游戏原件的清单不一致：%s", e.Source)
		}
	}
	return nil
}

// checkGameRoot 职责：约束有镜像可回收时的游戏范围；使用：登记或恢复移动前；边界：切换游戏根时保留副本等用户切回。
func (e modInitialSyncEvidence) checkGameRoot() error {
	if !paths.Equal(filepath.Dir(e.Source), (eh.Resolver{}).ResolveModRoot().Path) {
		return fmt.Errorf("首次纳管的游戏目录不再是当前配置，已保留 %s 和 %s", e.Target, e.Stage)
	}
	return nil
}

// verifyParents 职责：复核本轮两个目录坐标；使用：移动及回收前；边界：不重新创建缺失目录或使用替换对象。
func (e modInitialSyncEvidence) verifyParents() error {
	for path, expected := range map[string]string{filepath.Dir(e.Target): e.LibraryID, filepath.Dir(e.Stage): e.WorkspaceID} {
		actual, err := e.directoryID(path)
		if err != nil {
			return err
		}
		if actual != expected {
			return fmt.Errorf("首次纳管目录已被替换：%s", path)
		}
	}
	return nil
}

// verifyOriginal 职责：确认仍保有登记时的完整游戏原件；使用：登记前与每次回收前；边界：不写游戏目录。
func (e modInitialSyncEvidence) verifyOriginal() error {
	_, err := tree.Verify(context.Background(), e.Source, e.Original, false)
	return err
}

// verifyMirror 职责：按移动前的完整树和身份定位同一副本；使用：提交和回收；边界：仅根目录允许 Windows 同卷移动导致的创建时间差异。
func (e modInitialSyncEvidence) verifyMirror(path string, partial bool) ([]tree.Entry, error) {
	id, err := fileops.FileIdentity(path)
	if err != nil {
		return nil, err
	}
	expected := e.Entries
	if expected[0].ID != id && modownership.SamePublication(expected[0].ID, id) {
		expected = append([]tree.Entry(nil), expected...)
		expected[0].ID = id
	}
	return tree.Verify(context.Background(), path, expected, partial)
}

// changeModInitialSyncState 职责：更新或关闭恰好一条专用凭据；使用：纳管事务与恢复；边界：状态已变化时拒绝继续。
func (service *EnvironmentManagerService) changeModInitialSyncState(db *gorm.DB, row em.EnvOperation, next string) error {
	query := service.pendingModInitialSyncs(db).Where("id = ? AND item_id = ? AND status = ?", row.ID, row.ItemID, row.Status)
	var result *gorm.DB
	if next == "" {
		result = query.Delete(&em.EnvOperation{})
	} else {
		result = query.Update("status", next)
	}
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("首次纳管凭据已变化：%d", row.ID)
	}
	return nil
}

// pendingModInitialSyncs 职责：查询专用发布凭据；使用：访问保护和恢复；边界：普通环境操作状态不会命中。
func (service *EnvironmentManagerService) pendingModInitialSyncs(db *gorm.DB) *gorm.DB {
	return db.Model(&em.EnvOperation{}).Where("operation = ? AND kind = ? AND status IN ?", modInitialSyncOperation, "mod",
		[]string{modInitialSyncPrepared, modInitialSyncPurging})
}

// checkPendingModInitialSync 职责：拦截仍有发布凭据的同名导入；使用：首次纳管和手工入库；边界：允许其他库项继续处理。
func (service *EnvironmentManagerService) checkPendingModInitialSync(db *gorm.DB, id string) error {
	var count int64
	if err := service.pendingModInitialSyncs(db).Where("item_id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("本机模组 %s 的首次纳管尚待恢复，请重新进入资源页重试", id)
	}
	return nil
}

// settleModInitialSync 职责：撤回未提交的镜像；使用：启动恢复和本轮失败后的重试；边界：不会纳管或写入游戏文件。
// 逻辑流：1. 核对凭据与无索引状态 => 2. 复核原件和副本并移回独占暂存 => 3. 登记清理阶段并逐项回收 => 4. 关闭凭据。
func (service *EnvironmentManagerService) settleModInitialSync(db *gorm.DB, row em.EnvOperation) (string, error) {
	var e modInitialSyncEvidence
	if err := json.Unmarshal(row.DetailJSON, &e); err != nil {
		return "", err
	}
	if err := e.checkCoordinates(row.ItemID); err != nil {
		return "", err
	}
	_, targetErr := os.Lstat(e.Target)
	_, stageErr := os.Lstat(e.Stage)
	if targetErr != nil && !os.IsNotExist(targetErr) || stageErr != nil && !os.IsNotExist(stageErr) {
		return "", errors.Join(targetErr, stageErr)
	}
	if targetErr != nil && stageErr != nil {
		// 两处都已空缺，无需游戏原件或暂存父目录来授权文件回收。
		return "", service.closeModInitialSyncRollback(db, row, e)
	}
	if err := e.checkGameRoot(); err != nil {
		return "", err
	}
	if err := service.checkModDeleteAndMarketWrite(db, row.ItemID, 0); err != nil {
		return "", err
	}
	if err := service.checkModLibraryRecovery(row.ItemID, e.Target); err != nil {
		return "", err
	}
	if err := service.checkModOwnershipForRoot(e.Source); err != nil {
		return "", err
	}
	var items, files int64
	if err := db.Model(&em.EnvItem{}).Where("kind = ? AND id = ?", "mod", row.ItemID).Count(&items).Error; err != nil {
		return "", err
	}
	if err := db.Model(&em.EnvSyncedFile{}).Where("kind = ? AND item_id = ?", "mod", row.ItemID).Count(&files).Error; err != nil {
		return "", err
	}
	if items != 0 || files != 0 {
		return "", fmt.Errorf("模组已有其他登记，已保留副本：%s", e.Target)
	}
	if err := e.verifyParents(); err != nil {
		return "", err
	}
	if err := e.verifyOriginal(); err != nil {
		return "", fmt.Errorf("游戏原件缺失或已变化，已保留镜像 %s 及暂存 %s：%w", e.Target, e.Stage, err)
	}
	if targetErr == nil {
		if stageErr == nil || row.Status != modInitialSyncPrepared {
			return "", fmt.Errorf("库路径再次被占用，已保留现有对象：%s、%s", e.Target, e.Stage)
		}
		if _, err := e.verifyMirror(e.Target, false); err != nil {
			return "", err
		}
		if err := e.verifyParents(); err != nil {
			return "", err
		}
		if err := fileops.MoveNew(e.Target, e.Stage); err != nil {
			return "", err
		}
		stageErr = nil
	}
	removed := ""
	if stageErr == nil {
		actual, err := e.verifyMirror(e.Stage, row.Status == modInitialSyncPurging)
		if err != nil {
			return "", fmt.Errorf("暂存副本已保留 %s：%w", e.Stage, err)
		}
		if row.Status == modInitialSyncPrepared {
			if err := service.changeModInitialSyncState(db, row, modInitialSyncPurging); err != nil {
				return "", err
			}
			row.Status = modInitialSyncPurging
		}
		if err := e.verifyOriginal(); err != nil {
			return "", fmt.Errorf("游戏原件已变化，已保留暂存 %s：%w", e.Stage, err)
		}
		if err := e.verifyParents(); err != nil {
			return "", err
		}
		if err := tree.RemoveVerified(e.Stage, actual); err != nil {
			return "", fmt.Errorf("暂存清理中断，已保留剩余内容 %s：%w", e.Stage, err)
		}
		removed = e.Stage
	}
	return removed, service.closeModInitialSyncRollback(db, row, e)
}

// closeModInitialSyncRollback 职责：关闭已收束的凭据并顺手清理空暂存父目录；使用：两处副本均已不再占用目标时。
// 边界：父目录变动或有额外文件时交由通用恢复记录保留路径，且不阻塞同名库项。
func (service *EnvironmentManagerService) closeModInitialSyncRollback(db *gorm.DB, row em.EnvOperation, evidence modInitialSyncEvidence) error {
	if err := service.changeModInitialSyncState(db, row, ""); err != nil {
		return err
	}
	emptyWorkspace := []tree.Entry{{Relative: ".", ID: evidence.WorkspaceID, Dir: true}}
	_ = tree.RemoveVerified(filepath.Dir(evidence.Stage), emptyWorkspace)
	return nil
}

// recoverModInitialSyncs 职责：独立恢复尚未提交的单包发布；使用：已有模组写入许可的恢复窗口；边界：失败凭据仍可重试。
func (service *EnvironmentManagerService) recoverModInitialSyncs(db *gorm.DB, summary *EnvironmentRecoverySummary) error {
	var rows []em.EnvOperation
	if err := service.pendingModInitialSyncs(db).Order("id").Find(&rows).Error; err != nil {
		return err
	}
	summary.PendingOperations += len(rows)
	var failures []error
	for _, row := range rows {
		removed, err := service.settleModInitialSync(db, row)
		if removed != "" {
			summary.RemovedPaths = append(summary.RemovedPaths, removed)
		}
		if err != nil {
			err = fmt.Errorf("首次纳管恢复 %d：%w", row.ID, err)
			summary.FailedOperations++
			summary.FailedPaths = append(summary.FailedPaths, err.Error())
			failures = append(failures, err)
			continue
		}
		summary.RecoveredOperations++
	}
	return errors.Join(failures...)
}
