package environment

// 文件职责：为一次模组依赖检查建立安装记录、库清单及游戏插件的候选集合。
// 使用：环境服务提供已选定的本地目录和安装器快照，随后逐条查询。
// 边界：只读已知来源，不搜索用户目录，不跟随链接，不根据短名推断版本。

import (
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/packagecheck"
)

// ModDependencyIndex 职责：按名称保留不同作者、版本和来源的全部候选。使用：每次检查单独构造。边界：不跨游戏目录缓存。
type ModDependencyIndex map[string][]dependencyEvidence

// 职责：记录来源及启用状态。使用：选择最可靠的证据。边界：不保存磁盘路径或原始清单。
type dependencyEvidence struct {
	id        ModRequirement
	source    string
	libraryID string
	enabled   bool
}

// 职责：追加候选而不覆盖其他作者或版本。使用：安装器及文件扫描共用。边界：空名称不能作为证据。
func (index ModDependencyIndex) add(candidate dependencyEvidence) {
	if key := strings.ToLower(candidate.id.Name); key != "" {
		index[key] = append(index[key], candidate)
		if candidate.id.Owner != "" {
			compound := strings.ToLower(candidate.id.Owner) + "-" + key
			index[":"+compound] = append(index[":"+compound], candidate)
		}
	}
}

// AddInstalled 职责：将已安装的 Thunderstore 主包或间接组件加入候选。使用：优先采用组件快照中的真实字段。
// 边界：兼容字段缺失的历史键，不把手动来源的任意标识解析成 Thunderstore 作者。
func (index ModDependencyIndex) AddInstalled(key, owner, name, version string) {
	id := ModRequirement{}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(key)), "thunderstore:") {
		id = ParseModRequirement(key)
	}
	id.Owner = firstNonEmpty(id.Owner, strings.TrimSpace(owner))
	id.Name = firstNonEmpty(id.Name, strings.TrimSpace(name))
	id.Version = firstNonEmpty(id.Version, strings.TrimSpace(version))
	index.add(dependencyEvidence{id: id, source: "thunderstore", enabled: true})
}

// manifestOwnerDir 职责：定位清单所在的第一个非布局目录。使用：本机库和游戏插件扫描时为作者识别提供目录名。
// 边界：允许取到扫描根本身，根为保留目录或清单不在根内时不向上推断。
func manifestOwnerDir(root, file string) string {
	dir := filepath.Dir(file)
	if !fileops.IsSubPath(root, dir) {
		return ""
	}
	for {
		name := strings.TrimSpace(filepath.Base(dir))
		if !isDependencyLayoutDir(name) {
			return name
		}
		if paths.Equal(dir, root) {
			return ""
		}
		dir = filepath.Dir(dir)
	}
}

// AddFiles 职责：一次扫描收集目录中所有独立清单和缺少清单的 DLL 证据。使用：库项传入资源 ID，游戏目录传入空 ID。
// 边界：跳过已登记目标、备份、系统垃圾、链接和超大清单；裸 DLL 无法核实带版本的依赖。
// 逻辑流：结合根内目录识别清单 => 补充没有对应清单的 DLL 短名 => 保留每个来源的启用状态。
func (index ModDependencyIndex) AddFiles(root, libraryID string, enabled bool, managed, verified map[string]bool) {
	if !filepath.IsAbs(root) {
		return
	}
	root = filepath.Clean(root)
	source := "game"
	if libraryID != "" {
		source = "library"
	}
	known := make(map[string]bool)
	type manifestCandidate struct {
		file string
		id   ModRequirement
	}
	var manifests []manifestCandidate
	var dlls []string
	dllDirs := make(map[string]bool)
	verifiedDirs := make(map[string]bool)
	_ = filepath.WalkDir(root, func(file string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if managed != nil && managed[paths.NormalizeForCompare(file)] {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			name := strings.ToLower(entry.Name())
			if packagecheck.IsGarbagePath(entry.Name()) || isCommonTemporaryEnvironmentDir(entry.Name()) ||
				(strings.HasPrefix(name, ".dsbox-") && !strings.HasPrefix(name, modStagingPrefix)) {
				return filepath.SkipDir
			}
			// 库扫描以库项为根，游戏扫描以插件分类目录为根；包内子目录不属于一级暂存区。
			if (file == root || libraryID == "" && filepath.Dir(file) == root) && IsModStagingName(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".dll") {
			dlls = append(dlls, file)
			for dir := filepath.Dir(file); fileops.IsSubPath(root, dir); dir = filepath.Dir(dir) {
				key := paths.NormalizeForCompare(dir)
				dllDirs[key] = true
				verifiedDirs[key] = verifiedDirs[key] || verified[paths.NormalizeForCompare(file)]
				if paths.Equal(dir, root) {
					break
				}
			}
			return nil
		}
		if !strings.EqualFold(entry.Name(), "manifest.json") {
			return nil
		}
		raw, err := (layoutFile{abs: file, rel: entry.Name()}).manifestBytes()
		if err != nil {
			return nil
		}
		id := manifestRequirementWithDir(decodeModManifest(raw), manifestOwnerDir(root, file))
		if id.Name != "" {
			manifests = append(manifests, manifestCandidate{file: file, id: id})
		}
		return nil
	})
	for _, manifest := range manifests {
		dir := filepath.Dir(manifest.file)
		if !dllDirs[paths.NormalizeForCompare(dir)] {
			continue
		}
		known[paths.NormalizeForCompare(filepath.Join(dir, manifest.id.Name+".dll"))] = true
		active := enabled && (libraryID == "" || verified[paths.NormalizeForCompare(manifest.file)] && verifiedDirs[paths.NormalizeForCompare(dir)])
		index.add(dependencyEvidence{id: manifest.id, source: source, libraryID: libraryID, enabled: active})
	}
	for _, dll := range dlls {
		key := paths.NormalizeForCompare(dll)
		if !known[key] {
			name := strings.TrimSuffix(filepath.Base(dll), filepath.Ext(dll))
			active := enabled && (libraryID == "" || verified[key])
			index.add(dependencyEvidence{id: ModRequirement{Name: name}, source: source, libraryID: libraryID, enabled: active})
		}
	}
}

// Lookup 职责：按作者及版本选择证据并返回状态、来源及库项 ID。使用：逐条填充依赖报告。
// 边界：已启用且满足要求的候选最优，其次为满足但未启用、版本不符、缺少版本；明确不同作者不参与匹配。
func (index ModDependencyIndex) Lookup(required ModRequirement) (status, source, libraryID string) {
	status, source = "missing", "unknown"
	candidates := index[strings.ToLower(required.Name)]
	if required.compound != "" {
		identified := index[":"+required.compound]
		if len(identified) > 0 {
			first := identified[0].id
			for _, candidate := range identified[1:] {
				if !strings.EqualFold(first.Owner, candidate.id.Owner) || !strings.EqualFold(first.Name, candidate.id.Name) {
					return "unverified", "unknown", ""
				}
			}
			candidates = identified
		}
	}
	for _, candidate := range candidates {
		match := required.match(candidate.id)
		switch match {
		case "installed":
			if candidate.enabled {
				return match, candidate.source, candidate.libraryID
			}
			match = "disabled"
		case "versionMismatch":
			if status == "disabled" || status == "versionMismatch" {
				continue
			}
		case "unverified":
			if status != "missing" {
				continue
			}
		default:
			continue
		}
		status, source, libraryID = match, candidate.source, candidate.libraryID
	}
	return status, source, libraryID
}
