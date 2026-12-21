package environment

// 文件职责：在蓝图库边界内验证并分层导入市场蓝图合集。
// 使用：环境管理服务传入已校验的 ZIP 和本机蓝图库根。
// 边界：仅提交完整文件树，不写游戏目录，不覆盖已有资源。

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"DysonSphereBox/helper/modDependence/fileops"
)

// extractZipFile 将蓝图合集单文件写入隔离暂存目录并限制正文大小。
// 职责：复用合集专属的 2 MiB 单文件上限，同时拒绝符号链接和不安全父目录。
// 使用：importBlueprintPack 在已完成中央目录预检后调用。
// 边界：不负责整包条目计数和总量预检，调用方必须先调用 packFiles。
func extractZipFile(file *zip.File, targetPath string, limit int64) error {
	if file.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("蓝图合集含符号链接条目: %s", file.Name)
	}
	if err := fileops.EnsureSafeDirectory(filepath.Dir(targetPath), filepath.Dir(targetPath)); err != nil {
		return err
	}
	if info, err := os.Lstat(targetPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("蓝图目标文件不能是符号链接: %s", targetPath)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	source, err := file.Open()
	if err != nil {
		return fmt.Errorf("打开蓝图条目失败: %w", err)
	}
	defer source.Close()
	target, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("创建蓝图目标文件失败: %w", err)
	}
	written, copyErr := io.Copy(target, io.LimitReader(source, limit+1))
	closeErr := target.Close()
	if copyErr != nil {
		return fmt.Errorf("复制蓝图条目失败: %w", copyErr)
	}
	if written > limit {
		return fmt.Errorf("蓝图文件解压大小超过上限 %d MiB", limit>>20)
	}
	if closeErr != nil {
		return fmt.Errorf("关闭蓝图目标文件失败: %w", closeErr)
	}
	return nil
}

// BlueprintPackResult 职责：交付实际入库位置；使用：导入提示和定位；边界：成功后才返回。
type BlueprintPackResult struct {
	// Count 职责：已导入数量；使用：完成提示；边界：忽略元数据和目录。
	Count int `json:"count"`
	// FolderName 职责：最终目录名；使用：列表定位；边界：可能含避重后缀。
	FolderName string `json:"folderName"`
	// FolderPath 职责：本机目录；使用：打开蓝图库；边界：不发往服务器。
	FolderPath string `json:"folderPath"`
}

// packTitle 职责：净化不可信资源名；使用：建立一级文件夹；边界：拒绝设备名、临时目录和空名。
func packTitle(title string) string {
	name := strings.Trim(strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, title), ". ")
	if chars := []rune(name); len(chars) > 80 {
		name = strings.TrimRight(string(chars[:80]), ". ")
	}
	if name == "" || !filepath.IsLocal(name) || isTemporaryEnvironmentDir(name) {
		return "蓝图合集"
	}
	return name
}

// packEntryPath 职责：规范分隔符并拒绝危险路径；使用：检查所有条目；边界：先检查原始分段再拼接，防止路径清理掩盖穿越。
func packEntryPath(file *zip.File) (string, error) {
	name := strings.TrimSuffix(strings.ReplaceAll(file.Name, "\\", "/"), "/")
	if !fs.ValidPath(name) || name == "." || !filepath.IsLocal(filepath.FromSlash(name)) || (!file.Mode().IsRegular() && !file.Mode().IsDir()) || file.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("蓝图合集含非法路径或链接")
	}
	for _, part := range strings.Split(name, "/") {
		if strings.ContainsAny(part, `<>:"|?*`) || strings.TrimRight(part, ". ") != part || strings.IndexFunc(part, func(r rune) bool { return r < 32 }) >= 0 || isTemporaryEnvironmentDir(part) {
			return "", fmt.Errorf("蓝图合集含非法文件名")
		}
	}
	return name, nil
}

// packFiles 职责：预检整个中央目录；使用：创建临时目录前调用；边界：未通过检查时不展开任何文件。
func packFiles(files []*zip.File) (map[string]*zip.File, error) {
	if len(files) > 500 {
		return nil, fmt.Errorf("蓝图合集超过 500 个条目")
	}
	entries := make(map[string]*zip.File)
	var total uint64
	seen := make(map[string]bool)
	for _, file := range files {
		name, err := packEntryPath(file)
		if err != nil {
			return nil, err
		}
		if file.FileInfo().IsDir() || strings.HasPrefix(name, "__MACOSX/") {
			continue
		}
		if !strings.EqualFold(filepath.Ext(name), ".txt") || seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("蓝图合集仅接受路径唯一的 .txt 文件")
		}
		seen[strings.ToLower(name)] = true
		if file.UncompressedSize64 > 2<<20 || total+file.UncompressedSize64 > 128<<20 {
			return nil, fmt.Errorf("蓝图合集解压体积超限")
		}
		total += file.UncompressedSize64
		entries[name] = file
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("蓝图合集未包含可导入的 .txt 文件")
	}
	return entries, nil
}

// ValidateBlueprintPack 职责：复用整合包安全目录检查；使用：蓝图 ZIP 发布前；边界：不展开文件，导入时仍完整检查正文。
func ValidateBlueprintPack(path string) error {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("蓝图整合包损坏")
	}
	defer reader.Close()
	_, err = packFiles(reader.File)
	return err
}

// ImportBlueprintPack 职责：验证 ZIP 并按子目录入库；使用：环境服务和临时目录测试；边界：最多 500 条、总计 128 MiB、单文件 2 MiB。
// 逻辑流：检查目录和容量 => 有界解压至隔离目录 => 校验文本并复用单文件入库 => 原子提交完整目录。
func ImportBlueprintPack(root, archive, title string) (BlueprintPackResult, error) {
	return importBlueprintPack(root, archive, title, "")
}

// ImportBlueprintPackToFolder 按指定目录名导入蓝图合集。
// 职责：在调用方已回收旧目录后复用原目录名；使用：市场精准更新；边界：目标目录必须为空缺，仍执行完整 ZIP 和正文校验。
func ImportBlueprintPackToFolder(root, archive, folderName string) (BlueprintPackResult, error) {
	return importBlueprintPack(root, archive, folderName, folderName)
}

func importBlueprintPack(root, archive, title, forcedFolder string) (BlueprintPackResult, error) {
	var result BlueprintPackResult
	if !strings.EqualFold(filepath.Ext(archive), ".zip") || root == "" {
		return result, fmt.Errorf("请选择蓝图合集 ZIP 文件")
	}
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return result, fmt.Errorf("蓝图合集损坏")
	}
	defer reader.Close()
	entries, err := packFiles(reader.File)
	if err != nil {
		return result, err
	}
	if err = os.MkdirAll(root, 0755); err != nil {
		return result, err
	}
	stage, err := os.MkdirTemp(root, ".dsbox-write-pack-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(stage)
	raw, ready := filepath.Join(stage, "raw"), filepath.Join(stage, "ready")
	for name, file := range entries {
		path := filepath.Join(raw, filepath.FromSlash(name))
		if !fileops.IsSubPath(raw, path) {
			return result, fmt.Errorf("蓝图路径越界")
		}
		if err := extractZipFile(file, path, 2<<20); err != nil {
			return result, err
		}
		data, err := os.ReadFile(path)
		if err != nil || uint64(len(data)) != file.UncompressedSize64 || !utf8.Valid(data) || len(bytes.TrimSpace(data)) == 0 || bytes.ContainsRune(data, 0) {
			return result, fmt.Errorf("合集中的蓝图必须为非空 UTF-8 文本")
		}
		dir := filepath.Join(ready, filepath.Dir(filepath.FromSlash(name)))
		if _, err := ImportFilesIntoRootSafely([]string{path}, dir); err != nil {
			return result, err
		}
	}
	base := packTitle(title)
	if forcedFolder != "" {
		base = packTitle(forcedFolder)
	}
	for i := 0; i < 100; i++ {
		name := base
		if i > 0 && forcedFolder == "" {
			name = fmt.Sprintf("%s-%s-%d", base, time.Now().Format("20060102-150405"), i)
		}
		dest := filepath.Join(root, name)
		if _, err := os.Lstat(dest); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return result, err
		}
		if err := os.Rename(ready, dest); err != nil {
			if _, existsErr := os.Lstat(dest); existsErr == nil {
				continue
			}
			return result, err
		}
		return BlueprintPackResult{Count: len(entries), FolderName: name, FolderPath: dest}, nil
	}
	return result, fmt.Errorf("蓝图库存在过多同名目录")
}
