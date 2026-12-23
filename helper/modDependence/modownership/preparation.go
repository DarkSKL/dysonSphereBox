package modownership

// 文件职责：在写入准备副本前持久登记目录和空文件身份。
// 使用：统一移动协议的准备和重启回收。边界：凭据只绑定本日志的固定槽，不从磁盘现状补认身份。

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"DysonSphereBox/helper/modDependence/fileops"
	em "DysonSphereBox/model/environment"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// 准备凭据的写入边界。职责：限制单次登记的空对象数；使用：预留并写入前；边界：不更新完整文件清单。
const (
	// preparationOperation 标识与主恢复记录独立保存的准备凭据。
	preparationOperation = "mod_source_prepare"
	// preparationBatchSize 限定每次持久化前最多预留的文件组数。
	preparationBatchSize = 32
)

// preparationReceipt 职责：保存本日志排他创建的对象身份；使用：准备和退役回收；边界：坐标由主日志及槽序号派生。
type preparationReceipt struct {
	// StagingID 识别同卷暂存目录。
	StagingID string `json:"stage,omitempty"`
	// BackupDirID 识别独立备份目录。
	BackupDirID string `json:"backupDir,omitempty"`
	// Slots 记录一批预留文件的身份。
	Slots []preparationSlot `json:"slots,omitempty"`
}

// preparationSlot 职责：记录同一目标的准备文件身份；使用：空槽填充和回收；边界：空身份表示未登记。
type preparationSlot struct {
	// Index 定位主日志的目标。
	Index int `json:"index"`
	// NewID 和 BackupID 分别识别新内容暂存及旧内容备份。
	NewID    string `json:"new,omitempty"`
	BackupID string `json:"backup,omitempty"`
}

// preparationKey 职责：将凭据绑定到主记录；使用：插入和精确查询；边界：同时区分日志行和备份编号。
func (j *journal) preparationKey() string {
	return strconv.FormatUint(uint64(j.id), 10) + ":" + j.token
}

// preparationRows 职责：限定可回读或清理的凭据记录；使用：回收和交接；边界：不触及主日志或其他操作。
func (j *journal) preparationRows(db *gorm.DB) *gorm.DB {
	return db.Where("operation = ? AND kind = ? AND item_id = ? AND status = ?", preparationOperation, "mod", j.preparationKey(), preparing)
}

// recordPreparation 职责：提交小批量准备凭据；使用：创建后、填充前；边界：不重写主记录的文件清单。
func (j *journal) recordPreparation(db *gorm.DB, receipt preparationReceipt) error {
	raw, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	return db.Create(&em.EnvOperation{Operation: preparationOperation, Kind: "mod", ItemID: j.preparationKey(),
		Status: preparing, Message: "模组文件准备凭据", DetailJSON: datatypes.JSON(raw)}).Error
}

// createPreparationBackups 职责：排他创建并登记独立备份目录；使用：首次写入前；边界：既有同名目录属于未知占位。
func (j *journal) createPreparationBackups(db *gorm.DB) (string, error) {
	for i, f := range j.Files {
		if f.Before == "" {
			continue
		}
		base, err := ownershipDataRoot()
		if err != nil {
			return "", err
		}
		path, err := j.path(i)
		if err != nil {
			return "", err
		}
		dir := filepath.Dir(path)
		if err := fileops.EnsureSafeDirectory(base, filepath.Dir(dir)); err != nil {
			return "", err
		}
		if err := os.Mkdir(dir, 0700); err != nil {
			return "", err
		}
		id, err := fileops.FileIdentity(dir)
		if err != nil {
			return "", err
		}
		if err := j.recordPreparation(db, preparationReceipt{BackupDirID: id}); err != nil {
			return "", errors.Join(err, removePreparationDirectory(base, dir, id))
		}
		return id, nil
	}
	return "", nil
}

// reservePreparation 职责：给接下来一批副本占用空槽并登记；使用：写入整批以前；边界：遇到占位时仍登记本轮已经创建的空槽。
func (j *journal) reservePreparation(db *gorm.DB, backupDirID string, start, end int) error {
	receipt := preparationReceipt{Slots: make([]preparationSlot, 0, end-start)}
	var reserveErr error
	for i := start; i < end; i++ {
		f := &j.Files[i]
		if f.Before != "" {
			f.BackupID, reserveErr = j.reserveBackup(i, backupDirID)
		}
		if reserveErr == nil && f.After != "" {
			var path string
			path, reserveErr = j.stagedPath(i, ".new")
			if reserveErr == nil {
				f.WrittenID, reserveErr = reservePreparationFile(path, 0644)
			}
		}
		if f.BackupID != "" || f.WrittenID != "" {
			receipt.Slots = append(receipt.Slots, preparationSlot{Index: i, BackupID: f.BackupID, NewID: f.WrittenID})
		}
		if reserveErr != nil {
			break
		}
	}
	if len(receipt.Slots) != 0 {
		return errors.Join(reserveErr, j.recordPreparation(db, receipt))
	}
	return reserveErr
}

// reserveBackup 职责：在已登记的独立备份目录内预留空槽；使用：批量准备；边界：父目录不匹配时不创建文件。
func (j *journal) reserveBackup(i int, backupDirID string) (string, error) {
	path, err := j.path(i)
	if err != nil {
		return "", err
	}
	if err := checkPreparationIdentity(filepath.Dir(path), backupDirID); err != nil {
		return "", err
	}
	return reservePreparationFile(path, 0600)
}

// reservePreparationFile 职责：排他创建普通空槽并捕获身份；使用：准备凭据登记；边界：不写入业务字节。
func reservePreparationFile(path string, mode os.FileMode) (string, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, mode)
	if err != nil {
		return "", err
	}
	id, err := journalFileIdentity(file, path)
	return id, errors.Join(err, file.Close())
}

// finishPreparation 职责：原子交接准备凭据和可回滚日志；使用：完整复制后、实际发布前；边界：失败时不允许发布文件。
func (j *journal) finishPreparation(db *gorm.DB) error {
	j.PreparingCopies = false
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := j.update(tx, pending, true); err != nil {
			return err
		}
		return j.preparationRows(tx).Delete(&em.EnvOperation{}).Error
	})
	if err != nil {
		j.PreparingCopies = true
		return err
	}
	j.status = pending
	return nil
}

// readPreparation 职责：收拢主日志绑定的准备身份；使用：回收之前；边界：重复记录或越出计划的槽阻止清理。
func (j *journal) readPreparation(db *gorm.DB) (preparationReceipt, error) {
	var rows []em.EnvOperation
	if err := j.preparationRows(db).Find(&rows).Error; err != nil {
		return preparationReceipt{}, err
	}
	evidence := preparationReceipt{Slots: make([]preparationSlot, len(j.Files))}
	for _, row := range rows {
		var receipt preparationReceipt
		if err := json.Unmarshal(row.DetailJSON, &receipt); err != nil {
			return preparationReceipt{}, err
		}
		if receipt.StagingID != "" {
			if evidence.StagingID != "" || j.StagingID != "" && j.StagingID != receipt.StagingID {
				return preparationReceipt{}, fmt.Errorf("模组准备暂存目录身份不一致")
			}
			evidence.StagingID = receipt.StagingID
		}
		if receipt.BackupDirID != "" {
			if evidence.BackupDirID != "" {
				return preparationReceipt{}, fmt.Errorf("模组准备备份目录身份重复")
			}
			evidence.BackupDirID = receipt.BackupDirID
		}
		for _, slot := range receipt.Slots {
			if slot.Index < 0 || slot.Index >= len(j.Files) {
				return preparationReceipt{}, fmt.Errorf("模组准备槽超出日志范围")
			}
			f, known := j.Files[slot.Index], evidence.Slots[slot.Index]
			if known.BackupID != "" || known.NewID != "" || slot.BackupID == "" && slot.NewID == "" ||
				slot.BackupID != "" && f.Before == "" || slot.NewID != "" && f.After == "" {
				return preparationReceipt{}, fmt.Errorf("模组准备槽身份无效或重复：%d", slot.Index)
			}
			evidence.Slots[slot.Index] = slot
		}
	}
	if evidence.StagingID == "" {
		evidence.StagingID = j.StagingID
	}
	for i, f := range j.Files {
		// 进程内回滚也可能已把排他创建时捕获的身份并入主记录。
		slot := &evidence.Slots[i]
		if slot.BackupID == "" {
			slot.BackupID = f.BackupID
		}
		if slot.NewID == "" {
			slot.NewID = f.WrittenID
		}
	}
	return evidence, nil
}

// checkPreparationIdentity 职责：核对从未正式发布的对象身份；使用：准备目录与文件；边界：缺少身份或对象更换时保留原状。
func checkPreparationIdentity(path, expected string) error {
	actual, err := fileops.FileIdentity(path)
	if err != nil {
		return err
	}
	if expected == "" || actual != expected {
		return fmt.Errorf("模组准备对象身份缺失或已变化，已保留：%s", path)
	}
	return nil
}
