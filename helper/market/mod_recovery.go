package market

// 文件职责：根据带提交状态的环境操作记录恢复市场模组的库副本和便携索引。
// 使用：启动归属恢复后、市场与环境对账前；边界：只恢复证明属于本次事务的文件，状态不明时保留证据。

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	eh "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/helper/system"
	im "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// modImportLibraryOnly 职责：标记仅写入客户端库及索引的社区事务；使用：恢复范围判断；边界：空值仍代表历史记录的未知范围。
const modImportLibraryOnly = "library"

// 社区发布阶段。职责：区分正式文件尚未移动、可能已移动和只需清理；使用：恢复日志；边界：旧日志空值按可能已移动处理。
const (
	modImportStaged     = "staged"
	modImportPublishing = "publishing"
	modImportCommitted  = "committed"
	modImportReverted   = "reverted"
)

// modImportJournal 职责：保存可恢复的市场目录和索引变更；使用：先写证据，再移动对象；边界：持久化的路径均为单段名称。
type modImportJournal struct {
	OperationID        uint
	Target             string
	Stage              string
	StageID            string
	Old, New           []tree.Entry
	OldIndex, NewIndex modIndexEvidence
	PendingIndex       string
	// PendingIndexID 职责：证明未写完的索引预留文件归属；使用：创建预留后、正式写入前登记；边界：旧日志可能只保存完整的新索引凭据。
	PendingIndexID string `json:"pendingIndexId,omitempty"`
	// IndexBackupID 职责：证明暂存内旧索引备份的对象身份；使用：结合 OldIndex.Digest 授权清理；边界：旧日志可缺省，备份路径由暂存根固定派生。
	IndexBackupID string `json:"indexBackupId,omitempty"`
	// Scope 职责：记录实际发布前确认的独立文件范围；使用：恢复前检查归属；边界：旧日志缺少此字段时保守地检查所有根。
	Scope string `json:"scope,omitempty"`
	// Phase 职责：记录正式发布和清理的边界；使用：发布前及回收前落盘；边界：空值兼容已有日志。
	Phase string `json:"phase,omitempty"`
	// persisted 职责：绑定已写入或读取的日志对象；使用：后续日志移动和收尾；边界：零值仅允许首次排他创建。
	persisted modIndexEvidence
	// indexBackup 职责：绑定本次运行创建的索引备份；使用：发布时防止等待后使用变化的备份；边界：收尾由磁盘身份字段独立授权。
	indexBackup modIndexGuard
	// writtenIndex 职责：记录本进程完整写入的暂存内容；使用：日志提交失败后的清理；边界：不充当持久的索引发布证据。
	writtenIndex modIndexEvidence
}

// modIndexEvidence 职责：绑定已核验索引的物理身份及原有格式指纹；使用：索引原子发布和失败回滚；边界：空摘要表示原路径不存在或尚未发布。
type modIndexEvidence struct {
	ID, Digest string
}

// RecoverModImports 职责：恢复进程中断的社区模组导入；使用：启动归属计划恢复之后、对账之前；边界：按操作汇总异常，保留无法确认的现场。
func RecoverModImports(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("环境管理数据库未初始化")
	}
	index, err := importIndex()
	if err != nil {
		return err
	}
	recordsMu.Lock()
	defer recordsMu.Unlock()
	entries, err := os.ReadDir(filepath.Dir(index))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return isModImportJournal(entry.Name()) }) {
		return nil
	}
	status, err := modownership.ReadStatus(db)
	if err != nil {
		return err
	}
	var failures []error
	for _, entry := range entries {
		name := entry.Name()
		if !isModImportJournal(name) {
			continue
		}
		path := filepath.Join(filepath.Dir(index), name)
		if err := recoverModImport(db, index, path, status); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errors.Join(failures...)
}

// recoverModImport 职责：复核日志名、证据及本次环境操作是否提交；使用：单次启动恢复；边界：不能用文件名判断交易成功。
func recoverModImport(db *gorm.DB, index, path string, status modownership.Status) error {
	j, err := readModImportJournal(index, path)
	if err != nil {
		return err
	}
	committed, err := j.committed(db)
	if err != nil {
		return err
	}
	unpublishedLibrary := j.Phase == modImportStaged && (j.Scope == "" || j.Scope == modImportLibraryOnly)
	if !j.cleanupOnly() && !unpublishedLibrary {
		if err := j.checkRecoveryScope(db, status); err != nil {
			return fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
		}
	}
	if err := j.reconcile(index, committed); err != nil {
		current, readErr := readModImportJournal(index, path)
		if readErr == nil && current.cleanupOnly() && committed == (current.Phase == modImportCommitted) {
			system.RecordFailure("system", "recovery", "marketModImportCleanup", "回收社区模组导入的暂存与备份", err,
				map[string]interface{}{"operationID": j.OperationID, "stage": j.Stage})
			return nil
		}
		return err
	}
	return nil
}

// committed 职责：核对恢复日志对应的持久提交状态；使用：恢复及放行仅需清理的库项；边界：不凭日志名或索引推断 SQLite 是否提交。
func (j modImportJournal) committed(db *gorm.DB) (bool, error) {
	if db == nil {
		return false, fmt.Errorf("环境管理数据库未初始化")
	}
	var op im.EnvOperation
	if err := db.Select("item_id", "status").Where("id = ? AND kind = ? AND operation = ?", j.OperationID, "mod", "import").Take(&op).Error; err != nil {
		return false, err
	}
	if op.ItemID != "market:"+j.Target {
		return false, fmt.Errorf("社区模组恢复记录不匹配")
	}
	switch op.Status {
	case "success":
		return true, nil
	case "pending", "running", "failed", "recovered":
		return false, nil
	default:
		return false, fmt.Errorf("社区模组原操作状态无法判定：%s", op.Status)
	}
}

// readModImportJournal 职责：统一核对恢复日志的归属和格式；使用：恢复与索引写入保护；边界：路径及文件身份异常时保留现场。
func readModImportJournal(index, path string) (modImportJournal, error) {
	var j modImportJournal
	id, err := fileops.FileIdentity(path)
	if err != nil {
		return j, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return j, err
	}
	if err := json.Unmarshal(data, &j); err != nil {
		return j, err
	}
	after, err := fileops.FileIdentity(path)
	if err != nil {
		return modImportJournal{}, err
	}
	if after != id {
		return modImportJournal{}, fmt.Errorf("读取期间社区模组恢复日志已被替换：%s", path)
	}
	if path != j.path(index) || !j.valid() {
		return j, fmt.Errorf("社区模组恢复证据无效")
	}
	j.persisted = modIndexEvidence{ID: id, Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
	return j, nil
}

// checkRecoveryScope 职责：仅对独立根和仍符合该范围的库项隔离归属恢复；使用：处理单份市场日志前；边界：旧日志或不明确的同步证据使用全局保护。
func (j modImportJournal) checkRecoveryScope(db *gorm.DB, status modownership.Status) error {
	if j.Scope == "" {
		return status.CheckReady()
	}
	id := eh.ModLibraryItemID(j.Target)
	if err := status.CheckLocalEvidence(db, id); err != nil {
		return err
	}
	library, err := (eh.Resolver{}).LibraryRoot("plugins", j.Target)
	if err != nil {
		return err
	}
	if err := status.CheckReadyForRoot(library); err != nil {
		return err
	}
	var files []im.EnvSyncedFile
	if err := db.Where("item_id = ? AND kind = ?", id, "mod").Find(&files).Error; err != nil {
		return err
	}
	paused, active := status.LocalState(id)
	if paused || j.Scope == modImportLibraryOnly && (active || len(files) != 0) {
		return fmt.Errorf("社区模组库项仍涉及来源切换或游戏同步，已保留恢复证据：%s", j.Target)
	}
	if j.Scope == modImportLibraryOnly {
		return nil
	}
	for _, file := range files {
		// 兼容早期以 BepInEx/plugins 登记的同根同步记录。
		if !filepath.IsAbs(file.TargetPath) || !fileops.IsSubPath(j.Scope, file.TargetPath) ||
			(!paths.Equal(file.TargetRootPath, j.Scope) && !paths.Equal(file.TargetRootPath, filepath.Join(j.Scope, "plugins"))) {
			return fmt.Errorf("社区模组同步记录不再属于原游戏目录，已保留恢复证据：%s", j.Target)
		}
	}
	return status.CheckReadyForRoot(j.Scope)
}

// path 职责：派生固定恢复记录路径；使用：持久化及启动校验；边界：路径不直接取自 JSON。
func (j modImportJournal) path(index string) string {
	return filepath.Join(filepath.Dir(index), ".mod-import-"+strconv.FormatUint(uint64(j.OperationID), 10)+".json")
}

// valid 职责：拒绝越界路径及不完整的文件证据；使用：恢复前；边界：目标和暂存必须为规范的库内一级名称。
func (j modImportJournal) valid() bool {
	single := func(name string) bool {
		return filepath.IsLocal(name) && filepath.Base(name) == name && name != "." && strings.TrimRight(name, " .") == name && !strings.ContainsAny(name, ":/\\")
	}
	pendingValid := j.PendingIndex == "" && j.PendingIndexID == "" && j.NewIndex.Digest == "" ||
		single(j.PendingIndex) && strings.HasPrefix(j.PendingIndex, ".imports-") &&
			strings.HasSuffix(j.PendingIndex, ".tmp") && (j.PendingIndexID != "" || j.NewIndex.Digest != "") &&
			(j.PendingIndexID == "" || j.NewIndex.ID == "" || j.PendingIndexID == j.NewIndex.ID)
	scopeValid := j.Scope == "" || j.Scope == modImportLibraryOnly ||
		filepath.IsAbs(j.Scope) && filepath.Clean(j.Scope) == j.Scope && paths.Equal(filepath.Base(j.Scope), "BepInEx")
	phaseValid := j.Phase == "" || j.Phase == modImportStaged && j.NewIndex.Digest == "" ||
		j.Phase == modImportPublishing || j.Phase == modImportCommitted && j.NewIndex.Digest != "" || j.Phase == modImportReverted
	backupValid := j.IndexBackupID == "" || j.OldIndex.Digest != "" && !modownership.SamePublication(j.OldIndex.ID, j.IndexBackupID)
	return scopeValid && phaseValid && pendingValid && backupValid && j.OperationID != 0 && validTargetName(j.Target) && single(j.Stage) &&
		strings.HasPrefix(j.Stage, ".dsbox-write-market-mod-") && j.StageID != "" &&
		len(j.New) > 0 && tree.Valid(j.New) && (len(j.Old) == 0 || tree.Valid(j.Old)) &&
		j.OldIndex.valid() && j.NewIndex.valid()
}

// valid 职责：核对持久化索引证据完整性；使用：启动恢复；边界：不会仅凭同名文件判断归属。
func (e modIndexEvidence) valid() bool {
	return e.ID == "" && e.Digest == "" || e.ID != "" && len(e.Digest) == 64
}

// persist 职责：排他创建或有证据地更新恢复记录；使用：原件移动及索引替换之前；边界：写盘失败阻止下一步发布。
func (j *modImportJournal) persist(index string) (err error) {
	temp, err := os.CreateTemp(filepath.Dir(index), ".mod-import-*.tmp")
	if err != nil {
		return err
	}
	id, err := fileops.FileIdentity(temp.Name())
	if err != nil {
		return errors.Join(err, temp.Close())
	}
	source := modIndexGuard{temp.Name(), modIndexEvidence{ID: id}}
	defer func() {
		if err != nil {
			err = errors.Join(err, source.removeTemporary())
		}
	}()
	hash := sha256.New()
	err = json.NewEncoder(io.MultiWriter(temp, hash)).Encode(j)
	if err == nil {
		err = temp.Sync()
	}
	if err = errors.Join(err, temp.Close()); err != nil {
		return err
	}
	source.evidence.Digest = fmt.Sprintf("%x", hash.Sum(nil))
	backup := j.indexBackup
	if j.cleanupOnly() {
		// 库和索引已核实。备份证据异常应留在收尾阶段，不能重新封锁发布入口。
		backup = modIndexGuard{}
	}
	if err := moveModIndexFile(source, modIndexGuard{j.path(index), j.persisted}, backup); err != nil {
		return err
	}
	j.persisted = source.evidence
	return nil
}

// cleanupOnly 职责：判断正式状态是否已核对；使用：写入拦截及恢复；边界：仍需独立核对备份身份才能删除。
func (j modImportJournal) cleanupOnly() bool {
	return j.Phase == modImportCommitted || j.Phase == modImportReverted
}

// reconcile 职责：恢复旧状态或清理已提交变更的备份；使用：运行时失败及启动恢复共用；边界：索引及库副本身份异常时仍保留日志。
func (j modImportJournal) reconcile(index string, committed bool) error {
	if err := verifyModIndex(j.path(index), j.persisted, true); err != nil {
		return err
	}
	ctx := context.Background()
	root, err := (eh.Resolver{}).LibraryRoot("plugins")
	if err != nil {
		return err
	}
	target, stage := filepath.Join(root, j.Target), filepath.Join(root, j.Stage)
	if physical, err := filepath.EvalSymlinks(root); (err != nil || !paths.Equal(physical, root)) &&
		!(j.cleanupOnly() && os.IsNotExist(err)) {
		return fmt.Errorf("社区模组资源库路径已变更：%s", root)
	}
	if j.cleanupOnly() {
		if committed != (j.Phase == modImportCommitted) {
			return fmt.Errorf("社区模组清理阶段与数据库提交状态不一致")
		}
	} else if committed {
		if _, err := verifyMarketModTree(ctx, target, j.New); err != nil {
			return err
		}
		if j.NewIndex.Digest == "" {
			return fmt.Errorf("已提交社区模组缺少新版索引证据")
		}
		if err := verifyModIndex(index, j.NewIndex, true); err != nil {
			return err
		}
	} else if j.Phase != modImportStaged {
		if err := j.checkStage(stage); err != nil {
			return err
		}
		indexErr := j.restoreIndex(index, stage)
		libraryErr := j.restoreLibrary(ctx, target, stage)
		if err := errors.Join(indexErr, libraryErr); err != nil {
			return err
		}
	}
	if !j.cleanupOnly() {
		j.Phase = modImportReverted
		if committed {
			j.Phase = modImportCommitted
		}
		if err := j.persist(index); err != nil {
			return err
		}
	}
	pendingErr := j.cleanupPendingIndex(index)
	stageErr := j.cleanupStage(ctx, stage)
	if err := errors.Join(pendingErr, stageErr); err != nil {
		return err
	}
	return removeModIndex(j.path(index), j.persisted)
}

// checkStage 职责：核对暂存根的物理归属；使用：访问旧副本或清理暂存之前；边界：已清理的暂存目录允许重试。
func (j modImportJournal) checkStage(stage string) error {
	actual, err := fileops.FileIdentity(stage)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if j.StageID != actual {
		return fmt.Errorf("社区模组暂存目录身份已变化：%s", stage)
	}
	return nil
}

// CheckModImportsReady 职责：防止新社区导入覆盖仍待核验的旧索引；使用：市场索引写锁内；边界：只读日志目录。
func (idx *ImportIndex) CheckModImportsReady() error {
	entries, err := os.ReadDir(filepath.Dir(idx.path))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if isModImportJournal(entry.Name()) {
			path := filepath.Join(filepath.Dir(idx.path), entry.Name())
			if j, err := readModImportJournal(idx.path, path); err == nil && j.cleanupOnly() {
				continue
			}
			return fmt.Errorf("社区模组导入尚待恢复（%s），请重新进入“资源”页重试恢复", entry.Name())
		}
	}
	return nil
}

// CheckModImportLibraryWrite 职责：保护社区事务预留的单个库项；使用：调用方持共享模组写入许可；边界：只读日志和 SQLite，不获取市场索引锁。
func CheckModImportLibraryWrite(db *gorm.DB, itemID string, ownOperation uint) error {
	index, err := importIndex()
	if err != nil {
		return err
	}
	dir := filepath.Dir(index)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !isModImportJournal(name) {
			continue
		}
		path := filepath.Join(dir, name)
		j, err := readModImportJournal(index, path)
		if err != nil {
			// 只在文件名、日志目标与 SQLite 的操作登记一致时隔离可辨认的坏记录。
			if j.OperationID != 0 && j.path(index) == path && validTargetName(j.Target) && eh.ModLibraryItemID(j.Target) != itemID {
				if _, scopeErr := j.committed(db); scopeErr == nil {
					continue
				}
			}
			return fmt.Errorf("无法确认社区模组恢复范围（%s），请重新进入“资源”页重试恢复：%w", name, err)
		}
		if eh.ModLibraryItemID(j.Target) != itemID {
			continue
		}
		if j.OperationID == ownOperation && j.Phase == modImportStaged && j.Scope == "" {
			// 本次发布正准备计划，尚未登记游戏范围，也没有动正式库目录。
			continue
		}
		if j.cleanupOnly() {
			committed, err := j.committed(db)
			if err != nil {
				return fmt.Errorf("无法核对社区模组清理状态（%s）：%w", name, err)
			}
			if committed == (j.Phase == modImportCommitted) {
				continue
			}
			return fmt.Errorf("社区模组清理阶段与数据库提交状态不一致（%s），请重新进入“资源”页重试恢复", name)
		}
		return fmt.Errorf("社区模组导入尚待恢复（%s），请重新进入“资源”页重试恢复", name)
	}
	return nil
}

// isModImportJournal 职责：匹配持久社区模组恢复日志；使用：启动扫描和索引写入保护；边界：不把预写临时文件当作待恢复日志。
func isModImportJournal(name string) bool {
	return strings.HasPrefix(name, ".mod-import-") && strings.HasSuffix(name, ".json")
}
