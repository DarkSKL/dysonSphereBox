package environment

// 文件职责：扫描机甲游戏目录、机甲镜像与球壳库，并按稳定编号定位资源。
// 使用：环境列表、概览计数、快照删除和市场候选共用。
// 边界：外部编号不参与路径拼接，扫描不跟随链接、创建目录或迁移旧蓝图。

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"DysonSphereBox/helper/sphereblueprint"
)

// ManagedAsset 职责：表示机甲或球壳的一条本地记录；使用：本机列表；边界：实际路径仅供已扫描的本地操作使用。
type ManagedAsset struct {
	// ID 职责：定位条目；使用：按编号操作；边界：不同目录或不同来源的文件不能混用。
	ID string `json:"id"`
	// Name 职责：展示名；使用：本机列表、搜索和发布；边界：去掉扩展名。
	Name string `json:"name"`
	// DisplayName 职责：保留机甲内部名称；使用：搜索与卡片标题；边界：旧机甲或无名称时省略。
	DisplayName string `json:"displayName,omitempty"`
	// ThumbnailDataURL 职责：提供内嵌缩略图；使用：本机机甲列表；边界：无图或图片损坏时省略。
	ThumbnailDataURL string `json:"thumbnailDataUrl,omitempty"`
	// FileName 职责：展示原始文件名；使用：导入冲突提示；边界：不包含目录。
	FileName string `json:"fileName"`
	// RelativePath 职责：相对所在根的路径；使用：区分同名文件；边界：不用于接收外部操作目标。
	RelativePath string `json:"relativePath"`
	// Source 职责：显示文件归属；使用：标识游戏、镜像或两者；边界：仅同内容合并为 both。
	Source string `json:"source"`
	// SizeBytes 职责：标明文件长度；使用：列表展示；边界：不表示可用配额。
	SizeBytes int64 `json:"sizeBytes"`
	// LastModifiedAt 职责：记录修改时间；使用：按时间倒序；边界：统一使用 UTC 的 RFC3339 时间。
	LastModifiedAt string `json:"lastModifiedAt"`
	// path、mirror 职责：保存扫描所得路径；使用：读取和移入快照；边界：只有双份相同时才附带镜像。
	path, mirror string
}

// NormalizeShellCode 职责：清理并解析球壳编码；使用：导入、复制和市场内联码；边界：允许 UTF-8 BOM，损坏编码不得入库。
func NormalizeShellCode(code string) (string, error) {
	code, err := normalizeShellText(code)
	if err != nil {
		return "", err
	}
	if _, err := sphereblueprint.Parse(code); err != nil {
		return "", fmt.Errorf("无法解析球壳蓝图：%w", err)
	}
	return code, nil
}

// normalizeShellText 职责：规范球壳文本外层；使用：列表和预览入口；边界：只校验文本，既有损坏文件仍可在列表管理。
func normalizeShellText(code string) (string, error) {
	if len(code) > sphereblueprint.MaxTextBytes {
		return "", fmt.Errorf("球壳蓝图文本超过 %d MiB", sphereblueprint.MaxTextBytes>>20)
	}
	code = stripUTF8BOMAndSpace(code)
	payload, ok := strings.CutPrefix(code, "DYBP:")
	if !ok || strings.TrimSpace(payload) == "" || !utf8.ValidString(code) || strings.ContainsRune(code, 0) {
		return "", fmt.Errorf("球壳必须是以 DYBP: 开头的有效 UTF-8 文本")
	}
	return code, nil
}

// ReadShellFile 职责：读取并验证单个球壳文件；使用：文件入库和市场预检；边界：仅接受可解析的普通 .txt 文件。
func ReadShellFile(path string) (string, error) {
	code, err := readShellTextFile(path)
	if err != nil {
		return "", err
	}
	return NormalizeShellCode(code)
}

// readShellTextFile 职责：有界读取球壳文本；使用：扫描和预览；边界：预览器按需解析，不在扫描时解压正文。
func readShellTextFile(path string) (string, error) {
	if err := checkAssetFile(path, ".txt"); err != nil {
		return "", err
	}
	code, err := readBlueprintResourceText(path, true)
	if err != nil {
		return "", err
	}
	return normalizeShellText(code)
}

// checkAssetFile 职责：校验本机文件来源；使用：批量导入与单文件复核；边界：仅允许无穿越分段的绝对普通文件路径。
func checkAssetFile(path, ext string) error {
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != filepath.FromSlash(path) || !filepath.IsLocal(name) ||
		strings.ContainsAny(name, `<>:"/\|?*`) || !strings.EqualFold(filepath.Ext(name), ext) || len(name) <= len(ext) {
		return fmt.Errorf("请选择有效的 %s 文件", ext)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return fmt.Errorf("文件不存在、为空或不是普通文件：%s", name)
	}
	return nil
}

// ScanManagedAssets 职责：按来源合并资源；使用：本机列表和候选；边界：相对路径相同且内容一致的机甲才合并，异内容保留两个独立编号。
// 逻辑流：验证类型 => 扫描游戏目录和本地库 => 筛选普通文件与合法球壳 => 合并完全相同的镜像。
func ScanManagedAssets(kind, keyword string) ([]ManagedAsset, error) {
	return scanManagedAssets(kind, keyword, "")
}

// scanManagedAssets 职责：统一列表与单项复核；使用：详情只读取编号匹配的文件及其同名镜像；边界：编号只参与比较，路径全部来自本地扫描。
func scanManagedAssets(kind, keyword, targetID string) ([]ManagedAsset, error) {
	if kind != "mecha" && kind != "shell" {
		return nil, fmt.Errorf("资源类型无效")
	}
	resolver := Resolver{}
	library, err := resolver.LibraryRoot(kind + "s")
	if err != nil {
		return nil, err
	}
	items := []ManagedAsset{}
	gameIndex := map[string]int{}
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	ext := ".txt"
	var gameRoot RootResolution
	if kind == "mecha" {
		ext = ".mecha"
		gameRoot = resolver.ResolveMechaRoot()
	}
	scan := func(root, source string) error {
		if root == "" {
			return nil
		}
		if _, err := os.Lstat(root); os.IsNotExist(err) {
			return nil
		}
		return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if path != root && isCommonTemporaryEnvironmentDir(entry.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if path == root || !entry.Type().IsRegular() || !strings.EqualFold(filepath.Ext(entry.Name()), ext) {
				return nil
			}
			name := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
			if name == "" {
				return nil
			}
			relative, err := filepath.Rel(root, path)
			if err != nil || !filepath.IsLocal(relative) {
				return fmt.Errorf("资源路径越界")
			}
			id := stableIDFromPath(kind+"_"+source, path)
			if targetID != "" && id != targetID {
				// 机甲的列表身份由游戏文件和同相对路径的镜像共同决定，不能跳过其中一侧。
				if kind != "mecha" || !gameRoot.Exists {
					return nil
				}
				counterpart, otherSource := library, "library"
				if source == "library" {
					counterpart, otherSource = gameRoot.Path, "game"
				}
				if stableIDFromPath(kind+"_"+otherSource, filepath.Join(counterpart, relative)) != targetID {
					return nil
				}
			}
			info, err := entry.Info()
			if err != nil || info.Size() == 0 || !info.Mode().IsRegular() {
				return nil
			}
			// 读取失败不隐藏本机条目，详情请求再向用户解释错误。
			var header MechaHeader
			if kind == "mecha" {
				header, _ = ParseMechaHeader(path)
			}
			if !strings.Contains(strings.ToLower(name), keyword) && !strings.Contains(strings.ToLower(header.DisplayName), keyword) {
				return nil
			}
			if kind == "shell" {
				if _, err := readShellTextFile(path); err != nil {
					return nil
				}
			}
			key := strings.ToLower(filepath.ToSlash(relative))
			if index, ok := gameIndex[key]; ok && source == "library" && items[index].SizeBytes == info.Size() {
				game := &items[index]
				if strings.EqualFold(game.path, path) {
					return nil
				}
				a, _, aErr := HashFile(game.path)
				b, _, bErr := HashFile(path)
				if aErr == nil && bErr == nil && a == b {
					game.Source = "both"
					game.mirror = path
					return nil
				}
			}
			if source == "game" {
				gameIndex[key] = len(items)
			}
			items = append(items, ManagedAsset{ID: id, Name: name, FileName: entry.Name(),
				DisplayName: header.DisplayName, ThumbnailDataURL: header.ThumbnailDataURL,
				Source: source, RelativePath: filepath.ToSlash(relative), SizeBytes: info.Size(), LastModifiedAt: info.ModTime().UTC().Format(time.RFC3339), path: path})
			return nil
		})
	}
	if gameRoot.Exists {
		if err := scan(gameRoot.Path, "game"); err != nil {
			return nil, err
		}
	}
	if err := scan(library, "library"); err != nil {
		return nil, err
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].LastModifiedAt > items[j].LastModifiedAt })
	return items, nil
}

// findManagedAsset 职责：在当前目录重新匹配编号；使用：复制和删除；边界：未知或已失效的编号直接拒绝。
func findManagedAsset(kind, id string) (ManagedAsset, error) {
	if !strings.HasPrefix(id, kind+"_") {
		return ManagedAsset{}, fmt.Errorf("本机资源编号无效")
	}
	items, err := scanManagedAssets(kind, "", id)
	if err != nil {
		return ManagedAsset{}, err
	}
	for _, item := range items {
		if item.ID == id {
			return item, nil
		}
	}
	return ManagedAsset{}, fmt.Errorf("未找到本机资源，请刷新列表")
}

// LoadMechaPreviewByID 职责：按扫描编号读取完整机甲；使用：环境预览服务；边界：只使用本轮扫描得到的内部路径，不接受磁盘地址。
func LoadMechaPreviewByID(id string) (ManagedAsset, MechaAppearance, error) {
	item, err := findManagedAsset("mecha", id)
	if err != nil {
		return ManagedAsset{}, MechaAppearance{}, err
	}
	preview, err := ParseMechaFile(item.path)
	if err != nil {
		return ManagedAsset{}, MechaAppearance{}, err
	}
	item.DisplayName, item.ThumbnailDataURL = preview.DisplayName, preview.ThumbnailDataURL
	return item, preview, nil
}

// LoadShellPreviewByID 职责：按编号复核球壳并读取编码；使用：本机预览与复制；边界：完整结构校验由预览服务调用原版解析器。
func LoadShellPreviewByID(id string) (ManagedAsset, string, error) {
	item, err := findManagedAsset("shell", id)
	if err != nil {
		return ManagedAsset{}, "", err
	}
	code, err := readShellTextFile(item.path)
	return item, code, err
}

// ShellCode 职责：按当前球壳库编号读取编码；使用：本机复制；边界：不接受前端文件路径。
func ShellCode(id string) (string, error) {
	_, code, err := LoadShellPreviewByID(id)
	if err != nil {
		return "", err
	}
	return NormalizeShellCode(code)
}
