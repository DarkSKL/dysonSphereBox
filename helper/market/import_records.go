package market

// 文件职责：保存市场导入记录并按文件系统现状清理失效条目。
// 使用：导入完成后登记，市场激活或打开详情时核验当前服务器的记录。
// 边界：只改写便携库中的索引，不依据索引删除、移动或重写任何资源。

import (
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
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("目录树包含符号链接")
		}
		if entry.Type().IsRegular() {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			hash, err := hashImportFile(path)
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

func hashImportFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// MatchesVersion 职责：比较本机和远端版本；使用：判断能否复用已解压内容；边界：缺少摘要时只比序号。
func (r LocalImportRecord) MatchesVersion(number int, digest string) bool {
	return r.VersionNumber == number && (r.SHA256 == "" || digest == "" || strings.EqualFold(r.SHA256, digest))
}

// recordsMu 职责：保护索引读改写；使用：所有服务器共用一把锁；边界：锁内不下载或导入文件。
var recordsMu sync.Mutex

// importIndex 职责：定位便携库索引；使用：统一读取与提交路径；边界：查询不会创建目录。
func importIndex() (string, error) {
	return (environment.Resolver{}).LibraryRoot("market", "imports.json")
}

// readRecords 职责：从磁盘加载全部服务器的记录；使用：持锁读改写；边界：损坏索引不能当成空库覆盖。
func readRecords(path string) ([]LocalImportRecord, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取市场导入记录失败：%w", err)
	}
	var records []LocalImportRecord
	if json.Unmarshal(data, &records) != nil || records == nil {
		return nil, fmt.Errorf("市场导入记录损坏，请检查 imports.json")
	}
	return records, nil
}

// writeRecords 职责：原子提交完整索引；使用：同目录临时文件写完再替换；边界：失败保留已有索引。
func writeRecords(path string, records []LocalImportRecord) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".imports-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(records)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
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
	var live []string
	for _, path := range r.TargetPaths {
		if !filepath.IsAbs(path) {
			if !filepath.IsLocal(path) {
				continue
			}
			path = filepath.Join(appData, path)
		}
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

// SaveImportRecord 职责：提交最近一次入库证据；使用：环境服务成功后调用；边界：非库内游戏路径保持绝对地址，便携库内路径随应用移动。
func SaveImportRecord(record LocalImportRecord) error {
	server, err := utils.NormalizeHTTPBaseURL(record.ServerURL)
	if err != nil || record.ResourceID == 0 || !ValidKind(record.ResourceType) {
		return fmt.Errorf("市场导入记录无效")
	}
	record.ServerURL = strings.ToLower(server)
	record.ImportedAt = time.Now().UTC().Format(time.RFC3339Nano)
	path, err := importIndex()
	if err != nil {
		return err
	}
	recordsMu.Lock()
	defer recordsMu.Unlock()
	records, err := readRecords(path)
	if err != nil {
		return err
	}
	appData := filepath.Dir(filepath.Dir(path))
	record.TargetPaths, err = liveImportPaths(record, appData)
	if err != nil {
		return err
	}
	if len(record.TargetPaths) == 0 {
		return fmt.Errorf("找不到已导入的本机资源")
	}
	if record.SHA256 == "" && record.ResourceType != "mod" && !(record.ResourceType == "blueprint" && strings.EqualFold(filepath.Ext(record.FileName), ".zip")) && len(record.TargetPaths) > 0 {
		if info, statErr := os.Lstat(record.TargetPaths[0]); statErr == nil && info.Mode().IsRegular() {
			if digest, _, hashErr := environment.HashFile(record.TargetPaths[0]); hashErr == nil {
				record.SHA256 = digest
			}
		}
	}
	if record.ResourceType == "mod" || (record.ResourceType == "blueprint" && strings.EqualFold(filepath.Ext(record.FileName), ".zip")) {
		if tree, hashErr := HashImportTree(record.TargetPaths[0]); hashErr == nil {
			record.TreeSHA256 = tree
		}
	}
	for i, target := range record.TargetPaths {
		if relative, err := filepath.Rel(appData, target); err == nil && filepath.IsLocal(relative) {
			record.TargetPaths[i] = relative
		}
	}
	for i, item := range records {
		if item.ServerURL == record.ServerURL && item.ResourceID == record.ResourceID {
			records[i] = record
			return writeRecords(path, records)
		}
	}
	return writeRecords(path, append(records, record))
}

// SyncAllImportRecords 职责：静默核验全部服务器的导入索引；使用：应用启动对账；边界：只改写索引，不移动或删除资源文件。
func SyncAllImportRecords() error {
	path, err := importIndex()
	if err != nil {
		return err
	}
	recordsMu.Lock()
	defer recordsMu.Unlock()
	records, err := readRecords(path)
	if err != nil {
		return err
	}
	appData := filepath.Dir(filepath.Dir(path))
	keep := records[:0]
	changed := false
	for _, record := range records {
		live, liveErr := liveImportPaths(record, appData)
		if liveErr != nil {
			return liveErr
		}
		if len(live) == 0 {
			changed = true
			continue
		}
		for i := range live {
			if relative, relErr := filepath.Rel(appData, live[i]); relErr == nil && filepath.IsLocal(relative) {
				live[i] = relative
			}
		}
		if len(live) != len(record.TargetPaths) || !slices.Equal(live, record.TargetPaths) {
			changed = true
		}
		record.TargetPaths = live
		keep = append(keep, record)
	}
	if changed || len(keep) != len(records) {
		return writeRecords(path, keep)
	}
	return nil
}

// SyncImportRecords 职责：同步当前服务器的本机导入记录；使用：列表、详情和页面恢复；边界：所有副本均已移除才剔除，其他服务器记录不参与扫描。
func SyncImportRecords(serverURL string) ([]LocalImportRecord, error) {
	server, err := utils.NormalizeHTTPBaseURL(serverURL)
	if err != nil {
		return nil, err
	}
	server = strings.ToLower(server)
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
	current := make([]LocalImportRecord, 0)
	keep := records[:0]
	for _, record := range records {
		if record.ServerURL == server {
			live, err := liveImportPaths(record, filepath.Dir(filepath.Dir(path)))
			if err != nil {
				return nil, err
			}
			if len(live) == 0 {
				continue
			}
			view := record
			view.TargetPaths = live
			current = append(current, view)
		}
		keep = append(keep, record)
	}
	if len(keep) != len(records) {
		if err := writeRecords(path, keep); err != nil {
			return nil, err
		}
	}
	return current, nil
}
