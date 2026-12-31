package environment

// 文件职责：保存本机模组删除的磁盘证据，并按事务状态恢复原位或清理隔离副本。
// 使用：单项与批量删除及启动恢复共用。
// 边界：只处理有登记的对象，冲突或内容变化时保留原位和隔离副本。

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	em "DysonSphereBox/model/environment"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	// modDeleteOperation 职责：标识库项删除恢复登记；使用：EnvOperation 查询；边界：由专用恢复处理。
	modDeleteOperation = "mod_library_delete"
	// modDeletePrepared 职责：表示业务事务尚未提交；使用：恢复原位；边界：可能还未移动原件。
	modDeletePrepared = "mod_delete_prepared"
	// modDeleteCommitted 职责：表示索引删除已提交；使用：校验隔离副本；边界：尚未开始清理。
	modDeleteCommitted = "mod_delete_committed"
	// modDeletePurging 职责：标记已完成全量校验并开始清理；使用：恢复可能中断的逐项删除；边界：只接受原对象的未变动子集。
	modDeletePurging = "mod_delete_purging"
	// modDeletePrefix 职责：在库根预留隔离副本名称；使用：组装登记路径；边界：名称不授权任何清理。
	modDeletePrefix = ".dsbox.mod-delete-"
)

// modDeleteEvidence 职责：把删除意图绑定到库根、对象名称和完整的树快照；使用：EnvOperation 详情；边界：仅记录库根的直接子项。
type modDeleteEvidence struct {
	// Root 保存登记时的受控库根绝对路径。
	Root string `json:"root"`
	// RootID 保存库根目录的本机身份。
	RootID string `json:"rootId"`
	// Original 保存原库项名称。
	Original string `json:"original"`
	// Token 保存隔离目标的唯一随机后缀。
	Token string `json:"token"`
	// Item 保存删除前实际存在的库索引；空值兼容尚未索引的手动库项。
	Item *modDeleteIndex `json:"item,omitempty"`
	// Entries 保存含根对象在内的相对路径、身份和内容摘要。
	Entries []tree.Entry `json:"entries"`
}

// modDeleteIndex 职责：把目录快照绑定到删除前的索引版本；使用：事务和重启恢复；边界：不把同名索引当作旧记录。
type modDeleteIndex struct {
	// LibraryPath 保存当时的资源库索引路径。
	LibraryPath string `json:"libraryPath"`
	// UpdatedAt 保存当时的索引版本时间。
	UpdatedAt time.Time `json:"updatedAt"`
}

// prepareModLibraryDelete 职责：在移动之前持久化库项与隔离路径的证据；使用：删除服务；边界：只读磁盘和新增登记。
func (service *EnvironmentManagerService) prepareModLibraryDelete(db *gorm.DB, id, root, target string) (em.EnvOperation, modDeleteEvidence, error) {
	var row em.EnvOperation
	var evidence modDeleteEvidence
	if !filepath.IsAbs(root) || !filepath.IsAbs(target) || !paths.Equal(filepath.Dir(target), root) {
		return row, evidence, fmt.Errorf("模组库项路径不在当前库根下：%s", target)
	}
	rootID, err := fileops.FileIdentity(root)
	if err != nil {
		return row, evidence, err
	}
	entries, err := tree.Capture(context.Background(), target)
	if err != nil {
		return row, evidence, err
	}
	item, err := service.modDeleteIndexAt(db, id)
	if err != nil {
		return row, evidence, err
	}
	if item != nil && !paths.Equal(item.LibraryPath, filepath.Base(target)) &&
		!paths.Equal(item.LibraryPath, filepath.Join("plugins", filepath.Base(target))) {
		return row, evidence, fmt.Errorf("模组库路径与原登记不一致，已保留：%s", target)
	}
	evidence = modDeleteEvidence{Root: filepath.Clean(root), RootID: rootID, Original: filepath.Base(target), Token: rand.Text(), Entries: entries, Item: item}
	if err := evidence.checkRoot(root); err != nil {
		return row, evidence, err
	}
	if _, err := os.Lstat(evidence.stage()); !errors.Is(err, fs.ErrNotExist) {
		return row, evidence, fmt.Errorf("模组删除隔离位置已被占用：%s", evidence.stage())
	}
	raw, err := json.Marshal(evidence)
	if err != nil {
		return row, evidence, err
	}
	row = em.EnvOperation{
		Operation: modDeleteOperation, Kind: "mod", ItemID: id, Status: modDeletePrepared,
		Message: "等待完成本机模组删除", DetailJSON: datatypes.JSON(raw),
	}
	err = db.Create(&row).Error
	return row, evidence, err
}

// modDeleteIndexAt 职责：读取指定模组库索引的版本；使用：登记、提交和恢复；边界：没有索引仍可登记纯库文件。
func (service *EnvironmentManagerService) modDeleteIndexAt(db *gorm.DB, id string) (*modDeleteIndex, error) {
	var item modDeleteIndex
	err := db.Model(&em.EnvItem{}).Select("library_path", "updated_at").Where("kind = ? AND id = ?", "mod", id).Take(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// verifyModDeleteIndex 职责：核对事务状态与当前索引一致；使用：移动前和恢复前；边界：发现同一 ID 的新索引时保留文件。
func (service *EnvironmentManagerService) verifyModDeleteIndex(db *gorm.DB, row em.EnvOperation, evidence modDeleteEvidence) error {
	current, err := service.modDeleteIndexAt(db, row.ItemID)
	if err != nil {
		return err
	}
	expected := evidence.Item
	if row.Status != modDeletePrepared {
		expected = nil
		var files int64
		if err := db.Model(&em.EnvSyncedFile{}).Where("kind = ? AND item_id = ?", "mod", row.ItemID).Count(&files).Error; err != nil {
			return err
		}
		if files != 0 {
			return fmt.Errorf("模组删除仍有关联同步证据，已保留隔离副本：%s", row.ItemID)
		}
	}
	if current == nil && expected == nil ||
		current != nil && expected != nil && current.LibraryPath == expected.LibraryPath && current.UpdatedAt.Equal(expected.UpdatedAt) {
		return nil
	}
	return fmt.Errorf("本机模组索引已变化，保留删除恢复证据：%s", row.ItemID)
}

// stage 职责：生成已登记的隔离路径；使用：核验和移动；边界：调用前须校验库根及随机后缀。
func (e modDeleteEvidence) stage() string {
	return filepath.Join(e.Root, modDeletePrefix+e.Token)
}

// checkRoot 职责：验证当前受控库根、对象名及随机后缀；使用：原操作与启动恢复；边界：拒绝根变化、替换对象及越界条目。
func (e modDeleteEvidence) checkRoot(root string) error {
	if !filepath.IsAbs(root) || !filepath.IsAbs(e.Root) || !paths.Equal(root, e.Root) || e.RootID == "" ||
		!filepath.IsLocal(e.Original) || filepath.Base(e.Original) != e.Original || strings.ContainsAny(e.Original, "/\\:") ||
		e.Original == "." || strings.HasPrefix(strings.ToLower(e.Original), modDeletePrefix) ||
		len(e.Token) != 26 || strings.Trim(e.Token, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" ||
		len(e.Entries) == 0 || !tree.Valid(e.Entries) {
		return fmt.Errorf("模组删除证据与当前库根不一致")
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	identity, err := fileops.FileIdentity(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || identity != e.RootID {
		return fmt.Errorf("模组库根已被替换：%s", root)
	}
	return nil
}

// updateModDeleteState 职责：按关联身份和预期状态迁移恢复登记；使用：业务提交与清理开始；边界：任何并发变化均报错。
func (service *EnvironmentManagerService) updateModDeleteState(db *gorm.DB, row em.EnvOperation, next string) error {
	query := db.Where("id = ? AND operation = ? AND kind = ? AND item_id = ? AND status = ?", row.ID, modDeleteOperation, "mod", row.ItemID, row.Status)
	var result *gorm.DB
	if next == "" {
		result = query.Delete(&em.EnvOperation{})
	} else {
		result = query.Model(&em.EnvOperation{}).Update("status", next)
	}
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("模组删除登记已变化：%d", row.ID)
	}
	return nil
}

// settleModLibraryDelete 职责：按照已持久化事务状态恢复原位或继续清理；使用：删除结束及启动恢复；边界：冲突时保留双方并保持可重试登记。
func (service *EnvironmentManagerService) settleModLibraryDelete(db *gorm.DB, row em.EnvOperation, root string) (string, error) {
	var evidence modDeleteEvidence
	if row.Operation != modDeleteOperation || row.Kind != "mod" || row.ItemID == "" {
		return "", fmt.Errorf("无效的模组删除登记：%d", row.ID)
	}
	if err := json.Unmarshal(row.DetailJSON, &evidence); err != nil {
		return "", err
	}
	if err := evidence.checkRoot(root); err != nil {
		return "", err
	}
	if err := service.verifyModDeleteIndex(db, row, evidence); err != nil {
		return "", err
	}
	original, stage := filepath.Join(root, evidence.Original), evidence.stage()
	_, originalErr := os.Lstat(original)
	_, stageErr := os.Lstat(stage)
	if originalErr != nil && !errors.Is(originalErr, fs.ErrNotExist) {
		return "", originalErr
	}
	if stageErr != nil && !errors.Is(stageErr, fs.ErrNotExist) {
		return "", stageErr
	}
	if row.Status == modDeletePurging && errors.Is(stageErr, fs.ErrNotExist) {
		return "", service.updateModDeleteState(db, row, "")
	}
	if originalErr == nil && stageErr == nil {
		return "", fmt.Errorf("模组库原位置已有对象，已保留双方：%s、%s", original, stage)
	}
	if row.Status == modDeletePrepared {
		if stageErr == nil {
			if _, err := evidence.verifyMovedTree(stage, false); err != nil {
				return "", err
			}
			if err := evidence.checkRoot(root); err != nil {
				return "", err
			}
			if err := fileops.MoveNew(stage, original); err != nil {
				return "", err
			}
		} else if id, err := fileops.FileIdentity(original); err == nil && id == evidence.Entries[0].ID {
			// 未提交、无隔离副本且原对象仍在原位。用户编辑不影响撤掉这次删除登记。
			return "", service.updateModDeleteState(db, row, "")
		}
		if _, err := evidence.verifyMovedTree(original, false); err != nil {
			return "", err
		}
		return "", service.updateModDeleteState(db, row, "")
	}
	if row.Status != modDeleteCommitted && row.Status != modDeletePurging {
		return "", fmt.Errorf("无法恢复模组删除状态：%s", row.Status)
	}
	if originalErr == nil {
		return "", fmt.Errorf("已提交删除的原路径重新出现，已保留：%s", original)
	}
	if stageErr != nil {
		return "", fmt.Errorf("已提交删除的隔离副本不可用：%s", stage)
	}
	actual, err := evidence.verifyMovedTree(stage, row.Status == modDeletePurging)
	if err != nil {
		return "", err
	}
	if row.Status == modDeleteCommitted {
		if err := service.updateModDeleteState(db, row, modDeletePurging); err != nil {
			return "", err
		}
		row.Status = modDeletePurging
	}
	if err := evidence.checkRoot(root); err != nil {
		return "", err
	}
	if _, err := os.Lstat(original); !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("库项原路径无法确认空缺，已保留隔离副本：%s", original)
	}
	if err := tree.RemoveVerified(stage, actual); err != nil {
		return "", err
	}
	return stage, service.updateModDeleteState(db, row, "")
}

// verifyMovedTree 职责：按本次删除证据核对隔离或还原后的文件树；使用：库根和登记已校验后；边界：只兼容同卷移动带来的根创建时间变化。
func (e modDeleteEvidence) verifyMovedTree(path string, partial bool) ([]tree.Entry, error) {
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

// pendingModDeleteRows 职责：限定专用删除恢复记录；使用：启动恢复与证据保护；边界：不访问其它环境操作。
func (service *EnvironmentManagerService) pendingModDeleteRows(db *gorm.DB) *gorm.DB {
	return db.Model(&em.EnvOperation{}).Where("operation = ? AND kind = ? AND status IN ?", modDeleteOperation, "mod",
		[]string{modDeletePrepared, modDeleteCommitted, modDeletePurging})
}

// recoverModLibraryDeletes 职责：处理启动时仍待确认的删除登记；使用：环境恢复入口；边界：锁忙时留给下一次恢复，不触摸其它类型记录。
func (service *EnvironmentManagerService) recoverModLibraryDeletes(db *gorm.DB, summary *EnvironmentRecoverySummary) error {
	var count int64
	if err := service.pendingModDeleteRows(db).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return nil
	}
	release, err := service.acquireModWrite()
	if err != nil {
		summary.PendingOperations += int(count)
		return err
	}
	defer release()
	var rows []em.EnvOperation
	if err := service.pendingModDeleteRows(db).Order("id").Find(&rows).Error; err != nil {
		return err
	}
	summary.PendingOperations += len(rows)
	root, err := (environmentHelper.Resolver{}).LibraryRoot("plugins")
	if err != nil {
		return err
	}
	var failures []error
	for _, row := range rows {
		path, err := service.settleModLibraryDelete(db, row, root)
		if path != "" {
			summary.RemovedPaths = append(summary.RemovedPaths, path)
		}
		if err != nil {
			err = fmt.Errorf("模组删除恢复 %d：%w", row.ID, err)
			summary.FailedOperations++
			summary.FailedPaths = append(summary.FailedPaths, err.Error())
			failures = append(failures, err)
			continue
		}
		summary.RecoveredOperations++
	}
	return errors.Join(failures...)
}
