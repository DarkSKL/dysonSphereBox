package modownership

// 文件职责：持久化一次文件事务，暂存、发布并复核整个批次。
// 使用：计划确认归属后调用；崩溃恢复通过已登记身份区分本轮文件。
// 边界：整批暂存及摘要核验完成后才发布，旧协议回滚按目标登记新增的恢复副本。

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	em "DysonSphereBox/model/environment"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// create 职责：登记同一物理事务或持久备份归属。使用：初次暂存和业务事务提交。边界：持有记录复用原事务的备份编号。
func (j *journal) create(db *gorm.DB, status string) error {
	if j.token == "" {
		j.token = rand.Text()
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return err
	}
	row := em.EnvOperation{Operation: operation, Kind: "mod", ItemID: j.token, Status: status, Message: "模组文件变更备份", DetailJSON: datatypes.JSON(raw)}
	err = db.Create(&row).Error
	j.id, j.status = row.ID, status
	return err
}

// stagedPath 职责：派生同卷暂存文件名。使用：发布和重启回收。边界：目录名称与文件序号来自日志，绝不使用包内文件名。
func (j *journal) stagedPath(i int, suffix string) (string, error) {
	root := j.storageRoot()
	path := filepath.Join(root, ".dsbox-mod-"+j.token, strconv.Itoa(i)+suffix)
	if err := checkChain(root, path); err != nil {
		return "", err
	}
	if j.StagingID != "" {
		if err := checkPublication(filepath.Dir(path), j.StagingID); err != nil {
			return "", err
		}
	}
	return path, nil
}

// stageWithProgress 职责：形成统一撤销证据后落实所有文件变化。使用：持锁执行计划。边界：发布阶段无需追加单文件记录，回调仅报告完成的文件步骤。
// 逻辑流：登记准备状态 => 核对并备份原内容 => 同卷暂存新内容并登记身份 => 进入待撤销状态 => 顺序发布。
func (j *journal) stageWithProgress(ctx context.Context, db *gorm.DB, report func(FileProgress)) error {
	if err := j.checkWritable(); err != nil {
		return err
	}
	j.Version = moveJournal
	j.PreparingCopies = true
	if err := j.create(db, preparing); err != nil {
		return err
	}
	if err := j.createStaging(db); err != nil {
		return err
	}
	backupDirID, err := j.createPreparationBackups(db)
	if err != nil {
		return err
	}
	progress := newFileProgress(ctx, j.Files, report)
	for i, file := range j.Files {
		if err := domain.Check(ctx); err != nil {
			return err
		}
		if i%preparationBatchSize == 0 {
			if err := j.reservePreparation(db, backupDirID, i, min(i+preparationBatchSize, len(j.Files))); err != nil {
				return err
			}
		}
		if err := j.stageFile(ctx, i); err != nil {
			return err
		}
		if file.Before != "" {
			progress.completed(FileProgressBackup)
		}
		if file.After != "" {
			progress.completed(FileProgressStage)
		}
	}
	if err := domain.Check(ctx); err != nil {
		return err
	}
	if err := j.checkWritable(); err != nil {
		return err
	}
	if err := j.finishPreparation(db); err != nil {
		return err
	}
	for i := range j.Files {
		if err := domain.Check(ctx); err != nil {
			return err
		}
		if err := j.publishFile(i); err != nil {
			return err
		}
		if j.Files[i].After == "" {
			progress.completed(FileProgressRemove)
		} else {
			progress.completed(FileProgressCopy)
		}
	}
	return nil
}

// createStaging 职责：排他创建并登记同卷暂存目录。使用：备份、复制之前。边界：未登记目录身份前不会生成任何暂存文件。
func (j *journal) createStaging(db *gorm.DB) error {
	path, err := j.stagedPath(0, ".new")
	if err != nil {
		return err
	}
	if err := fileops.EnsureSafeDirectory(j.storageRoot(), j.storageRoot()); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	j.StagingID, err = fileops.FileIdentity(dir)
	if err != nil {
		return err
	}
	if j.PreparingCopies {
		if err := j.recordPreparation(db, preparationReceipt{StagingID: j.StagingID}); err != nil {
			return errors.Join(err, removePreparationDirectory(j.storageRoot(), dir, j.StagingID))
		}
	}
	return j.update(db, preparing, true)
}

// checkWritable 职责：复核当前游戏根及进程状态。使用：备份、发布和事务提交边界。边界：修改已切换的目录或游戏运行时立即拒绝。
func (j *journal) checkWritable() error {
	if err := CheckRoot(j.Root); err != nil {
		return err
	}
	if j.Mirror != nil {
		return j.Mirror.checkRoot()
	}
	return CheckGameNotRunning(j.Root)
}

// stageFile 职责：复制并校验现有内容与待发布文件。使用：待撤销状态之前。边界：用独立文件保存备份，失败时游戏目标保持原状。
func (j *journal) stageFile(ctx context.Context, i int) error {
	f := &j.Files[i]
	target := filepath.Join(j.storageRoot(), f.Path)
	rel, err := j.relativeTarget(target)
	if err != nil {
		return err
	}
	if j.configTarget(rel) && f.Before != "" {
		return fmt.Errorf("已有配置不可替换：%s", rel)
	}
	if err := CheckDigest(target, f.Before); err != nil {
		return err
	}
	if f.Before != "" {
		backup, err := j.path(i)
		if err != nil {
			return err
		}
		f.BeforeID, err = fileops.FileIdentity(target)
		if err != nil {
			return err
		}
		f.BackupID, err = j.copyPreparedFile(ctx, target, backup, f.Before, f.BackupID, 0600)
		if err != nil {
			return err
		}
	}
	if f.After == "" {
		return nil
	}
	path, err := j.stagedPath(i, ".new")
	if err != nil {
		return err
	}
	f.WrittenID, err = j.copyPreparedFile(ctx, f.source, path, f.After, f.WrittenID, 0644)
	return err
}

// copyJournalFile 职责：排他创建、刷盘并识别独立副本。使用：新内容暂存和旧内容备份。边界：只登记与创建句柄属于同一对象的路径。
func copyJournalFile(ctx context.Context, src, dst, hash string, mode os.FileMode) (id string, result error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return "", err
	}
	reservation, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_RDWR, mode)
	if err != nil {
		return "", err
	}
	defer func() {
		if result != nil {
			created, originalErr := reservation.Stat()
			current, currentErr := os.Lstat(dst)
			_ = reservation.Close()
			// 正常失败时仅清理仍是刚独占创建的未完成副本。
			if originalErr == nil && currentErr == nil && os.SameFile(created, current) {
				_ = os.Remove(dst)
			}
			return
		}
		_ = reservation.Close()
	}()
	return writeJournalFile(ctx, src, dst, hash, reservation)
}

// copyPreparedFile 职责：向已登记空槽写入副本；使用：准备发布；边界：复核打开句柄和空内容，保留被外部更换或填充的文件。
func (j *journal) copyPreparedFile(ctx context.Context, src, dst, hash, expectedID string, mode os.FileMode) (string, error) {
	if expectedID == "" {
		if j.PreparingCopies {
			return "", fmt.Errorf("模组准备文件尚未登记身份：%s", dst)
		}
		return copyJournalFile(ctx, src, dst, hash, mode)
	}
	reservation, err := os.OpenFile(dst, os.O_RDWR, 0)
	if err != nil {
		return "", err
	}
	defer reservation.Close()
	info, err := reservation.Stat()
	if err != nil {
		return "", err
	}
	id, err := journalFileIdentity(reservation, dst)
	if err != nil {
		return "", err
	}
	if id != expectedID || info.Size() != 0 {
		return "", fmt.Errorf("模组准备文件已变化，已保留：%s", dst)
	}
	return writeJournalFile(ctx, src, dst, hash, reservation)
}

// writeJournalFile 职责：写入已独占创建的文件、校验并刷盘；使用：新建或已登记的暂存槽；边界：通过原句柄写入，不重新创建目标路径。
func writeJournalFile(ctx context.Context, src, dst, hash string, reservation *os.File) (string, error) {
	source, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer source.Close()
	if _, err := io.Copy(reservation, journalReader{ctx, source}); err != nil {
		return "", err
	}
	if _, err := journalFileIdentity(reservation, dst); err != nil {
		return "", err
	}
	if err := CheckDigest(dst, hash); err != nil {
		return "", err
	}
	if err := reservation.Sync(); err != nil {
		return "", err
	}
	return journalFileIdentity(reservation, dst)
}

// journalFileIdentity 职责：核对路径仍引用打开句柄；使用：准备凭据登记和副本校验；边界：替换路径的对象身份不得入库。
func journalFileIdentity(file *os.File, path string) (string, error) {
	created, err := file.Stat()
	if err != nil {
		return "", err
	}
	id, err := fileops.FileIdentity(path)
	if err != nil {
		return "", err
	}
	current, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !created.Mode().IsRegular() || !os.SameFile(created, current) {
		return "", fmt.Errorf("模组暂存文件已被替换：%s", path)
	}
	return id, nil
}

// journalReader 职责：在复制中检查取消；使用：通过排他创建的原句柄写入；边界：取消不发布部分副本。
type journalReader struct {
	ctx context.Context
	io.Reader
}

// Read 职责：逐块响应取消；使用：io.Copy；边界：只读取已打开的来源文件。
func (r journalReader) Read(p []byte) (int, error) {
	if err := domain.Check(r.ctx); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

// publishFile 职责：落实单个已备份的变更。使用：待撤销日志提交之后。边界：删除以同卷移出保留身份，新增以排他方式发布。
func (j *journal) publishFile(i int) error {
	f := j.Files[i]
	root := j.storageRoot()
	target := filepath.Join(root, f.Path)
	if err := j.checkWritable(); err != nil {
		return err
	}
	if _, err := j.relativeTarget(target); err != nil {
		return err
	}
	var staged string
	if f.After != "" {
		var err error
		staged, err = j.stagedPath(i, ".new")
		if err != nil {
			return err
		}
		if err := fileops.EnsureSafeDirectory(root, filepath.Dir(target)); err != nil {
			return err
		}
		if err := checkFileEvidence(staged, f.After, f.WrittenID); err != nil {
			return err
		}
	}
	if f.Before != "" {
		if err := j.verifyBackup(i); err != nil {
			return err
		}
		old, err := j.stagedPath(i, ".old")
		if err != nil {
			return err
		}
		if err := checkFileEvidence(target, f.Before, f.BeforeID); err != nil {
			return err
		}
		if err := fileops.MoveNew(target, old); err != nil {
			return err
		}
		if err := checkFileEvidence(old, f.Before, f.BeforeID); err != nil {
			return err
		}
	}
	if staged == "" {
		return nil
	}
	if f.Before != "" {
		if err := checkFileEvidence(staged, f.After, f.WrittenID); err != nil {
			return err
		}
	}
	return fileops.MoveNew(staged, target)
}

// checkFileEvidence 职责：复核普通文件的内容和对象；使用：提交与清理前；边界：空身份仅用于只有摘要的历史备份。
func checkFileEvidence(path, hash, id string) error {
	if err := CheckDigest(path, hash); err != nil {
		return err
	}
	if id == "" {
		return nil
	}
	return checkPublication(path, id)
}

// verifyBackup 职责：确认独立备份仍可用于恢复暂停来源；使用：移动原件及提交之前；边界：备份缺失或已变更时拒绝提交。
func (j *journal) verifyBackup(i int) error {
	path, err := j.path(i)
	if err != nil {
		return err
	}
	f := j.Files[i]
	return checkFileEvidence(path, f.Before, f.BackupID)
}

// checkPublication 职责：核验磁盘对象身份。使用：正式发布、提交前复查与清理。边界：同内容但不同身份的文件不能当作本轮产物。
func checkPublication(path, expected string) error {
	id, err := fileops.FileIdentity(path)
	if err != nil {
		return err
	}
	if !SamePublication(expected, id) {
		return fmt.Errorf("模组文件身份已变化，已停止操作：%s", path)
	}
	return nil
}

// verifyPublished 职责：核对发布后的内容和身份。使用：业务事务回调前。边界：纯记录操作仅需复核根目录。
func (j *journal) verifyPublished(ctx context.Context) error {
	if len(j.Files) == 0 && j.Mirror == nil {
		return CheckRoot(j.Root)
	}
	if err := j.checkWritable(); err != nil {
		return err
	}
	return j.verifyPublishedFiles(ctx)
}

// verifyPublishedFiles 职责：复核目标、原件和备份；使用：事务内外的提交验证；边界：不查询数据库，不复核回调可以移动的输入来源。
func (j *journal) verifyPublishedFiles(ctx context.Context) error {
	for i, f := range j.Files {
		if err := domain.Check(ctx); err != nil {
			return err
		}
		path := filepath.Join(j.storageRoot(), f.Path)
		if _, err := j.relativeTarget(path); err != nil {
			return err
		}
		if err := CheckDigest(path, f.After); err != nil {
			return err
		}
		if f.After != "" {
			if err := checkPublication(path, f.WrittenID); err != nil {
				return err
			}
		}
		if j.Version == moveJournal && f.Before != "" {
			old, err := j.stagedPath(i, ".old")
			if err != nil {
				return err
			}
			if err := checkFileEvidence(old, f.Before, f.BeforeID); err != nil {
				return err
			}
			if err := j.verifyBackup(i); err != nil {
				return err
			}
		}
	}
	return nil
}

// validJournalChanges 职责：核验持久化文件坐标。使用：日志反序列化后。边界：不读取游戏目录，支持旧版 BepInEx 相对路径。
func validJournalPaths(j *journal) bool {
	if j.Version < moveJournal && (j.Version == mirrorJournal) != (j.Mirror != nil) {
		return false
	}
	if j.Mirror != nil && (j.Active != "" || !filepath.IsAbs(j.Mirror.Root) ||
		!strings.EqualFold(filepath.Base(j.Mirror.Root), "plugins") || !validMirrorPath(filepath.FromSlash(j.Mirror.Entry))) {
		return false
	}
	seen := map[string]bool{}
	for _, f := range j.Files {
		path := filepath.FromSlash(f.Path)
		target := filepath.Join(j.storageRoot(), path)
		var rel string
		var err error
		if j.Mirror == nil {
			rel, err = relativePath(j.Root, target)
		} else {
			rel, err = j.Mirror.relative(target)
		}
		if err != nil || !filepath.IsLocal(path) || !paths.Equal(rel, path) || seen[paths.NormalizeForCompare(path)] {
			return false
		}
		seen[paths.NormalizeForCompare(path)] = true
	}
	return validateTargetTree(seen) == nil
}

// validJournalEvidence 职责：核对文件变更和备份槽位；使用：读取持久化日志；边界：损坏的载荷不参与磁盘变更。
func validJournalEvidence(j *journal) bool {
	if !validJournalOwners(j) {
		return false
	}
	isUnified := j.isBatch()
	if j.PreparingCopies && (j.Version != moveJournal || !isUnified ||
		(j.status != preparing && j.status != retired) || j.Outcome != "") {
		return false
	}
	if j.Version == moveJournal && !isUnified {
		return false
	}
	if j.Outcome != "" && (!isUnified || j.status != retired || j.Outcome != committedOutcome) {
		return false
	}
	if isUnified && j.status == pending && j.StagingID == "" {
		return false
	}
	slots := make(map[int]bool, len(j.Files))
	for i, f := range j.Files {
		if f.Before == "" && f.After == "" || j.configTarget(f.Path) && f.Before != "" || f.BackupSlot < 0 ||
			(j.Version == 0 || isUnified) && f.BackupSlot != 0 {
			return false
		}
		if isUnified && j.status == pending && (f.Before != "" && f.BeforeID == "" || f.After != "" && f.WrittenID == "") {
			return false
		}
		if j.Version == moveJournal && j.status == pending && f.Before != "" && f.BackupID == "" {
			return false
		}
		if f.RestoreID != "" && (!isUnified || j.Version == moveJournal || j.StagingID == "" ||
			f.Before == "" || f.After == "" || (j.status != pending && j.status != retired) || j.Outcome != "") {
			return false
		}
		slot := j.backupIndex(i) + 1
		if slots[slot] {
			return false
		}
		slots[slot] = true
	}
	for _, slot := range j.Retained {
		if !isUnified || j.status != retired || slot <= 0 || slot > len(j.Files) || j.Files[slot-1].Before == "" {
			return false
		}
	}
	return true
}

// validJournalOwners 职责：核对日志是否保有可用的来源身份；使用：持久化载荷校验和跨根归属保护；边界：兼容旧日志的可选身份字段。
func validJournalOwners(j *journal) bool {
	isSource := func(active string) bool { return active == local || active == remote }
	if j.Active != "" && !isSource(j.Active) || j.status == held && j.Active == "" {
		return false
	}
	if j.Version == unifiedJournal && j.Active != "" && (j.LocalID == "" || j.PackageKey == "" || j.ComponentKey == "") {
		return false
	}
	for _, owner := range j.Switches {
		if !isSource(owner.Active) || owner.LocalID == "" || owner.PackageKey == "" || owner.ComponentKey == "" {
			return false
		}
	}
	return true
}

// legacyRestoreSuffix 职责：定位旧覆盖协议的恢复文件；使用：恢复与回收；边界：归属由同一日志的 RestoreID 核对。
const legacyRestoreSuffix = ".restore"

// restoreReplacement 职责：从独立备份恢复旧协议已覆盖的目标。使用：历史统一日志回滚。边界：移动之前先持久化并核验恢复副本。
// 逻辑流：登记或复用旧内容副本 => 排他移出已发布文件 => 排他发布恢复副本。
func (j *journal) restoreReplacement(db *gorm.DB, i int, target, backup string) error {
	undo, err := j.stagedPath(i, ".undo")
	if err != nil {
		return err
	}
	name, err := j.stagedPath(i, legacyRestoreSuffix)
	if err != nil {
		return err
	}
	if err := j.prepareLegacyRestoreSlot(db, i, name, backup); err != nil {
		return err
	}
	f := j.Files[i]
	if err := j.checkWritable(); err != nil {
		return err
	}
	if _, err := j.relativeTarget(target); err != nil {
		return err
	}
	current, err := Digest(target)
	if err != nil {
		return err
	}
	if current != "" {
		if err := checkFileEvidence(target, f.After, f.WrittenID); err != nil {
			return err
		}
		if err := fileops.MoveNew(target, undo); err != nil {
			return err
		}
	}
	if err := checkFileEvidence(undo, f.After, f.WrittenID); err != nil {
		return err
	}
	if err := checkFileEvidence(name, f.Before, f.RestoreID); err != nil {
		return err
	}
	return fileops.MoveNew(name, target)
}

// prepareLegacyRestoreSlot 职责：在移动目标前持久登记恢复副本；使用：旧覆盖协议恢复；边界：未知或变化的固定槽原样保留。
func (j *journal) prepareLegacyRestoreSlot(db *gorm.DB, i int, name, backup string) error {
	f := &j.Files[i]
	if _, err := os.Lstat(name); err == nil {
		if f.RestoreID == "" {
			return fmt.Errorf("模组恢复暂存文件缺少身份记录，已保留。请将占用暂存槽的文件移到安全位置后重试：%s", name)
		}
		return checkFileEvidence(name, f.Before, f.RestoreID)
	} else if !os.IsNotExist(err) {
		return err
	}
	id, err := copyJournalFile(context.Background(), backup, name, f.Before, 0644)
	if err != nil {
		return err
	}
	previous := f.RestoreID
	f.RestoreID = id
	if err := j.update(db, pending, true); err != nil {
		f.RestoreID = previous
		return errors.Join(err, j.removeStagedFile(i, legacyRestoreSuffix, f.Before, id))
	}
	return nil
}
