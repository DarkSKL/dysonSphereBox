package modownership

// 文件职责：恢复未提交文件事务并回收已经退役的备份。
// 使用：旧远端安装兼容层先还原自己的清单，再执行本包恢复。
// 边界：稳定安装记录只影响旧远端日志的恢复顺序；仍持有的来源备份由来源退出处理。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	installstate "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/modDependence/engine/paths"
	system "DysonSphereBox/helper/system"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// RollbackLegacy 职责：撤销指定包仍未提交的旧远端来源切换。使用：兼容层完成旧安装器的文件和清单恢复之后调用。边界：跳过新日志、本机操作和已持有备份。
func RollbackLegacy(db *gorm.DB, key string) error {
	return recoverMatching(db, func(j *journal) bool {
		return j.status != retired && (j.Root == "" || j.Version == 0 && j.Active == remote && j.PackageKey == key)
	}, true)
}

// Recover 职责：按操作的逆序撤销未提交游戏内容并回收已退役的证据。使用：启动时在旧安装会话恢复之后调用。边界：旧会话仍待清理时保留其备份，新日志独立恢复。
func Recover(db *gorm.DB) error {
	return recoverMatching(db, func(*journal) bool { return true }, false)
}

// RecoverForRoot 职责：在原游戏根内重试模组文件恢复；使用：调用方已持有模组写锁、即将开始游戏写操作；边界：跨根及依赖旧安装清单的远端日志由对应恢复入口处理。
func RecoverForRoot(db *gorm.DB, root string) error {
	if err := CheckRoot(root); err != nil {
		return err
	}
	return recoverMatching(db, func(j *journal) bool {
		return paths.Equal(j.Root, root) && !(j.status == pending && j.Version == 0 && j.Active == remote)
	}, false)
}

// recoverMatching 职责：逐条执行选定的恢复并汇总异常；使用：启动、兼容回滚与重试；边界：较新的未解决写入只拦截可能交叉的较旧写入。
// 逻辑流：读取证据 => 按日志逆序处理 => 保留失败记录作为后续屏障 => 汇总编号和失败原因。
func recoverMatching(db *gorm.DB, selected func(*journal) bool, legacyExplicit bool) error {
	if db == nil {
		return errors.New("模组数据库尚未就绪")
	}
	js, err := readJournals(db, retired, preparing, pending)
	if err != nil {
		return err
	}
	var failures []error
	var unresolved []*journal
	for _, j := range js {
		if !selected(j) {
			if j.status == pending {
				unresolved = append(unresolved, j)
			}
			continue
		}
		if err := j.recoverOne(db, unresolved, legacyExplicit); err != nil {
			if j.status == retired {
				j.reportRetiredCleanup(err)
				continue
			}
			if j.problem == nil {
				err = fmt.Errorf("模组恢复记录 %d：%w", j.id, err)
			}
			failures = append(failures, err)
			if j.status == pending {
				unresolved = append(unresolved, j)
			}
		}
	}
	return errors.Join(failures...)
}

// reportRetiredCleanup 职责：记录已释放证据的回收失败；使用：提交和恢复；边界：保留日志重试，回收失败不阻塞已恢复的文件操作。
func (j *journal) reportRetiredCleanup(err error) {
	if err != nil {
		system.RecordFailure("system", "recovery", "modRetiredEvidence", "回收已退役的模组备份", err, map[string]interface{}{"journalID": j.id})
	}
}

// recoverOne 职责：检查记录状态和逆序依赖后恢复单条；使用：逐条恢复循环；边界：存在交叉时先解决更新的记录。
func (j *journal) recoverOne(db *gorm.DB, unresolved []*journal, legacyExplicit bool) error {
	if j.problem != nil {
		return j.blocked()
	}
	if j.status == pending {
		for _, newer := range unresolved {
			if j.overlaps(newer) {
				return fmt.Errorf("与较新的模组恢复记录 %d 范围交叉，请先解决该记录", newer.id)
			}
		}
		if j.Version == 0 && j.Active == remote && !legacyExplicit {
			if err := j.checkLegacyRecovery(db); err != nil {
				return err
			}
		}
	}
	return j.undo(db)
}

// checkLegacyRecovery 职责：判断缺少显式兼容回滚的旧来源是否已可恢复。使用：旧会话迁移后的启动扫描。边界：有未完成清单或目标仍由稳定市场记录占用时保留证据。
func (j *journal) checkLegacyRecovery(db *gorm.DB) error {
	var pack im.ModInstalledPackage
	err := db.Select("install_state").Where("package_key = ?", j.PackageKey).Take(&pack).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch pack.InstallState {
	case "", string(installstate.StateInstalled):
		// 旧版可能先恢复稳定主包，再处理本机来源；此时只恢复未被市场清单占用的旧本机位置。
		var targets []string
		if err := db.Model(&im.ModInstalledFile{}).Pluck("target_path", &targets).Error; err != nil {
			return err
		}
		claimed := make(map[string]bool, len(targets))
		for _, target := range targets {
			claimed[paths.NormalizeForCompare(target)] = true
		}
		for _, f := range j.Files {
			if f.After != "" || claimed[paths.NormalizeForCompare(filepath.Join(j.Root, f.Path))] {
				return fmt.Errorf("旧来源备份与稳定安装记录重叠，请完成兼容恢复：%s", j.PackageKey)
			}
		}
		return nil
	case string(installstate.StateFailed):
		return nil
	default:
		return fmt.Errorf("旧来源备份仍需完成兼容恢复：%s", j.PackageKey)
	}
}

// discard 职责：回收暂存和本日志已释放的备份。使用：回滚完成或业务事务提交之后。边界：只删除本日志拥有的固定文件名，共用备份目录仅为空时移除。
func (j *journal) discard(db *gorm.DB) error {
	if j.id == 0 {
		return nil
	}
	current, err := j.persisted(db)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if current.status != retired && current.status != preparing {
		return fmt.Errorf("模组恢复记录 %d 仍持有证据，已保留备份", j.id)
	}
	if current.status == preparing {
		// 准备阶段未移动游戏目标。先解除写入屏障，再尝试回收可证明属于本轮的副本。
		if j.status == preparing && paths.Equal(current.storageRoot(), j.storageRoot()) &&
			(current.StagingID == "" || current.StagingID == j.StagingID) {
			current.StagingID = j.StagingID
			for i, f := range current.Files {
				if i < len(j.Files) && f.Path == j.Files[i].Path && f.Before == j.Files[i].Before && f.After == j.Files[i].After {
					current.Files[i].WrittenID = j.Files[i].WrittenID
					current.Files[i].BackupID = j.Files[i].BackupID
				}
			}
		}
		if err := current.update(db, retired, true); err != nil {
			return err
		}
		current.status = retired
		j.status = retired
	}
	return current.discardReleased(db)
}

// discardReleased 职责：回收持久状态确认已释放的临时文件；使用：discard 核对 SQLite 后调用；边界：共同备份槽位须保留到最后一个持有者退出。
func (j *journal) discardReleased(db *gorm.DB) error {
	protected, err := j.protectedBackupSlots(db)
	if err != nil {
		return err
	}
	if j.PreparingCopies {
		if err := j.discardPreparation(db, protected); err != nil {
			return err
		}
		return db.Transaction(func(tx *gorm.DB) error {
			if err := j.preparationRows(tx).Delete(&em.EnvOperation{}).Error; err != nil {
				return err
			}
			return j.deleteReleased(tx)
		})
	}
	if j.isBatch() {
		if err := j.discardStaging(); err != nil {
			return err
		}
	}
	var dir string
	for i, f := range j.Files {
		if f.Before == "" || protected[j.backupIndex(i)] {
			continue
		}
		path, err := j.path(i)
		if err != nil {
			return err
		}
		digest, err := Digest(path)
		if err != nil {
			return err
		}
		if digest != "" {
			if !strings.EqualFold(digest, f.Before) || j.Version == moveJournal && f.BackupID == "" {
				return fmt.Errorf("模组备份内容或身份无法核对，已保留，请核对后将异常副本移到安全位置再重试：%s", path)
			}
			if f.BackupID != "" {
				if err := checkPublication(path, f.BackupID); err != nil {
					return err
				}
			}
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		dir = filepath.Dir(path)
	}
	if dir != "" {
		items, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if len(items) == 0 {
			if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return j.deleteReleased(db)
}

// deleteReleased 职责：删除持久状态已释放的主日志；使用：文件回收完成后；边界：按身份及状态精确删除。
func (j *journal) deleteReleased(db *gorm.DB) error {
	return db.Where("id = ? AND operation = ? AND kind = ? AND item_id = ? AND status = ?",
		j.id, operation, "mod", j.token, j.status).Delete(&em.EnvOperation{}).Error
}

// protectedBackupSlots 职责：检查使用同一备份目录的其它记录；使用：退役垃圾回收；边界：遇到无法核对的同目录记录保留完整证据。
func (j *journal) protectedBackupSlots(db *gorm.DB) (map[int]bool, error) {
	var rows []em.EnvOperation
	if err := db.Where("operation = ? AND kind = ? AND item_id = ? AND id != ?", operation, "mod", j.token, j.id).Find(&rows).Error; err != nil {
		return nil, err
	}
	keep := make(map[int]bool)
	for _, slot := range j.Retained {
		keep[slot-1] = true
	}
	for _, row := range rows {
		other := decodeJournal(row)
		if other.problem != nil {
			return nil, other.blocked()
		}
		if other.Active == "" && (other.status != retired || j.Active == "") {
			return nil, other.blocked()
		}
		if other.status == retired {
			continue
		}
		for i, f := range other.Files {
			if f.Before != "" {
				keep[other.backupIndex(i)] = true
			}
		}
	}
	return keep, nil
}

// discardStaging 职责：删除统一事务暂存区中有登记的文件。使用：准备终止、撤销和提交后清理。边界：不递归删除目录，外部文件保持原状。
func (j *journal) discardStaging() error {
	dir := filepath.Join(j.storageRoot(), ".dsbox-mod-"+j.token)
	if j.StagingID == "" {
		if _, err := os.Lstat(dir); os.IsNotExist(err) {
			return nil
		} else if err != nil {
			return err
		}
		return fmt.Errorf("模组暂存目录缺少身份记录，已保留：%s", dir)
	}
	if j.Mirror != nil {
		if err := j.Mirror.checkRoot(); err != nil {
			return err
		}
	} else if err := CheckRoot(j.Root); err != nil {
		return err
	}
	if _, err := j.stagedPath(0, ".new"); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	for i, f := range j.Files {
		if f.After != "" {
			if err := j.removeStagedFile(i, ".new", f.After, f.WrittenID); err != nil {
				return err
			}
		}
		if f.Before != "" && (f.After == "" || j.Version == moveJournal) {
			if err := j.removeStagedFile(i, ".old", f.Before, f.BeforeID); err != nil {
				return err
			}
		}
		if f.After != "" && (j.Version == moveJournal || f.Before != "") {
			if err := j.removeStagedFile(i, ".undo", f.After, f.WrittenID); err != nil {
				return err
			}
		}
		if j.Version != moveJournal && f.Before != "" && f.After != "" {
			if err := j.removeStagedFile(i, legacyRestoreSuffix, f.Before, f.RestoreID); err != nil {
				return err
			}
		}
	}
	if err := checkPublication(dir, j.StagingID); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// removeStagedFile 职责：回收固定名称的普通暂存文件。使用：已核验目录身份的日志收尾。边界：已发布文件还须匹配已登记对象身份。
func (j *journal) removeStagedFile(i int, suffix, hash, id string) error {
	path, err := j.stagedPath(i, suffix)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf("模组暂存文件缺少身份记录，已保留：%s", path)
	}
	if err := checkFileEvidence(path, hash, id); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
