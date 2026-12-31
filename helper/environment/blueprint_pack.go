package environment

// 文件职责：在蓝图库边界内验证并分层导入市场蓝图合集。
// 使用：环境管理服务传入已校验的 ZIP 和本机蓝图库根。
// 边界：仅提交完整文件树，不写游戏目录，不覆盖已有资源。

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/fileops"
)

// blueprintPackFileLimit 职责：限制单个合集成员正文；使用：目录表和解压读取；边界：仅适用于任务中的 ZIP 合集。
const blueprintPackFileLimit = 2 << 20

// readBlueprintPackEntry 职责：有界读取并校验合集成员；使用：目录表预检通过后的发布检查与本机入库。
// 边界：每次只保留一个成员，普通说明可保存，声明为蓝图的无效编码会使整包失败。
func readBlueprintPackEntry(file *zip.File) (text, kind string, err error) {
	source, err := file.Open()
	if err != nil {
		return "", "", err
	}
	defer source.Close()
	data, err := io.ReadAll(io.LimitReader(source, blueprintPackFileLimit+1))
	if err != nil {
		return "", "", err
	}
	if len(data) > blueprintPackFileLimit || uint64(len(data)) != file.UncompressedSize64 {
		return "", "", fmt.Errorf("蓝图文件解压体积不符或超过 2 MiB")
	}
	text = string(data)
	kind, err = ValidateBlueprintText(text)
	if err != nil {
		return "", "", err
	}
	return text, kind, nil
}

// BlueprintPackResult 职责：交付实际入库位置；使用：导入提示和定位；边界：成功后才返回。
type BlueprintPackResult struct {
	// Count 职责：记录可解析的蓝图数量；使用：完成提示；边界：普通说明保留原文且不计入。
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
	if name == "" || !filepath.IsLocal(name) || isCommonTemporaryEnvironmentDir(name) {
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
		if strings.ContainsAny(part, `<>:"|?*`) || strings.TrimRight(part, ". ") != part || strings.IndexFunc(part, func(r rune) bool { return r < 32 }) >= 0 || isCommonTemporaryEnvironmentDir(part) {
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
		if file.UncompressedSize64 > blueprintPackFileLimit || total+file.UncompressedSize64 > 128<<20 {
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

// ValidateBlueprintPack 职责：校验目录表和每个成员的正文；使用：蓝图 ZIP 发布前；边界：逐个有界读取，不写入文件。
func ValidateBlueprintPack(path string) error {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("蓝图整合包损坏")
	}
	defer reader.Close()
	entries, err := packFiles(reader.File)
	if err != nil {
		return err
	}
	for name, file := range entries {
		if _, _, err := readBlueprintPackEntry(file); err != nil {
			return fmt.Errorf("蓝图合集中的 %s 无效：%w", name, err)
		}
	}
	return nil
}

// ImportBlueprintPack 职责：验证 ZIP 并按子目录入库；使用：环境服务和临时目录测试；边界：最多 500 条、总计 128 MiB、单文件 2 MiB。
// 逻辑流：检查目录和容量 => 逐个读取并校验文本 => 写入隔离目录 => 原子提交完整目录。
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
	ready := filepath.Join(stage, "ready")
	count := 0
	for name, file := range entries {
		path := filepath.Join(ready, filepath.FromSlash(name))
		if !fileops.IsSubPath(ready, path) {
			return result, fmt.Errorf("蓝图路径越界")
		}
		text, kind, err := readBlueprintPackEntry(file)
		if err != nil {
			return result, fmt.Errorf("蓝图合集中的 %s 无效：%w", name, err)
		}
		if _, err := WriteTextFileIntoRootSafely(filepath.Dir(path), filepath.Base(path), text, false); err != nil {
			return result, err
		}
		if kind != "" {
			count++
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
		if err := fileops.MoveNew(ready, dest); err != nil {
			if forcedFolder == "" && os.IsExist(err) {
				continue
			}
			return result, fmt.Errorf("提交蓝图合集目录失败: %w", err)
		}
		return BlueprintPackResult{Count: count, FolderName: name, FolderPath: dest}, nil
	}
	return result, fmt.Errorf("蓝图库存在过多同名目录")
}
