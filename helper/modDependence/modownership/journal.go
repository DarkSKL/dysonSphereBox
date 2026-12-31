package modownership

// 文件职责：把来源切换和文件变更的撤销证据存入现有环境操作表。
// 使用：持有模组写入许可时先登记和备份，再发布文件，在业务事务内确认或释放。
// 边界：来源备份与安装任务暂存相互独立，专用状态由归属恢复流程处理。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	em "DysonSphereBox/model/environment"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// 专用操作及状态。职责：区别于环境操作的 running 等通用状态。使用：准备、持有、回收。边界：业务事务提交前不得丢弃备份。
const (
	operation      = "mod_source_switch"
	preparing      = "preparing_backup"
	pending        = "restore_pending"
	held           = "source_backup"
	retired        = "backup_retired"
	local          = "本机资源"
	remote         = "Thunderstore"
	unifiedJournal = 1
	// mirrorJournal 标记库目录坐标，旧读取器遇到该版本会保留镜像日志。
	mirrorJournal = 2
	// moveJournal 职责：标识排他移动协议；使用：游戏与镜像发布；边界：旧日志沿用原覆盖协议恢复。
	moveJournal = 3
	// committedOutcome 只随业务事务写入，区分已提交的回收记录与已撤销的回收记录。
	committedOutcome = "committed"
)

// change 职责：记录目标变更。使用：备份按下标命名，恢复按摘要判断。边界：来源路径只在内存中参与复制。
type change struct {
	// Path 是相对当前 BepInEx 的受控目标。
	Path string `json:"path"`
	// Before 或 After 为空时，表示对应时点文件应不存在。
	Before string `json:"before"`
	After  string `json:"after"`
	// WrittenID 是同卷暂存对象的卷号、文件号与创建时间，保证崩溃恢复不接管同内容外部文件。
	WrittenID  string `json:"writtenId,omitempty"`
	BackupSlot int    `json:"backupSlot,omitempty"`
	BeforeID   string `json:"beforeId,omitempty"`
	// BackupID 职责：识别本轮创建的独立副本；使用：提交及清理；边界：旧日志仅有备份摘要。
	BackupID string `json:"backupId,omitempty"`
	// RestoreID 职责：识别旧协议恢复时创建的同卷副本；使用：再次恢复与清理；边界：旧日志首次恢复时才登记。
	RestoreID string `json:"restoreId,omitempty"`
	source    string
}

// switchOwner 职责：保存在途来源切换的归属提示。使用：列表和同步对账。边界：不拥有备份，不参与文件恢复。
type switchOwner struct {
	Active       string `json:"active"`
	LocalID      string `json:"localId"`
	PackageKey   string `json:"packageKey"`
	ComponentKey string `json:"componentKey"`
}

// journal 职责：记录切换双方、所属游戏根及落盘前后的证据。使用：保存在 EnvOperation.DetailJSON。边界：只持久化相对目标，不能指定任意备份目录。
type journal struct {
	// Version 职责：区分统一事务与旧版远端中断日志。使用：启动恢复。边界：历史记录按零值识别。
	Version int `json:"version,omitempty"`
	// StagingID 职责：记录本事务创建的同卷暂存目录身份。使用：发布及恢复。边界：只回收本轮创建的目录和已登记文件。
	StagingID string `json:"stagingId,omitempty"`
	// PreparingCopies 职责：为发布前的副本保留独立准备凭据；使用：准备失败时回收；边界：转入待恢复状态时与准备凭据一并释放。
	PreparingCopies bool `json:"preparingCopies,omitempty"`
	// Switches 职责：让在途批次保护即将暂停的来源。使用：只读状态查询。边界：文件和备份证据由统一日志持有。
	Switches []switchOwner `json:"switches,omitempty"`
	// LocalItems 职责：标记本次计划涉及的本机库项；使用：跨根写入保护；边界：不作为启停状态。
	LocalItems []string `json:"localItems,omitempty"`
	// MarketKeys 职责：标记本次计划涉及的市场包和组件；使用：跨根归属保护；边界：不代表已提交的安装记录。
	MarketKeys []string `json:"marketKeys,omitempty"`
	// Retained 职责：记录已由独立来源记录持有的备份编号。使用：仅提交后清理。边界：未提交时备份全部属于本次操作。
	Retained []int `json:"retained,omitempty"`
	// Outcome 职责：记录业务事务提交凭据；使用：提交报错后的回读；边界：历史记录与撤销记录留空，仅按退役状态清理。
	Outcome string `json:"outcome,omitempty"`
	// Root 是绑定的原游戏 BepInEx 绝对根。
	Root string `json:"root"`
	// Mirror 职责：绑定游戏到库方向的文件坐标；使用：镜像回写的物理日志；边界：空值保持游戏目标的历史语义。
	Mirror *mirrorScope `json:"mirror,omitempty"`
	// Active 是切换后的来源，空值表示普通可撤销写入。
	Active string `json:"active,omitempty"`
	// LocalID 区分具体本机资源，PackageKey 和 ComponentKey 分别标记主包及被切换的组件。
	LocalID      string `json:"localId,omitempty"`
	PackageKey   string `json:"packageKey,omitempty"`
	ComponentKey string `json:"componentKey,omitempty"`
	// Files 是提交前已确定顺序的目标集，不包含已有配置。
	Files []change `json:"files"`
	// id、token 和状态来自操作表的独立列，不信任 JSON 指定的文件名。
	id     uint
	token  string
	status string
	// problem 职责：保存逐条校验失败的诊断；使用：列表隔离与写入保护；边界：异常日志只可保护范围，不能执行。
	problem error
}

// readJournals 职责：逐条加载指定阶段的切换证据。使用：列表、写入预检、恢复。边界：只在查询失败时中断读取，损坏记录原样保留。
func readJournals(db *gorm.DB, statuses ...string) ([]*journal, error) {
	var rows []em.EnvOperation
	if err := db.Where("operation = ? AND kind = ? AND status IN ?", operation, "mod", statuses).Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	list := make([]*journal, 0, len(rows))
	for _, row := range rows {
		list = append(list, decodeJournal(row))
	}
	return list, nil
}

// decodeJournal 职责：校验单条记录并保留可独立核验的范围；使用：读取和提交结果复查；边界：坐标不可信时清空范围，禁止凭残缺 JSON 推断。
func decodeJournal(row em.EnvOperation) *journal {
	j := &journal{id: row.ID, token: row.ItemID, status: row.Status}
	err := json.Unmarshal(row.DetailJSON, j)
	switch {
	case err != nil:
		j.Root = ""
		j.problem = fmt.Errorf("无法读取日志详情：%w", err)
	case j.Version < 0 || j.Version > moveJournal || !filepath.IsAbs(j.Root) ||
		!strings.EqualFold(filepath.Base(j.Root), "BepInEx") || len(j.Files) == 0 || !validJournalPaths(j):
		j.Root = ""
		j.problem = errors.New("日志版本、游戏目录或文件坐标无效")
	case len(j.token) != 26 || strings.Trim(j.token, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "":
		j.problem = errors.New("备份编号无效")
	case !validJournalEvidence(j):
		j.problem = errors.New("日志归属、备份编号或发布证据无效")
	}
	return j
}

// isBatch 职责：区分统一物理事务与来源持有记录；使用：恢复和发布证据校验；边界：镜像与游戏事务共享撤销步骤。
func (j *journal) isBatch() bool {
	return j.Version >= unifiedJournal && j.Version <= moveJournal && j.Active == ""
}

// blocked 职责：提供定位和恢复线索；使用：遇到无法执行的日志；边界：返回日志编号并保持原始证据。
func (j *journal) blocked() error {
	if j.problem != nil {
		return fmt.Errorf("模组恢复记录 %d：%w。请从一致的备份修复该条记录及其文件证据后重试", j.id, j.problem)
	}
	if j.status == pending && j.Version == 0 && j.Active == remote {
		return fmt.Errorf("模组恢复记录 %d 属于旧安装会话，请切回原游戏目录 %s 并完成旧会话恢复后重试", j.id, filepath.Dir(j.Root))
	}
	if j.Mirror != nil {
		return fmt.Errorf("模组镜像恢复记录 %d 尚未完成，请核对原便携库 %s 和原游戏目录 %s 后重试", j.id, j.Mirror.Root, filepath.Dir(j.Root))
	}
	return fmt.Errorf("模组恢复记录 %d 尚未完成，请关闭游戏及本地联机服务器并切回原游戏目录 %s 后重试", j.id, filepath.Dir(j.Root))
}

// path 职责：派生独立、固定的本机备份路径。使用：按清单序号访问。边界：不信任来源包和用户文件名。
func (j *journal) path(index int) (string, error) {
	base, err := ownershipDataRoot()
	if err != nil {
		return "", err
	}
	path := filepath.Join(base, "environment", "mod-ownership", j.token, fmt.Sprintf("%d.bak", j.backupIndex(index)))
	return path, checkChain(base, path)
}

// backupIndex 职责：定位原事务中的备份编号；使用：备份访问和生命周期检查；边界：历史记录使用文件下标。
func (j *journal) backupIndex(index int) int {
	if slot := j.Files[index].BackupSlot; slot > 0 {
		return slot - 1
	}
	return index
}

// persisted 职责：重新读取同一日志的 SQLite 状态；使用：提交结果不明和撤销之前；边界：身份或内容无法证实时停止磁盘操作。
func (j *journal) persisted(db *gorm.DB) (*journal, error) {
	var row em.EnvOperation
	if err := db.Where("id = ? AND operation = ? AND kind = ? AND item_id = ?", j.id, operation, "mod", j.token).Take(&row).Error; err != nil {
		return nil, fmt.Errorf("无法核对模组恢复记录 %d 的提交结果，已保留文件和备份：%w", j.id, err)
	}
	current := decodeJournal(row)
	if current.problem != nil {
		return nil, current.blocked()
	}
	return current, nil
}

// update 职责：在调用方事务中切换操作状态。使用：提交、回滚和释放。边界：状态已变或记录丢失时拒绝继续。
func (j *journal) update(tx *gorm.DB, next string, payload bool) error {
	values := map[string]any{"status": next}
	if payload {
		raw, err := json.Marshal(j)
		if err != nil {
			return err
		}
		values["detail_json"] = datatypes.JSON(raw)
	}
	res := tx.Model(&em.EnvOperation{}).Where("id = ? AND operation = ? AND kind = ? AND item_id = ? AND status = ?",
		j.id, operation, "mod", j.token, j.status).Updates(values)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("模组切换状态已变化，请重新操作")
	}
	return nil
}

// undo 职责：仅在现状仍符合本轮写入证据时撤销。使用：回滚或重启恢复。边界：已恢复可重试，用户改写的文件和旧备份一并保留。
func (j *journal) undo(db *gorm.DB) error {
	if j.problem != nil {
		return j.blocked()
	}
	if j.id == 0 || j.status == preparing || j.status == retired {
		err := j.discard(db)
		if j.status == retired {
			j.reportRetiredCleanup(err)
			return nil
		}
		return err
	}
	if j.status != pending {
		return fmt.Errorf("不能撤销已提交的来源切换")
	}
	if err := j.checkWritable(); err != nil {
		return fmt.Errorf("原游戏目录 %s：%w", filepath.Dir(j.Root), err)
	}
	if j.isBatch() {
		if _, err := j.stagedPath(0, ".new"); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("无法核对原事务的暂存目录，请恢复原游戏目录：%w", err)
		}
	}
	var failures []error
	for i := len(j.Files) - 1; i >= 0; i-- {
		if err := j.restore(db, i); err != nil {
			failures = append(failures, err)
		}
	}
	if err := errors.Join(failures...); err != nil {
		return err
	}
	if err := j.update(db, retired, false); err != nil {
		return err
	}
	j.status = retired
	j.reportRetiredCleanup(j.discard(db))
	return nil
}

// restore 职责：按单个目标的前后摘要逆转一次写入。使用：undo 逆序调用。边界：已有配置不回写，外部改动不覆盖。
func (j *journal) restore(db *gorm.DB, i int) error {
	if err := j.checkWritable(); err != nil {
		return err
	}
	f := j.Files[i]
	target := filepath.Join(j.storageRoot(), f.Path)
	rel, err := j.relativeTarget(target)
	if err != nil {
		return err
	}
	if j.Version == moveJournal || j.isBatch() && f.After == "" {
		return j.restoreMoved(i, target)
	}
	current, err := Digest(target)
	if err != nil || strings.EqualFold(current, f.Before) {
		return err
	}
	if j.isBatch() && f.Before != "" && f.After != "" && current == "" {
		undo, slotErr := j.stagedPath(i, ".undo")
		if slotErr == nil && checkFileEvidence(undo, f.After, f.WrittenID) == nil {
			backup, err := j.path(i)
			if err != nil {
				return err
			}
			return j.restoreReplacement(db, i, target, backup)
		}
	}
	if f.After != "" && current != "" {
		id, err := fileops.FileIdentity(target)
		if err != nil {
			return err
		}
		if !SamePublication(f.WrittenID, id) {
			if f.Before == "" {
				return nil
			}
			return fmt.Errorf("恢复目标已被外部替换：%s。请先留存当前文件，再将校验通过的原版备份复制回目标后重试", rel)
		}
	}
	if !strings.EqualFold(current, f.After) {
		if f.Before == "" {
			return fmt.Errorf("恢复时发现本次新增文件已被修改：%s。请将该文件移到安全位置后重试", rel)
		}
		return fmt.Errorf("恢复目标内容与发布记录不符：%s。请保留现场，并将校验通过的原版备份复制回目标后重试", rel)
	}
	if f.Before == "" {
		// 摘要相同的外部替换在最终删除前仍要经过文件身份检查。
		if err := CheckDigest(target, f.After); err != nil {
			return err
		}
		if err := checkPublication(target, f.WrittenID); err != nil {
			return err
		}
		return os.Remove(target)
	}
	if j.configTarget(rel) {
		return fmt.Errorf("拒绝恢复覆盖用户配置：%s", rel)
	}
	path, err := j.path(i)
	if err != nil {
		return err
	}
	if j.isBatch() {
		return j.restoreReplacement(db, i, target, path)
	}
	return Publish(context.Background(), j.Root, target, path, current, f.Before)
}

// overlaps 职责：检查两个在途记录是否可能写到同一目标；使用：按逆序恢复；边界：未知范围与所有在途写入相交。
func (j *journal) overlaps(other *journal) bool {
	if j.token != "" && j.token == other.token || j.Root == "" || other.Root == "" {
		return true
	}
	if !overlapPath(j.storageRoot(), other.storageRoot()) {
		return false
	}
	for _, f := range j.Files {
		for _, g := range other.Files {
			if overlapPath(filepath.Join(j.storageRoot(), f.Path), filepath.Join(other.storageRoot(), g.Path)) {
				return true
			}
		}
	}
	return false
}

// overlapPath 职责：比较相等或存在父子关系的坐标；使用：限定同批或跨日志文件冲突；边界：按项目的 Windows 路径语义处理。
func overlapPath(a, b string) bool {
	return paths.Equal(a, b) || fileops.IsSubPath(a, b) || fileops.IsSubPath(b, a)
}

// ownsPath 职责：检查备份目标是否与新计划重叠。使用：阻止第三方夺取预留路径。边界：按 Windows 路径语义比较。
func (j *journal) ownsPath(path string) bool {
	for _, file := range j.Files {
		if paths.Equal(filepath.Join(j.storageRoot(), file.Path), path) {
			return true
		}
	}
	return false
}

// matchesPackage 职责：判断日志声明的市场来源身份；使用：保护在途包及其版本；边界：完整包及组件键逐段比较。
func (j *journal) matchesPackage(key string) bool {
	if sameMarketIdentity(j.PackageKey, key) || sameMarketIdentity(j.ComponentKey, key) {
		return true
	}
	for _, owner := range j.Switches {
		if sameMarketIdentity(owner.PackageKey, key) || sameMarketIdentity(owner.ComponentKey, key) {
			return true
		}
	}
	for _, candidate := range j.MarketKeys {
		if sameMarketIdentity(candidate, key) {
			return true
		}
	}
	return false
}

// matchesLocal 职责：定位日志保护的本机资源；使用：跨根库项操作；边界：仅匹配完整 ID。
func (j *journal) matchesLocal(id string) bool {
	if id == "" {
		return false
	}
	if j.LocalID == id {
		return true
	}
	for _, owner := range j.Switches {
		if owner.LocalID == id {
			return true
		}
	}
	for _, candidate := range j.LocalItems {
		if candidate == id {
			return true
		}
	}
	return false
}
