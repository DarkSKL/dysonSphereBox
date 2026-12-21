package market

// 文件职责：按环境服务的真实入库规则确定名称和目标，隔离同名不同内容的版本。
// 使用：市场下载通过校验后，在环境操作前选定目标。
// 边界：仅重命名本次下载临时区内的来源，不移动、覆盖或清理用户的文件。

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	api "DysonSphereBox/apiDefinition/market"
	env "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/forum"
)

// ImportOwnership 职责：描述旧导入目标的实时归属核验；使用：更新前安全决策；边界：只读磁盘，不删除或修改用户文件。
type ImportOwnership struct {
	Existing []string
	Missing  []string
	Mismatch []string
}

// VerifyImportOwnership 职责：逐一核验旧导入目标指纹；使用：精准更新前防误删；边界：缺少历史指纹按保守策略视为不匹配。
func VerifyImportOwnership(record LocalImportRecord) (ImportOwnership, error) {
	var result ImportOwnership
	for _, target := range record.TargetPaths {
		info, err := os.Lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			result.Missing = append(result.Missing, target)
			continue
		}
		if err != nil {
			return result, err
		}
		if record.ResourceType == "save" && info.Mode().IsRegular() {
			companion := strings.TrimSuffix(target, filepath.Ext(target)) + ".server"
			if companionInfo, companionErr := os.Lstat(companion); companionErr == nil && companionInfo.Mode().IsRegular() {
				result.Mismatch = append(result.Mismatch, target)
				continue
			}
		}
		result.Existing = append(result.Existing, target)
		owned := false
		if record.ResourceType == "mod" || (record.ResourceType == "blueprint" && strings.EqualFold(filepath.Ext(record.FileName), ".zip")) {
			if info.Mode()&os.ModeSymlink != 0 {
				result.Mismatch = append(result.Mismatch, target)
				continue
			}
			if record.TreeSHA256 != "" && info.IsDir() {
				actual, hashErr := HashImportTree(target)
				if hashErr != nil {
					result.Mismatch = append(result.Mismatch, target)
					continue
				}
				owned = strings.EqualFold(actual, record.TreeSHA256)
			}
		} else if record.SHA256 != "" && info.Mode().IsRegular() {
			actual, _, hashErr := env.HashFile(target)
			if hashErr != nil {
				return result, hashErr
			}
			owned = strings.EqualFold(actual, record.SHA256)
		}
		if !owned {
			result.Mismatch = append(result.Mismatch, target)
		}
	}
	return result, nil
}

// ImportPlan 职责：绑定待入库来源和确定的落盘位置；使用：环境服务导入；边界：内联内容不创建额外下载文件。
type ImportPlan struct {
	// SourcePath 职责：记录已经选好名称的临时来源；使用：文件或目录导入；边界：不写入本机索引。
	SourcePath string
	// TargetPaths 职责：记录使用该名称的所有目的地；使用：入库成功后核实；边界：仅机甲会同时写入两个位置。
	TargetPaths []string
	// Renamed 职责：标识本次导入是否避让重名；使用：提示实际文件名；边界：不表示修改了旧文件。
	Renamed bool
}

// sameImportTree 职责：比对两个完整目录的内容；使用：重复导入模组或整合包；边界：不跟随链接、不同内容不合并。
func sameImportTree(source, target string) bool {
	left, err := os.ReadDir(source)
	if err != nil {
		return false
	}
	right, err := os.ReadDir(target)
	if err != nil || len(left) != len(right) {
		return false
	}
	for i, entry := range left {
		if entry.Name() != right[i].Name() || entry.Type() != right[i].Type() {
			return false
		}
		a, b := filepath.Join(source, entry.Name()), filepath.Join(target, entry.Name())
		if entry.IsDir() {
			if !sameImportTree(a, b) {
				return false
			}
			continue
		}
		if !entry.Type().IsRegular() {
			return false
		}
		hash, _, err := env.HashFile(a)
		if err != nil {
			return false
		}
		other, _, err := env.HashFile(b)
		if err != nil || other != hash {
			return false
		}
	}
	return true
}

// MatchingBlueprintPack 职责：确认同版合集是否完整；使用：重复导入时避免创建副本；边界：缺图、用户改动或版本变化时由环境服务另建目录。
func MatchingBlueprintPack(server string, r api.ResourceSummaryDTO, file *forum.VerifiedDownload) (env.BlueprintPackResult, error) {
	var empty env.BlueprintPackResult
	records, err := SyncImportRecords(server)
	if err != nil {
		return empty, err
	}
	for _, record := range records {
		if record.ResourceID != r.ID || record.ResourceType != "blueprint" || !record.MatchesVersion(r.VersionNumber, r.SHA256) ||
			!strings.EqualFold(filepath.Ext(record.FileName), ".zip") {
			continue
		}
		// 复用环境服务的解压限制和路径校验，仅在下载临时区重建比较样本。
		sample, err := env.ImportBlueprintPack(file.TempDir, file.FilePath, "verify")
		if err != nil {
			return empty, err
		}
		path := record.TargetPaths[0]
		if sameImportTree(sample.FolderPath, path) {
			return env.BlueprintPackResult{FolderPath: path, FolderName: filepath.Base(path), Count: sample.Count}, nil
		}
		break
	}
	return empty, nil
}

// importRoots 职责：按环境服务的分工定位目标根；使用：单文件和模组导入；边界：不创建或授权推断出的游戏目录。
func importRoots(kind string) ([]string, error) {
	resolver := env.Resolver{}
	if kind == "save" {
		root := resolver.ResolveSaveRoot()
		if !root.Exists || !filepath.IsAbs(root.Path) {
			return nil, fmt.Errorf("未找到存档目录")
		}
		return []string{root.Path}, nil
	}
	name := kind + "s"
	if kind == "mod" {
		name = "plugins"
	}
	root, err := resolver.LibraryRoot(name)
	if err != nil {
		return nil, err
	}
	roots := []string{root}
	if kind == "mecha" {
		game := resolver.ResolveMechaRoot().Path
		if !filepath.IsAbs(game) {
			return nil, fmt.Errorf("请先选择机甲皮肤目录")
		}
		if !strings.EqualFold(game, root) {
			roots = append(roots, game)
		}
	}
	return roots, nil
}

// availableImportTarget 职责：检查目标是否空闲或已有相同内容；使用：选名时对每份镜像预检；边界：不合并无关模组，不将新存档与遗留联机数据配对。
func availableImportTarget(kind, source, digest, target string) (bool, error) {
	info, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		if kind == "save" {
			companion := strings.TrimSuffix(target, filepath.Ext(target)) + ".server"
			if _, err := os.Lstat(companion); !errors.Is(err, fs.ErrNotExist) {
				return false, err
			}
		}
		if _, err := os.Lstat(target + ".dsbox.tmp"); !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if kind == "mod" {
		return info.IsDir() && sameImportTree(source, target), nil
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	hash, _, err := env.HashFile(target)
	return strings.EqualFold(hash, digest), err
}

// PrepareImport 职责：确定环境服务实际会使用的文件名与绝对路径；使用：普通文件、内联文本和模组目录；边界：只移动下载区内的已验证来源，整合包由专用入口处理。
// 逻辑流：识别真实模组根或文件名 => 核对每个目标 => 同名冲突时为新内容另取名称 => 交由环境服务执行写入。
func PrepareImport(r api.ResourceSummaryDTO, code string, file *forum.VerifiedDownload) (ImportPlan, error) {
	var plan ImportPlan
	if !ValidKind(r.ResourceType) {
		return plan, fmt.Errorf("不支持的资源类型")
	}
	if file != nil && (!filepath.IsAbs(file.TempDir) || filepath.Dir(file.FilePath) != filepath.Clean(file.TempDir)) {
		return plan, fmt.Errorf("资源来源不在本次下载目录中")
	}
	roots, err := importRoots(r.ResourceType)
	if err != nil {
		return plan, err
	}
	var base, ext string
	digest := r.SHA256
	switch {
	case file == nil:
		ext = ".txt"
		title := forum.SanitizeDownloadFilename(r.Title, r.ResourceType, ext)
		base = strings.TrimSuffix(title, filepath.Ext(title))
		digest = fmt.Sprintf("%x", sha256.Sum256([]byte(code)))
	case r.ResourceType == "mod":
		extract, err := os.MkdirTemp(file.TempDir, "extract-")
		if err != nil {
			return plan, err
		}
		if err := env.ExtractZipToDirectorySafely(file.FilePath, extract); err != nil {
			return plan, err
		}
		plan.SourcePath, base, err = env.DiscoverModRootFromExtractedZip(extract, file.FilePath)
		if err != nil {
			return plan, err
		}
		if entries, err := os.ReadDir(plan.SourcePath); err != nil || len(entries) == 0 {
			return plan, fmt.Errorf("模组目录为空或不可读取")
		}
	default:
		plan.SourcePath = file.FilePath
		ext = filepath.Ext(file.FilePath)
		base = strings.TrimSuffix(filepath.Base(file.FilePath), ext)
	}
	// 环境路径清理会展开环境变量。名称里的美元符号不能参与路径解析。
	base = strings.ReplaceAll(strings.Trim(base, ". "), "$", "_")
	if base == "" || !filepath.IsLocal(base+ext) || filepath.Base(base) != base {
		base = fmt.Sprintf("%s-%d", r.ResourceType, r.ID)
	}
	for n := 0; n < 100; n++ {
		name := base + ext
		if n > 0 {
			stem := []rune(base)
			if len(stem) > 90 {
				stem = stem[:90]
			}
			name = fmt.Sprintf("%s-市场-%d-%d-%d%s", string(stem), r.ID, r.VersionNumber, n, ext)
		}
		targets := make([]string, 0, len(roots))
		for _, root := range roots {
			target := filepath.Join(root, name)
			ok, err := availableImportTarget(r.ResourceType, plan.SourcePath, digest, target)
			if err != nil {
				return plan, err
			}
			if !ok {
				break
			}
			targets = append(targets, target)
		}
		if len(targets) != len(roots) {
			continue
		}
		if file != nil && filepath.Base(plan.SourcePath) != name {
			stage, err := os.MkdirTemp(file.TempDir, "import-")
			if err != nil {
				return plan, err
			}
			source := filepath.Join(stage, name)
			if err := os.Rename(plan.SourcePath, source); err != nil {
				return plan, err
			}
			plan.SourcePath = source
		}
		plan.TargetPaths = targets
		plan.Renamed = n > 0
		return plan, nil
	}
	return plan, fmt.Errorf("本机已有过多同名资源，请整理后重试")
}
