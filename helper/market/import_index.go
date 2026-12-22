package market

// 文件职责：在一次本机导入期间保留全服索引快照和目标占用关系。
// 使用：市场服务完成下载后打开索引，在文件与启用状态确认后提交。
// 边界：不会写入游戏资源，旧索引没有创建证据时只允许同版复用，不授予替换权。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/utils"
)

// storedImport 职责：在公开导入记录之外保存本机写入凭据和展示信息。使用：仅用于持久化。边界：不改变 Wails 返回结构。
type storedImport struct {
	// LocalImportRecord 职责：保存兼容旧版的导入字段。使用：读取和展示。边界：磁盘内允许便携路径。
	LocalImportRecord
	// Author 职责：记录市场发布者。使用：资源库展示无根清单合集。边界：旧记录可缺失，不代表子模组作者。
	Author string `json:"author,omitempty"`
	// Summary 职责：记录市场卡片简介。使用：补齐合集说明。边界：保留表情短码，旧记录可缺失。
	Summary string `json:"summary,omitempty"`
	// TargetIDs 职责：按路径顺序记录市场新建对象的身份。使用：结合指纹授权后续替换。边界：旧索引没有此项，只允许只读复用。
	TargetIDs []string `json:"targetIds,omitempty"`
}

// identity 职责：按原记录路径取创建凭据。使用：比较手工重建的同名同内容文件。边界：未知路径和旧记录不产生权限。
func (row storedImport) identity(path string) string {
	for i, target := range row.TargetPaths {
		if i < len(row.TargetIDs) && strings.EqualFold(path, target) {
			return row.TargetIDs[i]
		}
	}
	return ""
}

// sameObjects 职责：复核存在的副本仍为原始对象。使用：同版复用和暂存前。边界：只比较传入的现存目标，不推断缺失副本。
func (row storedImport) sameObjects(paths []string) bool {
	for _, path := range paths {
		id, err := fileops.FileIdentity(path)
		if err != nil || id == "" || id != row.identity(path) {
			return false
		}
	}
	return true
}

// ImportIndex 职责：保存单次导入的索引视图。使用：在 WithImportIndex 回调内选名与提交。边界：禁止跨回调持有。
type ImportIndex struct {
	// path、server、id 职责：固定索引位置和资源身份。使用：防止写错记录。边界：只在锁内有效。
	path, server string
	id           uint
	// rows、previous 职责：保留原始记录及当前资源的绝对路径视图。使用：提交和比较。边界：不原地改写旧路径。
	rows     []storedImport
	previous *storedImport
	// reserved 职责：标记其它资源已登记的路径。使用：拒绝跨服、多资源共用。边界：不据此操作文件。
	reserved []string
	// pending 职责：预留当前事务的索引文件。使用：落盘前验证可写。边界：未提交时必须清理。
	pending *os.File
}

// recordPaths 职责：将便携路径转换成独立的绝对路径切片。使用：索引读取和核验。边界：拒绝目录穿越及无效目标。
func recordPaths(record LocalImportRecord, appData string) ([]string, error) {
	paths := slices.Clone(record.TargetPaths)
	for i, target := range paths {
		if !filepath.IsAbs(target) {
			if !filepath.IsLocal(target) || filepath.Clean(target) == "." {
				return nil, fmt.Errorf("市场导入记录包含无效路径，请检查 imports.json")
			}
			target = filepath.Join(appData, target)
		}
		paths[i] = filepath.Clean(target)
	}
	return paths, nil
}

// WithImportIndex 职责：将选名、文件变更、索引提交和失败恢复串行化。使用：下载结束后由服务调用。
// 边界：沿用记录锁，避免启动对账或列表刷新在旧文件暂存期间剔除记录，回调不再调用持锁查询。
// 逻辑流：校验身份并读完整索引 => 拆出本资源及其它资源占用 => 锁内调用导入 => 回滚或提交结束后释放锁。
func WithImportIndex(server string, id uint, action func(*ImportIndex) error) (result error) {
	normalized, err := utils.NormalizeHTTPBaseURL(server)
	if err != nil || id == 0 {
		return fmt.Errorf("市场导入记录无效")
	}
	path, err := importIndex()
	if err != nil {
		return err
	}
	recordsMu.Lock()
	defer recordsMu.Unlock()
	rows, err := readRecords(path)
	if err != nil {
		return err
	}
	idx := &ImportIndex{path: path, server: strings.ToLower(normalized), id: id, rows: rows}
	appData := filepath.Dir(filepath.Dir(path))
	for _, row := range rows {
		paths, err := recordPaths(row.LocalImportRecord, appData)
		if err != nil {
			return err
		}
		if row.ServerURL == idx.server && row.ResourceID == id {
			row.TargetPaths = paths
			idx.previous = &row
		} else {
			idx.reserved = append(idx.reserved, paths...)
		}
	}
	defer func() {
		if idx.pending != nil {
			result = errors.Join(result, idx.pending.Close(), os.Remove(idx.pending.Name()))
		}
	}()
	return action(idx)
}

// PreviousModTarget 职责：返回同服同资源此前登记的模组库路径。使用：在指纹及选名分支前核对暂停来源。
// 边界：不按新版文件名、展示名或其它资源推断关联，路径本身不授予写入权限。
func (idx *ImportIndex) PreviousModTarget() string {
	if idx.previous == nil || idx.previous.ResourceType != "mod" || len(idx.previous.TargetPaths) != 1 {
		return ""
	}
	return idx.previous.TargetPaths[0]
}

// PrepareWrite 职责：在任何启停和文件修改之前预检索引写入。使用：仅实际写入时调用。边界：同版复用无需提前预留文件。
func (idx *ImportIndex) PrepareWrite() error {
	var err error
	idx.pending, err = prepareRecordFile(idx.path)
	if err != nil {
		return fmt.Errorf("保存本机导入记录失败：%w", err)
	}
	return nil
}

// reservedTarget 职责：识别相同及嵌套目标。使用：之前的路径复用、替换和新选名。边界：保留其它记录，绝不合并目录。
func (idx *ImportIndex) reservedTarget(target string) bool {
	sep := string(filepath.Separator)
	target = strings.ToLower(filepath.Clean(target)) + sep
	for _, path := range idx.reserved {
		other := strings.ToLower(path) + sep
		if strings.HasPrefix(target, other) || strings.HasPrefix(other, target) {
			return true
		}
	}
	return false
}

// Commit 职责：先复核目标，再协调环境索引与市场索引提交；使用：环境发布和启用成功后。
// 边界：环境事务内的回调只写索引文件；返回 true 表示市场索引仍已发布，调用方须保留资源。
func (idx *ImportIndex) Commit(plan ImportPlan, snapshot *ReplaceSnapshot, indexEnvironment func(publish func() error) error) (bool, error) {
	if plan.Reused || plan.ResourceID != idx.id || !ValidKind(plan.ResourceType) {
		return false, fmt.Errorf("市场导入计划无效")
	}
	if err := plan.CheckTargets(); err != nil {
		return false, err
	}
	if err := plan.LocalImportRecord.CheckIntegrity(); err != nil {
		return false, err
	}
	ids := make([]string, len(plan.TargetPaths))
	for i, target := range plan.TargetPaths {
		id, err := fileops.FileIdentity(target)
		if err != nil {
			return false, err
		}
		expected := snapshot.created.identity(target)
		if plan.RepairPath != "" && !strings.EqualFold(target, plan.RepairPath) {
			expected = idx.previous.identity(target)
		}
		if expected == "" || id != expected {
			return false, fmt.Errorf("导入后目标已更换，取消登记：%s", target)
		}
		ids[i] = id
	}
	if idx.pending == nil {
		if err := idx.PrepareWrite(); err != nil {
			return false, err
		}
	}
	source, err := idx.pending.Stat()
	if err != nil {
		return false, err
	}
	before := idx.rows
	published := false
	err = indexEnvironment(func() error {
		if err := idx.save(plan.LocalImportRecord, ids, plan.Author, plan.Summary); err != nil {
			return err
		}
		published = true
		return nil
	})
	if err == nil || !published {
		return published, err
	}
	if restoreErr := idx.restorePublishedIndex(before, source); restoreErr != nil {
		return true, errors.Join(err, fmt.Errorf("未能恢复市场索引，已保留导入资源和旧版备份：%w", restoreErr))
	}
	return false, err
}

// restorePublishedIndex 职责：在市场索引写入成功但 SQLite 最后提交失败时恢复旧记录；使用：导入锁内。
// 边界：索引对象或内容已变化时保留现场，不覆盖其它写入。
func (idx *ImportIndex) restorePublishedIndex(before []storedImport, published os.FileInfo) error {
	current, err := openedResourceInfo(idx.path)
	if err != nil {
		return err
	}
	if !os.SameFile(published, current) {
		return fmt.Errorf("市场索引已被替换")
	}
	rows, err := readRecords(idx.path)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(rows, idx.rows) {
		return fmt.Errorf("市场索引内容已变化")
	}
	if _, err := movedResourceIdentity(idx.path, published); err != nil {
		return err
	}
	if before == nil {
		before = []storedImport{}
	}
	return writeRecords(idx.path, before, nil)
}

// RefreshDisplayMeta 职责：在同版本复用时同步标题、版本标签、发布者和卡片简介。
// 使用：仅在 WithImportIndex 持锁回调内确认复用后调用。边界：无变化不写盘，保留原始路径、导入时间和所有权凭据。
// 逻辑流：按服务器和资源编号定位原记录 => 比较去除首尾空白的展示字段 => 仅在变化时原子提交索引。
func (idx *ImportIndex) RefreshDisplayMeta(plan ImportPlan) error {
	if !plan.Reused || idx.previous == nil {
		return nil
	}
	title, versionLabel := strings.TrimSpace(plan.Title), strings.TrimSpace(plan.VersionLabel)
	author, summary := strings.TrimSpace(plan.Author), strings.TrimSpace(plan.Summary)
	for i, old := range idx.rows {
		if old.ServerURL != idx.server || old.ResourceID != idx.id {
			continue
		}
		if old.Title == title && old.VersionLabel == versionLabel && old.Author == author && old.Summary == summary {
			return nil
		}
		row := &idx.rows[i]
		row.Title, row.VersionLabel = title, versionLabel
		row.Author, row.Summary = author, summary
		if err := writeRecords(idx.path, idx.rows, nil); err != nil {
			idx.rows[i] = old
			return err
		}
		return nil
	}
	return nil
}

// save 职责：将已核验记录和展示信息原子写入索引。使用：提交市场创建或兼容旧版的只读记录。边界：不改变其它来源的凭据。
func (idx *ImportIndex) save(record LocalImportRecord, ids []string, author, summary string) error {
	if idx.previous != nil && (record.ResourceType != idx.previous.ResourceType || record.VersionNumber < idx.previous.VersionNumber) {
		return fmt.Errorf("资源类型或版本已变化，请刷新后重试")
	}
	record.ServerURL = idx.server
	record.ImportedAt = time.Now().UTC().Format(time.RFC3339Nano)
	appData := filepath.Dir(filepath.Dir(idx.path))
	record.TargetPaths = slices.Clone(record.TargetPaths)
	for i, target := range record.TargetPaths {
		if idx.reservedTarget(target) {
			return fmt.Errorf("导入位置已由其它资源使用")
		}
		if relative, err := filepath.Rel(appData, target); err == nil && filepath.IsLocal(relative) {
			record.TargetPaths[i] = relative
		}
	}
	row := storedImport{LocalImportRecord: record, TargetIDs: ids, Author: author, Summary: summary}
	file := idx.pending
	idx.pending = nil
	rows := slices.Clone(idx.rows)
	i := slices.IndexFunc(rows, func(old storedImport) bool {
		return old.ServerURL == idx.server && old.ResourceID == idx.id
	})
	if i < 0 {
		rows = append(rows, row)
	} else {
		rows[i] = row
	}
	if err := writeRecords(idx.path, rows, file); err != nil {
		return err
	}
	idx.rows = rows
	return nil
}
