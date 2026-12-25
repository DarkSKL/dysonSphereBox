package environment

// 文件职责：统一识别 BepInEx 5 模组包并生成五路隔离同步计划。
// 使用：环境导入、扫描、启用和市场上传校验复用本文件的只读解析与路径规划。
// 边界：只读取输入和生成计划，不执行复制、删除、数据库写入或游戏状态变更。

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
)

// 职责：稳定五类目录的展示顺序。使用：汇总布局时只返回实际存在的目录。边界：落点由共用规则计算。
var layoutBuckets = []string{"plugins", "patchers", "monomod", "core", "config"}

// ModLayoutPreviewEntry 描述单个源文件的规范落位预览。
type ModLayoutPreviewEntry struct {
	Source  string `json:"source"`
	Target  string `json:"target"`
	Bucket  string `json:"bucket"`
	Tracked bool   `json:"tracked"`
}

// ModPackageInspection 保存模组包结构、清单元数据和依赖摘要。
type ModPackageInspection struct {
	Name            string                  `json:"name"`
	Version         string                  `json:"version"`
	Author          string                  `json:"author"`
	Description     string                  `json:"description"`
	Buckets         []string                `json:"buckets"`
	BucketCounts    map[string]int          `json:"bucketCounts"`
	DLLCount        int                     `json:"dllCount"`
	SubModCount     int                     `json:"subModCount"`
	IsMultiMod      bool                    `json:"isMultiMod"`
	HasConfig       bool                    `json:"hasConfig"`
	UnwrappedDepth  int                     `json:"unwrappedDepth"`
	BepInExRequired string                  `json:"bepinexRequired"`
	Dependencies    []string                `json:"dependencies"`
	Manifest        map[string]interface{}  `json:"manifest"`
	PreviewEntries  []ModLayoutPreviewEntry `json:"previewEntries"`
}

// BepInExModSyncEntry 描述一个待同步文件及其归属策略。
type BepInExModSyncEntry struct {
	SourcePath   string `json:"sourcePath"`
	TargetPath   string `json:"targetPath"`
	RelativePath string `json:"relativePath"`
	Bucket       string `json:"bucket"`
	Tracked      bool   `json:"tracked"`
}

// BepInExModSyncPlan 保存模组五路同步文件计划。
type BepInExModSyncPlan struct {
	Entries                     []BepInExModSyncEntry
	BepInExRoot, PackageDirName string
}

// InspectModSource 职责：解析 ZIP、目录或裸 DLL。使用：上传预览、入库前检查及资源库扫描。
// 边界：只读来源，拒绝不支持的文件、框架和映射冲突；不执行复制。
func InspectModSource(path string) (ModPackageInspection, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return ModPackageInspection{}, err
	}
	if info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ".zip") {
		return inspectZipSource(path)
	}
	layout, err := inspectDiskLayout(path)
	return layout.inspection, err
}

// 职责：把已验证的剩余路径拼到目标目录。使用：实际计划提供包名，预览传入占位名。
// 边界：共享配置不增加包级目录，不参与禁用或卸载。
func (file layoutFile) target(packageName string) string {
	if file.bucket == "config" {
		return file.bucket + "/" + file.rest
	}
	return file.bucket + "/" + packageName + "/" + file.rest
}

// PlanBepInExModSync 职责：按体检使用的同一份文件清单生成启用计划。使用：资源库启用前调用。
// 边界：拒绝相对根、非法包名和目标越界，已有配置交由执行层保留。
// 逻辑流：校验根与包名 => 体检并合并相同目标 => 校验每个实际目标的边界。
func PlanBepInExModSync(libraryDir, bepInExRoot, packageDirName string) (BepInExModSyncPlan, error) {
	if !filepath.IsAbs(bepInExRoot) || !filepath.IsAbs(libraryDir) {
		return BepInExModSyncPlan{}, fmt.Errorf("模组同步路径必须为绝对路径")
	}
	packageDirName = safePackageDir(packageDirName)
	if packageDirName == "" {
		return BepInExModSyncPlan{}, fmt.Errorf("模组目录名无效")
	}
	layout, err := inspectDiskLayout(libraryDir)
	if err != nil {
		return BepInExModSyncPlan{}, err
	}
	plan := BepInExModSyncPlan{BepInExRoot: bepInExRoot, PackageDirName: packageDirName, Entries: make([]BepInExModSyncEntry, 0, len(layout.files))}
	for _, file := range layout.files {
		relative := file.target(packageDirName)
		target := filepath.Join(bepInExRoot, filepath.FromSlash(relative))
		if !fileops.IsSubPath(bepInExRoot, target) {
			return BepInExModSyncPlan{}, fmt.Errorf("模组目标路径越界: %s", target)
		}
		plan.Entries = append(plan.Entries, BepInExModSyncEntry{
			SourcePath: file.abs, TargetPath: target, RelativePath: relative, Bucket: file.bucket, Tracked: file.bucket != "config",
		})
	}
	return plan, nil
}

// describeLayout 职责：按已去重条目统计布局与清单。使用：ZIP、库目录及裸 DLL 共用。
// 边界：预览最多 24 项，依赖覆盖全部清单；无根清单的合集不能借用子模组的身份。
// 逻辑流：按相对目录收齐清单并确认载荷 => 统计子模组 => 选择包级清单 => 汇总依赖并排除内置组件。
func describeLayout(files []layoutFile, depth int) (ModPackageInspection, error) {
	result := ModPackageInspection{Buckets: []string{}, BucketCounts: map[string]int{}, Dependencies: []string{}, Manifest: map[string]interface{}{}, UnwrappedDepth: depth, PreviewEntries: []ModLayoutPreviewEntry{}}
	var manifests []modDependencyManifest
	var rootManifest map[string]interface{}
	for _, file := range files {
		result.BucketCounts[file.bucket]++
		if strings.EqualFold(filepath.Ext(file.rel), ".dll") {
			result.DLLCount++
		}
		if strings.EqualFold(filepath.Base(file.rel), "manifest.json") {
			raw, err := file.manifestBytes()
			if err != nil {
				return result, err
			}
			if manifest := decodeModManifest(raw); manifest != nil {
				entry := modDependencyManifest{fields: manifest}
				if strings.EqualFold(file.rel, "manifest.json") {
					rootManifest = manifest
				} else {
					entry.dirName = path.Base(path.Dir(file.rel))
				}
				manifests = append(manifests, entry)
			}
		}
		if len(result.PreviewEntries) < 24 {
			result.PreviewEntries = append(result.PreviewEntries, ModLayoutPreviewEntry{
				Source: file.rel, Target: file.target("<PackageDir>"), Bucket: file.bucket, Tracked: file.bucket != "config",
			})
		}
	}
	if !hasValidPayload(result) {
		return result, fmt.Errorf("未检测到有效的 BepInEx 模组文件（.dll 等），请检查打包结构")
	}
	for _, bucket := range layoutBuckets {
		if result.BucketCounts[bucket] > 0 {
			result.Buckets = append(result.Buckets, bucket)
		}
	}
	result.HasConfig = result.BucketCounts["config"] > 0
	result.SubModCount = countSubMods(files)
	if result.SubModCount == 0 && result.DLLCount > 0 {
		result.SubModCount = 1
	}
	result.IsMultiMod = result.SubModCount > 1
	if rootManifest != nil {
		result.Manifest = rootManifest
	} else if !result.IsMultiMod && len(manifests) == 1 {
		result.Manifest = manifests[0].fields
	}
	identity := manifestRequirement(result.Manifest)
	result.Name, result.Author, result.Version = identity.Name, identity.Owner, identity.Version
	result.Description = stringFromManifest(result.Manifest, "description")
	result.collectDependencies(manifests)
	sort.Slice(result.Dependencies, func(i, j int) bool {
		return strings.ToLower(result.Dependencies[i]) < strings.ToLower(result.Dependencies[j])
	})
	return result, nil
}

// 职责：识别保留布局目录。使用：剥离外壳及入库命名。边界：保留顶层 BepInEx 供后续分流。
func isNamedBucket(s string) bool {
	return strings.EqualFold(s, "BepInEx") || contains(layoutBuckets, s)
}

// 职责：校验包目录名。使用：生成目标和入库名。边界：只能使用本地单段名称。
func safePackageDir(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || !filepath.IsLocal(s) || filepath.Base(s) != s {
		return ""
	}
	return strings.Trim(s, ". ")
}

// 职责：忽略大小写查找已知项。使用：布局目录及依赖去重。边界：不做子串匹配。
func contains(a []string, s string) bool {
	for _, v := range a {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// 职责：读取清单的依赖字符串列表。使用：收集整包依赖。边界：忽略非字符串。
func dependencyStrings(v interface{}) []string {
	a := []string{}
	if x, ok := v.([]interface{}); ok {
		for _, v := range x {
			if s, ok := v.(string); ok && s != "" {
				a = append(a, s)
			}
		}
	}
	return a
}

// 职责：识别现有资源库支持的载荷。使用：文件归类后核验。边界：保留独立配置和补丁包。
func hasValidPayload(result ModPackageInspection) bool {
	if result.DLLCount > 0 {
		return true
	}
	for bucket, count := range result.BucketCounts {
		if count > 0 && isModPayloadBucket(bucket) {
			return true
		}
	}
	return false
}

// isModPayloadBucket 职责：识别现有包规则中可独立提供无 DLL 载荷的目录；使用：包检查和首次同步候选筛选；边界：普通 plugins 文件没有该资格。
func isModPayloadBucket(bucket string) bool {
	switch bucket {
	case "patchers", "monomod", "core", "config":
		return true
	default:
		return false
	}
}

// 职责：按受管子目录统计组件数量。使用：向预览报告整合包。边界：配置与普通数据文件不单独计数。
func countSubMods(files []layoutFile) int {
	set := map[string]struct{}{}
	for _, f := range files {
		b, r := f.bucket, f.rest
		if b != "plugins" && b != "patchers" && b != "monomod" {
			continue
		}
		p := strings.Split(r, "/")
		if len(p) > 1 {
			if strings.EqualFold(filepath.Ext(f.rel), ".dll") || strings.EqualFold(filepath.Base(f.rel), "manifest.json") {
				set[strings.ToLower(p[0])] = struct{}{}
			}
		}
	}
	return len(set)
}
