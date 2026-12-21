package environment

// 文件职责：统一识别 BepInEx 5 模组包并生成五路隔离同步计划。
// 使用：环境导入、扫描、启用和市场上传校验复用本文件的只读解析与路径规划。
// 边界：只读取输入和生成计划，不执行复制、删除、数据库写入或游戏状态变更。

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
)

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

type layoutFile struct {
	abs, rel string
	content  []byte
}

// InspectModSource 解析 zip、目录或裸 DLL，兼容冗余外壳、多模组合集和无清单野包。
func InspectModSource(path string) (ModPackageInspection, error) {
	info, err := os.Stat(path)
	if err != nil {
		return ModPackageInspection{}, err
	}
	root, cleanup := path, func() {}
	if info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ".zip") {
		return inspectZipSource(path)
	}
	defer cleanup()
	if info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ".dll") {
		root, cleanup, err = makeBareDLLRoot(path)
		if err != nil {
			return ModPackageInspection{}, err
		}
		defer cleanup()
	}
	files, err := collectLayoutFiles(root)
	if err != nil {
		return ModPackageInspection{}, err
	}
	if hasFrameworkDirectory(root) {
		return ModPackageInspection{}, fmt.Errorf("检测到 BepInEx 框架包或引导文件，请勿作为普通模组上传或导入")
	}
	root, depth := unwrapLayoutRoot(root, files)
	if depth > 0 {
		files, err = collectLayoutFiles(root)
		if err != nil {
			return ModPackageInspection{}, err
		}
	}
	if uniqueNamedDir(root, "BepInEx") {
		root = findNamedDir(root, "BepInEx")
		files, err = collectLayoutFiles(root)
		if err != nil {
			return ModPackageInspection{}, err
		}
	}
	return inspectLayout(root, files, depth)
}

// PlanBepInExModSync 将规范包文件安全路由到 plugins、patchers、monomod、core 和 config。
func PlanBepInExModSync(libraryDir, bepInExRoot, packageDirName string) (BepInExModSyncPlan, error) {
	inspection, err := InspectModSource(libraryDir)
	if err != nil {
		return BepInExModSyncPlan{}, err
	}
	if !filepath.IsAbs(bepInExRoot) || !filepath.IsAbs(libraryDir) {
		return BepInExModSyncPlan{}, fmt.Errorf("模组同步路径必须为绝对路径")
	}
	packageDirName = safePackageDir(packageDirName)
	if packageDirName == "" {
		return BepInExModSyncPlan{}, fmt.Errorf("模组目录名无效")
	}
	files, err := collectLayoutFiles(libraryDir)
	if err != nil {
		return BepInExModSyncPlan{}, err
	}
	root, _ := unwrapLayoutRoot(libraryDir, files)
	if uniqueNamedDir(root, "BepInEx") {
		root = findNamedDir(root, "BepInEx")
	}
	files, err = collectLayoutFiles(root)
	if err != nil {
		return BepInExModSyncPlan{}, err
	}
	plan := BepInExModSyncPlan{BepInExRoot: bepInExRoot, PackageDirName: packageDirName, Entries: make([]BepInExModSyncEntry, 0, len(files))}
	for _, f := range files {
		bucket, rest := routeLayoutPath(f.rel)
		if bucket == "" {
			continue
		}
		target := filepath.Join(bepInExRoot, filepath.FromSlash(bucket))
		tracked := bucket != "config"
		if tracked {
			target = filepath.Join(target, packageDirName)
		}
		target = filepath.Join(target, filepath.FromSlash(rest))
		if !fileops.IsSubPath(bepInExRoot, target) {
			return BepInExModSyncPlan{}, fmt.Errorf("模组目标路径越界: %s", target)
		}
		relToBepRoot, relErr := filepath.Rel(bepInExRoot, target)
		if relErr != nil {
			return BepInExModSyncPlan{}, relErr
		}
		plan.Entries = append(plan.Entries, BepInExModSyncEntry{SourcePath: filepath.Join(root, filepath.FromSlash(f.rel)), TargetPath: target, RelativePath: filepath.ToSlash(relToBepRoot), Bucket: bucket, Tracked: tracked})
	}
	if len(plan.Entries) == 0 || !hasValidPayload(inspection) {
		return BepInExModSyncPlan{}, fmt.Errorf("未检测到有效的 BepInEx 模组文件（.dll 等），请检查打包结构")
	}
	return plan, nil
}

func inspectLayout(root string, files []layoutFile, depth int) (ModPackageInspection, error) {
	result := ModPackageInspection{Buckets: []string{}, BucketCounts: map[string]int{}, Dependencies: []string{}, Manifest: map[string]interface{}{}, UnwrappedDepth: depth, PreviewEntries: []ModLayoutPreviewEntry{}}
	var manifests []map[string]interface{}
	names := map[string]struct{}{}
	for _, f := range files {
		lower := strings.ToLower(f.rel)
		if isGarbagePath(lower) {
			continue
		}
		base := strings.ToLower(filepath.Base(f.rel))
		if base == "winhttp.dll" || base == "doorstop_config.ini" || base == "bepinex.core.dll" || base == "bepinex.preloader.dll" || strings.Contains(lower, "bepinexpack/") || strings.HasPrefix(lower, "bepinexpack\\") {
			return result, fmt.Errorf("检测到 BepInEx 框架包或引导文件，请勿作为普通模组上传或导入")
		}
		bucket, rest := routeLayoutPath(f.rel)
		if bucket == "" {
			continue
		}
		result.BucketCounts[bucket]++
		if bucket == "config" {
			result.HasConfig = true
		}
		if !contains(result.Buckets, bucket) {
			result.Buckets = append(result.Buckets, bucket)
		}
		if strings.EqualFold(filepath.Ext(f.rel), ".dll") {
			result.DLLCount++
		}
		if strings.EqualFold(filepath.Base(f.rel), "manifest.json") {
			if (f.content != nil && len(f.content) <= 256<<10) || (f.content == nil && func() bool {
				stat, e := os.Stat(filepath.Join(root, filepath.FromSlash(f.rel)))
				return e == nil && stat.Size() <= 256<<10
			}()) {
				var m map[string]interface{}
				raw, e := f.content, error(nil)
				if raw == nil {
					raw, e = os.ReadFile(filepath.Join(root, filepath.FromSlash(f.rel)))
				}
				if e == nil && json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), &m) == nil {
					manifests = append(manifests, m)
				}
			}
		}
		if len(result.PreviewEntries) < 24 {
			target := filepath.ToSlash(filepath.Join(bucket, rest))
			if bucket != "config" {
				target = filepath.ToSlash(filepath.Join(bucket, "<PackageDir>", rest))
			}
			result.PreviewEntries = append(result.PreviewEntries, ModLayoutPreviewEntry{Source: f.rel, Target: target, Bucket: bucket, Tracked: bucket != "config"})
		}
		_ = names
	}
	if result.DLLCount == 0 && !hasValidPayload(result) {
		return result, fmt.Errorf("未检测到有效的 BepInEx 模组文件（.dll 等），请检查打包结构")
	}
	orderedBuckets := make([]string, 0, len(layoutBuckets))
	for _, bucket := range layoutBuckets {
		if result.BucketCounts[bucket] > 0 {
			orderedBuckets = append(orderedBuckets, bucket)
		}
	}
	result.Buckets = orderedBuckets
	for _, m := range manifests {
		if name, ok := m["name"].(string); ok {
			names[normalizeDependencyKey(name)] = struct{}{}
		}
		if author, ok := m["author"].(string); ok {
			if name, ok := m["name"].(string); ok {
				names[normalizeDependencyKey(author+"-"+name)] = struct{}{}
			}
		}
		for _, key := range []string{"name", "version_number", "author", "description"} {
			if value, ok := m[key].(string); ok && resultValue(&result, key) == "" {
				setResultValue(&result, key, value)
			}
		}
		if result.Manifest == nil || len(result.Manifest) == 0 {
			result.Manifest = m
		}
		deps := dependencyStrings(m["dependencies"])
		for _, dep := range deps {
			if isBepInExDependency(dep) {
				if result.BepInExRequired == "" {
					result.BepInExRequired = dep
				}
				continue
			}
			if _, self := names[normalizeDependencyKey(dep)]; !self && !sameManifestDependency(dep, names) && !contains(result.Dependencies, dep) && len(result.Dependencies) < 64 {
				result.Dependencies = append(result.Dependencies, dep)
			}
		}
	}
	result.SubModCount = countSubMods(files)
	if result.SubModCount == 0 && result.DLLCount > 0 {
		result.SubModCount = 1
	}
	result.IsMultiMod = result.SubModCount > 1
	sort.Slice(result.Dependencies, func(i, j int) bool {
		return strings.ToLower(result.Dependencies[i]) < strings.ToLower(result.Dependencies[j])
	})
	return result, nil
}

func routeLayoutPath(rel string) (string, string) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, p := range parts {
		lower := strings.ToLower(p)
		for _, bucket := range layoutBuckets {
			if lower == bucket {
				rest := strings.Join(parts[i+1:], "/")
				if rest == "" {
					rest = filepath.Base(rel)
				}
				return bucket, rest
			}
		}
	}
	if strings.HasSuffix(strings.ToLower(rel), ".mm.dll") {
		return "monomod", strings.Join(parts, "/")
	}
	return "plugins", strings.Join(parts, "/")
}
func collectLayoutFiles(root string) ([]layoutFile, error) {
	result := []layoutFile{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if entry.IsDir() {
			if isGarbagePath(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, e := filepath.Rel(root, path)
		if e == nil && entry.Type().IsRegular() && !isGarbagePath(rel) {
			result = append(result, layoutFile{abs: path, rel: filepath.ToSlash(rel)})
		}
		return nil
	})
	sort.Slice(result, func(i, j int) bool { return result[i].rel < result[j].rel })
	return result, err
}

func inspectZipSource(path string) (ModPackageInspection, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return ModPackageInspection{}, err
	}
	defer r.Close()
	if len(r.File) > 2000 {
		return ModPackageInspection{}, fmt.Errorf("ZIP 条目数量超过 2000")
	}
	const maxTotal = int64(512 << 20)
	var total int64
	files := make([]layoutFile, 0, len(r.File))
	for _, entry := range r.File {
		n := strings.ReplaceAll(entry.Name, "\\", "/")
		if isGarbagePath(n) {
			continue
		}
		if entry.Flags&1 != 0 {
			return ModPackageInspection{}, fmt.Errorf("ZIP 含加密条目，无法安全检查")
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return ModPackageInspection{}, fmt.Errorf("ZIP 含符号链接条目，无法安全检查")
		}
		if strings.HasSuffix(n, "/") || entry.FileInfo().IsDir() {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(n)) {
			return ModPackageInspection{}, fmt.Errorf("zip 条目路径越界: %s", entry.Name)
		}
		if entry.UncompressedSize64 > uint64(maxTotal) || total+int64(entry.UncompressedSize64) > maxTotal {
			return ModPackageInspection{}, fmt.Errorf("ZIP 解压体积超过 512 MiB")
		}
		total += int64(entry.UncompressedSize64)
		var content []byte
		if strings.EqualFold(filepath.Base(n), "manifest.json") {
			if entry.UncompressedSize64 > 256<<10 {
				return ModPackageInspection{}, fmt.Errorf("manifest.json 超过 256 KiB")
			}
			reader, e := entry.Open()
			if e != nil {
				return ModPackageInspection{}, e
			}
			content, e = io.ReadAll(io.LimitReader(reader, 256<<10+1))
			reader.Close()
			if e != nil {
				return ModPackageInspection{}, e
			}
			if len(content) > 256<<10 {
				return ModPackageInspection{}, fmt.Errorf("manifest.json 超过 256 KiB")
			}
		}
		files = append(files, layoutFile{rel: filepath.ToSlash(filepath.FromSlash(n)), content: content})
	}
	depth := 0
	for {
		top, direct := virtualTopShape(files)
		if direct || len(top) != 1 || isNamedBucket(top[0]) || virtualHasDirectPayload(files, top[0]) {
			break
		}
		prefix := top[0] + "/"
		for i := range files {
			files[i].rel = strings.TrimPrefix(files[i].rel, prefix)
		}
		depth++
	}
	return inspectLayoutEntries(files, depth)
}
func inspectLayoutEntries(files []layoutFile, depth int) (ModPackageInspection, error) {
	return inspectLayout("", files, depth)
}
func virtualTopShape(files []layoutFile) ([]string, bool) {
	dirs := map[string]struct{}{}
	direct := false
	for _, file := range files {
		parts := strings.Split(file.rel, "/")
		if len(parts) == 1 {
			direct = true
		} else {
			dirs[parts[0]] = struct{}{}
		}
	}
	out := make([]string, 0, len(dirs))
	for dir := range dirs {
		out = append(out, dir)
	}
	sort.Strings(out)
	return out, direct
}
func virtualHasDirectPayload(files []layoutFile, top string) bool {
	prefix := top + "/"
	for _, file := range files {
		if strings.HasPrefix(file.rel, prefix) {
			rest := strings.TrimPrefix(file.rel, prefix)
			if !strings.Contains(rest, "/") && (strings.EqualFold(filepath.Ext(rest), ".dll") || strings.EqualFold(rest, "manifest.json")) {
				return true
			}
		}
	}
	return false
}
func unwrapLayoutRoot(root string, files []layoutFile) (string, int) {
	depth := 0
	for {
		dirs, direct := topShape(root)
		if direct || len(dirs) != 1 || isNamedBucket(dirs[0]) {
			break
		}
		root = filepath.Join(root, dirs[0])
		depth++
	}
	return root, depth
}
func topShape(root string) ([]string, bool) {
	entries, e := os.ReadDir(root)
	if e != nil {
		return nil, true
	}
	dirs := []string{}
	direct := false
	for _, x := range entries {
		if isGarbagePath(x.Name()) {
			continue
		}
		if x.IsDir() {
			dirs = append(dirs, x.Name())
		} else if x.Type().IsRegular() {
			direct = true
		}
	}
	return dirs, direct
}
func hasNamedDir(root, name string) bool { return findNamedDir(root, name) != "" }
func uniqueNamedDir(root, name string) bool {
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	count := 0
	for _, entry := range entries {
		if isGarbagePath(entry.Name()) {
			continue
		}
		if !entry.IsDir() || !strings.EqualFold(entry.Name(), name) {
			return false
		}
		count++
	}
	return count == 1
}
func findNamedDir(root, name string) string {
	entries, _ := os.ReadDir(root)
	for _, x := range entries {
		if x.IsDir() && strings.EqualFold(x.Name(), name) {
			return filepath.Join(root, x.Name())
		}
	}
	return ""
}
func isNamedBucket(s string) bool {
	s = strings.ToLower(s)
	return s == "bepinex" || s == "plugins" || s == "patchers" || s == "monomod" || s == "core" || s == "config"
}
func isGarbagePath(s string) bool {
	for _, p := range strings.Split(strings.ReplaceAll(s, "\\", "/"), "/") {
		l := strings.ToLower(p)
		if l == "__macosx" || l == ".ds_store" || l == "thumbs.db" || l == "desktop.ini" {
			return true
		}
	}
	return false
}

func hasFrameworkDirectory(root string) bool {
	found := false
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if entry.IsDir() && strings.EqualFold(entry.Name(), "BepInExPack") {
			found = true
		}
		return nil
	})
	return found
}
func extractLayoutZip(path string) (string, func(), error) {
	d, e := os.MkdirTemp("", "dsbox-mod-")
	if e != nil {
		return "", nil, e
	}
	if e = fileops.ExtractZipArchiveWithContext(context.Background(), path, d, nil); e != nil {
		os.RemoveAll(d)
		return "", nil, e
	}
	return d, func() { os.RemoveAll(d) }, nil
}
func makeBareDLLRoot(path string) (string, func(), error) {
	d, e := os.MkdirTemp("", "dsbox-mod-")
	if e != nil {
		return "", nil, e
	}
	name := filepath.Base(path)
	if e = copyLayoutFile(path, filepath.Join(d, name)); e == nil {
	}
	if e != nil {
		os.RemoveAll(d)
		return "", nil, e
	}
	return d, func() { os.RemoveAll(d) }, nil
}
func copyLayoutFile(a, b string) error {
	in, e := os.Open(a)
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.Create(b)
	if e != nil {
		return e
	}
	defer out.Close()
	_, e = io.Copy(out, in)
	return e
}
func safePackageDir(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || !filepath.IsLocal(s) || filepath.Base(s) != s {
		return ""
	}
	return strings.Trim(s, ". ")
}
func contains(a []string, s string) bool {
	for _, v := range a {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}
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
func hasValidPayload(result ModPackageInspection) bool {
	if result.DLLCount > 0 {
		return true
	}
	for _, bucket := range []string{"patchers", "monomod", "core", "config"} {
		if result.BucketCounts[bucket] > 0 {
			return true
		}
	}
	return false
}
func dependencyTokens(value string) []string {
	return strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return r == '-' || r == '_' || r == '.' || r == ' ' })
}
func isBepInExDependency(value string) bool {
	for _, token := range dependencyTokens(value) {
		if token == "bepinex" || token == "bepinexpack" {
			return true
		}
	}
	return false
}
func normalizeDependencyKey(value string) string {
	value = strings.TrimSpace(strings.TrimPrefix(value, "thunderstore:"))
	parts := strings.Split(value, "-")
	if len(parts) >= 3 {
		value = strings.Join(parts[:2], "-")
	}
	return strings.ToLower(value)
}
func sameManifestDependency(value string, names map[string]struct{}) bool {
	_, ok := names[normalizeDependencyKey(value)]
	return ok
}
func countSubMods(files []layoutFile) int {
	set := map[string]struct{}{}
	for _, f := range files {
		b, r := routeLayoutPath(f.rel)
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
func resultValue(r *ModPackageInspection, k string) string {
	switch k {
	case "name":
		return r.Name
	case "version_number":
		return r.Version
	case "author":
		return r.Author
	case "description":
		return r.Description
	}
	return ""
}
func setResultValue(r *ModPackageInspection, k, v string) {
	switch k {
	case "name":
		r.Name = v
	case "version_number":
		r.Version = v
	case "author":
		r.Author = v
	case "description":
		r.Description = v
	}
}
