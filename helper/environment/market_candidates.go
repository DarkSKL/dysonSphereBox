package environment

// 文件职责：从既有环境扫描器投影可发布的资源。
// 使用：资源市场选择蓝图、蓝图目录、模组和游戏存档。
// 边界：不递归追踪链接，不创建缺失的游戏目录，不将绝对路径提交服务器。

import (
	"fmt"
	"os"
	"path/filepath"
)

// LibraryCandidate 职责：表示可上传的本地来源；使用：本地选择和发版；边界：目录在发送前临时打包。
type LibraryCandidate struct {
	// Name 职责：展示名；使用：预填标题；边界：不作为文件路径。
	Name string `json:"name"`
	// Path 职责：实际本地路径；使用：确认上传来源；边界：不参与网络序列化。
	Path string `json:"path"`
	// Size 职责：原始字节数；使用：容量提示；边界：目录显示打包前大小。
	Size int64 `json:"size"`
	// Directory 职责：区分目录；使用：包装 ZIP；边界：仅模组或合集。
	Directory bool `json:"directory"`
}

// MarketCandidates 职责：复用环境扫描；使用：本地快选与上传前比对；边界：仅返回有效的非链接条目。
func MarketCandidates(kind string) ([]LibraryCandidate, error) {
	resolver := Resolver{}
	result := []LibraryCandidate{}
	add := func(name, path string, size int64, dir bool) {
		info, err := os.Lstat(path)
		if err == nil && info.Mode()&os.ModeSymlink == 0 && ((dir && info.IsDir()) || (!dir && info.Mode().IsRegular() && size > 0)) {
			result = append(result, LibraryCandidate{Name: name, Path: path, Size: size, Directory: dir})
		}
	}
	switch kind {
	case "blueprint":
		root, err := resolver.LibraryRoot("blueprints")
		if err != nil {
			return nil, err
		}
		entries, err := ScanBlueprints(root)
		if err != nil {
			return nil, err
		}
		for _, b := range entries {
			path := filepath.Join(root, b.RelativePath)
			if b.Type == "folder" || b.Extension == ".txt" && ReadBlueprintIconHeader(path).BlueprintKind != "sphere" {
				add(b.Name, path, b.SizeBytes, b.Type == "folder")
			}
		}
	case "mod":
		root, err := resolver.LibraryRoot("plugins")
		if err != nil {
			return nil, err
		}
		entries, err := ScanMods(root)
		if err != nil {
			return nil, err
		}
		for _, m := range entries {
			if m.Supported {
				add(m.Name, filepath.Join(root, filepath.Base(m.LibraryPath)), m.SizeBytes, true)
			}
		}
	case "save":
		root := resolver.ResolveSaveRoot()
		if !root.Exists {
			return result, nil
		}
		entries, err := ScanSaves(root.Path)
		if err != nil {
			return nil, err
		}
		for _, save := range entries {
			add(save.Name, filepath.Join(root.Path, save.RelativePath), save.SizeBytes, false)
		}
	case "mecha", "shell":
		entries, err := ScanManagedAssets(kind, "")
		if err != nil {
			return nil, err
		}
		for _, item := range entries {
			add(item.Name, item.path, item.SizeBytes, false)
		}
	default:
		return nil, fmt.Errorf("资源类型无效")
	}
	return result, nil
}
