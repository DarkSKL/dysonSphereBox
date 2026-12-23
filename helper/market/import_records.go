package market

// 文件职责：保存市场导入记录、核对失效条目并为资源库提供展示信息。
// 使用：导入完成后登记，市场刷新时核验记录，资源库展示只读已提交的索引。
// 边界：仅登记、同版复用刷新和对账可写索引，不依据索引删除、移动或重写任何资源。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/utils"
)

// LocalImportRecord 职责：标记一次完成的导入；使用：按服务器和资源编号查询；边界：文件路径仅在本机使用。
type LocalImportRecord struct {
	// ServerURL 职责：区分服务器；使用：和资源编号组成唯一键；边界：不含凭据或尾斜杠。
	ServerURL string `json:"serverUrl"`
	// ResourceID 职责：标识远端资源；使用：关联列表和详情；边界：仅同服有效。
	ResourceID uint `json:"resourceId"`
	// ResourceType 职责：区分导入类型；使用：选择磁盘核验规则；边界：仅市场五类资源。
	ResourceType string `json:"resourceType"`
	// Title 职责：标识导入时的标题；使用：本地记录展示；边界：不作路径依据。
	Title string `json:"title"`
	// VersionNumber 职责：记录版本序号；使用：判断是否有更新；边界：不比较展示名称。
	VersionNumber int `json:"versionNumber"`
	// VersionLabel 职责：记录展示版本；使用：详情提示；边界：不用于排序。
	VersionLabel string `json:"versionLabel"`
	// SHA256 职责：记录远端摘要；使用：识别同版本内容变更；边界：内联资源可为空。
	SHA256 string `json:"sha256"`
	// TreeSHA256 职责：记录目录资源树摘要；使用：更新前核验归属；边界：历史记录可为空。
	TreeSHA256 string `json:"treeSha256,omitempty"`
	// FileName 职责：保留源文件名；使用：识别蓝图合集；边界：不作为导入目的路径。
	FileName string `json:"fileName"`
	// TargetPaths 职责：保存实际落盘位置；使用：检查任一副本是否存在；边界：向前端只返回有效绝对路径。
	TargetPaths []string `json:"targetPaths"`
	// ImportedAt 职责：记录最近一次导入时间；使用：详情展示；边界：RFC3339。
	ImportedAt string `json:"importedAt"`
}

// HashImportTree 职责：按相对路径和文件摘要计算确定性目录树摘要；使用：目录资源归属核验；边界：拒绝符号链接和不可读条目。
func HashImportTree(root string) (string, error) {
	entries := make([]string, 0)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("资源不是普通目录")
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("目录树包含符号链接")
		}
		if !entry.IsDir() && !entry.Type().IsRegular() {
			return fmt.Errorf("目录树包含非普通文件")
		}
		if entry.Type().IsRegular() {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			hash, err := FileSHA256(path)
			if err != nil {
				return err
			}
			entries = append(entries, filepath.ToSlash(rel)+"\x00"+hash)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.Sort(entries)
	hash := sha256.New()
	for _, entry := range entries {
		_, _ = io.WriteString(hash, entry)
		_, _ = io.WriteString(hash, "\n")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// MatchesVersion 职责：比较本机和远端版本；使用：判断能否复用已解压内容；边界：缺少摘要时只比序号。
func (r LocalImportRecord) MatchesVersion(number int, digest string) bool {
	return r.VersionNumber == number && (r.SHA256 == "" || digest == "" || strings.EqualFold(r.SHA256, digest))
}

// recordsMu 职责：保护索引读改写；使用：所有服务器共用一把锁；边界：下载在锁外，提交和回滚期间不能清理旧记录。
var recordsMu sync.Mutex

// importIndex 职责：定位便携库索引；使用：统一读取与提交路径；边界：查询不会创建目录。
func importIndex() (string, error) {
	return (environment.Resolver{}).LibraryRoot("market", "imports.json")
}

// ModImportDisplayMeta 职责：保存单个市场模组目录的展示信息。使用：资源库和创作台按绝对路径查找。
// 边界：只供展示，不作为资源身份、版本比较或文件替换的依据。
type ModImportDisplayMeta struct {
	// Title 职责：保留市场标题。使用：展示合集名称。边界：空值沿用目录名。
	Title string
	// VersionLabel 职责：保留市场版本标签。使用：补齐合集版本。边界：不覆盖已有版本。
	VersionLabel string
	// Author 职责：保留市场发布者名称。使用：补齐合集作者。边界：不覆盖已有作者。
	Author string
	// Summary 职责：保留卡片简介原文。使用：补齐合集说明。边界：不覆盖已有说明，不解析表情短码。
	Summary string
	// currentServer 职责：标记当前服记录。使用：同路径时优先选择。边界：未配置服务器时均为否。
	currentServer bool
	// importedAt 职责：保留导入时间。使用：同优先级选取较新记录。边界：无效时间按零值处理。
	importedAt time.Time
}

// ReadModImportDisplayMeta 职责：按规范绝对路径读取模组标题、版本、发布者和简介。使用：资源库扫描及市场导入回调内调用。
// 边界：导入回调已持有 recordsMu，只读原子提交的索引，不加锁、不裁剪、不写回；索引不可用时返回空表。
// 逻辑流：读取已提交文件 => 解析单目标模组的便携路径 => 同一路径优先当前服，再比较导入时间。
func ReadModImportDisplayMeta(serverURL string) map[string]ModImportDisplayMeta {
	result := make(map[string]ModImportDisplayMeta)
	path, err := importIndex()
	if err != nil {
		return result
	}
	idx := ImportIndex{path: path}
	if idx.CheckModImportsReady() != nil {
		return result
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return result
	}
	data, err := os.ReadFile(path)
	var records []storedImport
	if err != nil || json.Unmarshal(data, &records) != nil || idx.CheckModImportsReady() != nil {
		return result
	}
	current, _ := utils.NormalizeHTTPBaseURL(serverURL)
	appData := filepath.Dir(filepath.Dir(path))
	for _, record := range records {
		if record.ResourceType != "mod" || len(record.TargetPaths) != 1 {
			continue
		}
		paths, err := recordPaths(record.LocalImportRecord, appData)
		if err != nil {
			continue
		}
		record.TargetPaths = paths
		if len(record.TargetIDs) > 0 && !record.sameObjects(paths) {
			continue
		}
		key := strings.ToLower(paths[0])
		record.ServerURL, _ = utils.NormalizeHTTPBaseURL(record.ServerURL)
		match := current != "" && record.belongsToServer(current)
		importedAt, _ := time.Parse(time.RFC3339Nano, record.ImportedAt)
		if old, ok := result[key]; ok {
			if (old.currentServer && !match) || (old.currentServer == match && !importedAt.After(old.importedAt)) {
				continue
			}
		}
		result[key] = ModImportDisplayMeta{
			Title: record.Title, VersionLabel: record.VersionLabel, Author: record.Author, Summary: record.Summary,
			currentServer: match, importedAt: importedAt,
		}
	}
	return result
}

// ApplyModImportDisplayMeta 职责：为无根清单的模组合集补齐名称、版本、发布者和简介。使用：列表过滤、详情转换和创作台快选前调用。
// 边界：每批扫描最多读取一次索引；路径无效或未命中时保留扫描值，始终保留资源 ID、库路径及原始清单。
func ApplyModImportDisplayMeta(resources []environment.ModResource, serverURL string) {
	var meta map[string]ModImportDisplayMeta
	resolver := environment.Resolver{}
	for i := range resources {
		resource := &resources[i]
		if resource.ModPackage == nil || !resource.ModPackage.IsMultiMod || len(resource.Manifest) != 0 {
			continue
		}
		if meta == nil {
			meta = ReadModImportDisplayMeta(serverURL)
			if len(meta) == 0 {
				return
			}
		}
		path, err := resolver.ResolveLibraryPath("mod", resource.LibraryPath)
		if err != nil {
			continue
		}
		display, ok := meta[strings.ToLower(path)]
		if !ok {
			continue
		}
		if strings.TrimSpace(display.Title) != "" {
			resource.Name = display.Title
		}
		if resource.Version == "" && strings.TrimSpace(display.VersionLabel) != "" {
			resource.Version = display.VersionLabel
		}
		if author := strings.TrimSpace(display.Author); resource.Author == "" && author != "" {
			resource.Author = author
		}
		if summary := strings.TrimSpace(display.Summary); resource.Description == "" && summary != "" {
			resource.Description = summary
		}
	}
}

// readRecords 职责：从磁盘加载全部服务器的记录；使用：持锁读改写；边界：损坏索引不能当成空库覆盖。
func readRecords(path string) ([]storedImport, error) {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("市场导入记录不是普通文件")
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取市场导入记录失败：%w", err)
	}
	var records []storedImport
	if json.Unmarshal(data, &records) != nil || records == nil {
		return nil, fmt.Errorf("市场导入记录损坏，请检查 imports.json")
	}
	seen := make(map[string]bool, len(records))
	for i := range records {
		row := &records[i]
		server, err := utils.NormalizeHTTPBaseURL(row.ServerURL)
		row.ServerURL = server
		// 历史歧义行继续保留目录占位，可以和同字面地址的明确登记共存。
		key := fmt.Sprintf("%s#%d/%t", row.ServerURL, row.ResourceID, row.ambiguousModServer())
		if err != nil || row.ResourceID == 0 || !ValidKind(row.ResourceType) || row.VersionNumber < 0 || len(row.TargetPaths) == 0 || seen[key] {
			return nil, fmt.Errorf("市场导入记录不完整或重复，请检查 imports.json")
		}
		if len(row.TargetIDs) != 0 && (len(row.TargetIDs) != len(row.TargetPaths) || slices.Contains(row.TargetIDs, "")) {
			return nil, fmt.Errorf("市场导入记录的文件凭据不完整，请检查 imports.json")
		}
		for _, digest := range []string{row.SHA256, row.TreeSHA256, row.ModTreeProof} {
			if digest != "" {
				if raw, err := hex.DecodeString(digest); err != nil || len(raw) != sha256.Size {
					return nil, fmt.Errorf("市场导入记录的指纹无效，请检查 imports.json")
				}
			}
		}
		seen[key] = true
	}
	return records, nil
}

// prepareRecordFile 职责：预检现有索引替换权限并预留同卷提交文件。使用：市场写入前和索引同步时调用。边界：不修改已有索引。
func prepareRecordFile(path string) (*os.File, error) {
	if err := prepareRecordDirectory(path, checkIndexAccess); err != nil {
		return nil, err
	}
	return os.CreateTemp(filepath.Dir(path), ".imports-*.tmp")
}

// prepareRecordDirectory 职责：确保索引位置可创建或可替换；使用：创建任何待写索引或社区模组暂存前；边界：只检查权限并准备索引目录。
func prepareRecordDirectory(path string, checkAccess func(string) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
			return fmt.Errorf("导入索引不是可写的普通文件")
		}
		if err := checkAccess(path); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// writeRecords 职责：原子提交完整索引。使用：优先使用预留的同目录临时文件。边界：失败保留已有索引。
func writeRecords(path string, records []storedImport, file *os.File) error {
	if file == nil {
		var err error
		file, err = prepareRecordFile(path)
		if err != nil {
			return err
		}
	}
	err := json.NewEncoder(file).Encode(records)
	if err == nil {
		err = file.Sync()
	}
	err = errors.Join(err, file.Close())
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(file.Name()))
	}
	return nil
}

// importTargetExists 职责：核验单个导入目标；使用：扫描普通文件、模组目录及多层合集；边界：跳过链接，读取失败不能推断用户已删除。
func importTargetExists(r LocalImportRecord, path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if r.ResourceType == "mod" {
		if !info.IsDir() {
			return false, nil
		}
		dir, err := os.Open(path)
		if err != nil {
			return false, err
		}
		defer dir.Close()
		_, err = dir.ReadDir(1)
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return err == nil, err
	}
	if r.ResourceType == "blueprint" && strings.EqualFold(filepath.Ext(r.FileName), ".zip") {
		if !info.IsDir() {
			return false, nil
		}
		found := false
		err := filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if entry.Type().IsRegular() && strings.EqualFold(filepath.Ext(entry.Name()), ".txt") {
				found = true
				return filepath.SkipAll
			}
			return nil
		})
		return found, err
	}
	return info.Mode().IsRegular() && ValidExtension(r.ResourceType, filepath.Ext(path)) && !strings.EqualFold(filepath.Ext(path), ".zip"), nil
}

// liveImportPaths 职责：返回实际存在的副本；使用：索引持久化和读取；边界：便携库的相对路径只在当前 appData 内解析。
func liveImportPaths(r LocalImportRecord, appData string) ([]string, error) {
	paths, err := recordPaths(r, appData)
	if err != nil {
		return nil, err
	}
	live := paths[:0]
	for _, path := range paths {
		ok, err := importTargetExists(r, path)
		if err != nil {
			return nil, err
		}
		if ok {
			live = append(live, path)
		}
	}
	return live, nil
}

// matchesModCopy 职责：核验市场记录对应的完整模组副本；使用：投影已导入状态和同版复用；边界：旧索引可凭内容只读匹配。
func (row storedImport) matchesModCopy(paths []string) bool {
	row.TargetPaths = paths
	if len(paths) != 1 || len(row.TargetIDs) > 0 && !row.sameObjects(paths) {
		return false
	}
	if row.ModTreeProof != "" {
		entries, err := tree.Capture(context.Background(), paths[0])
		return err == nil && len(entries) > 0 && modTreeProof(entries) == row.ModTreeProof
	}
	return row.CheckIntegrity() == nil
}

// SaveImportRecord 职责：兼容旧版单独登记已存在副本。使用：只有真实导入计划通过 Commit 才可授予替换权。
// 边界：独立登记不认领已有文件，不接受缺失或内容不同的副本。
func SaveImportRecord(record LocalImportRecord) error {
	if !ValidKind(record.ResourceType) || len(record.TargetPaths) == 0 {
		return fmt.Errorf("市场导入记录无效")
	}
	return WithImportIndex(record.ServerURL, record.ResourceID, func(idx *ImportIndex) error {
		paths, err := recordPaths(record, filepath.Dir(filepath.Dir(idx.path)))
		if err != nil {
			return err
		}
		record.TargetPaths = paths
		if record.directory() {
			if record.TreeSHA256 == "" {
				record.TreeSHA256, err = HashImportTree(paths[0])
			}
		} else if record.SHA256 == "" {
			record.SHA256, err = FileSHA256(paths[0])
		}
		if err != nil {
			return err
		}
		if err := record.CheckIntegrity(); err != nil {
			return err
		}
		return idx.save(record, nil, "", "")
	})
}

// SyncAllImportRecords 职责：启动时同步全服索引。使用：静默剔除全部副本均已移除的记录。边界：不移动或删除资源。
func SyncAllImportRecords() error {
	_, err := syncRecords("")
	return err
}

// SyncImportRecords 职责：返回当前服务器实际存在的资源。使用：市场列表和详情。边界：保留手改记录供导入时保护原件。
func SyncImportRecords(serverURL string) ([]LocalImportRecord, error) {
	server, err := utils.NormalizeHTTPBaseURL(serverURL)
	if err != nil {
		return nil, err
	}
	return syncRecords(server)
}

// syncRecords 职责：统一处理启动对账和按服读取。使用：与导入事务共用记录锁。边界：缺少部分镜像时保留原始清单，不能缩减后当成完整副本。
func syncRecords(server string) ([]LocalImportRecord, error) {
	path, err := importIndex()
	if err != nil {
		return nil, err
	}
	recordsMu.Lock()
	defer recordsMu.Unlock()
	records, err := readRecords(path)
	if err != nil {
		return nil, err
	}
	pendingModRecovery := (&ImportIndex{path: path}).CheckModImportsReady()
	current := make([]LocalImportRecord, 0)
	keep := records[:0]
	for _, row := range records {
		if server == "" || row.belongsToServer(server) {
			view := row.LocalImportRecord
			if row.ResourceType == "mod" {
				// 缺失、换成手工副本或尚未恢复的项目仍保留原登记，但不能算作已导入。
				keep = append(keep, row)
				if server != "" && pendingModRecovery == nil {
					paths, err := recordPaths(view, filepath.Dir(filepath.Dir(path)))
					if err == nil && row.matchesModCopy(paths) {
						view.TargetPaths = paths
						// 客户端的已导入状态按小写服务器地址核对，磁盘归属使用原始规范地址。
						view.ServerURL = strings.ToLower(view.ServerURL)
						current = append(current, view)
					}
				}
				continue
			}
			live, err := liveImportPaths(view, filepath.Dir(filepath.Dir(path)))
			if err != nil {
				return nil, err
			}
			if len(live) == 0 {
				continue
			}
			if server != "" && len(live) == len(row.TargetPaths) {
				view.TargetPaths = live
				view.ServerURL = strings.ToLower(view.ServerURL)
				current = append(current, view)
			}
		}
		keep = append(keep, row)
	}
	if len(keep) != len(records) && pendingModRecovery == nil {
		if err := writeRecords(path, keep, nil); err != nil {
			return nil, err
		}
	}
	return current, nil
}
