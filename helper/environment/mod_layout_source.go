package environment

// 文件职责：把 ZIP、目录和裸 DLL 转成同一组包内条目，统一决定入库根和五类文件的相对位置。
// 使用：预览、解压后准备和环境启用均从这里收集原始路径。
// 边界：只读普通文件，不跟随链接，不将 ZIP 内容解压到用户目录。

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/artifactlayout"
	"DysonSphereBox/helper/modDependence/packagecheck"
)

// 职责：保存单个真实来源和相对路径。使用：目录项仅用于识别外壳，普通文件再补充目标。边界：压缩条目只在 Reader 关闭前访问。
type layoutFile struct {
	abs, rel     string
	directory    bool
	archive      *layoutZipEntry
	bucket, rest string
}

// 职责：保存单一 ZIP 条目的正文校验与摘要。使用：预览的包内去重、布局去重及最终检查。边界：不缓存普通文件正文。
type layoutZipEntry struct {
	entry    *zip.File
	verified bool
	sum      string
}

// 职责：获取并缓存 ZIP 条目的已校验摘要。使用：原始路径及实际落点的重复内容比较。边界：读取失败时不登记证据。
func (entry *layoutZipEntry) digest() (string, error) {
	if entry.sum == "" {
		sum, err := packagecheck.ZipDigest(entry.entry)
		if err != nil {
			return "", err
		}
		entry.sum, entry.verified = sum, true
	}
	return entry.sum, nil
}

// 职责：逐块读取并核验 ZIP 正文。使用：读取清单或检查尚未读过的条目。边界：遵守包内预算，错误带上归档路径。
func (entry *layoutZipEntry) copyTo(out io.Writer) error {
	if err := packagecheck.CopyZipEntry(context.Background(), entry.entry, out); err != nil {
		return fmt.Errorf("ZIP 条目 %q 正文校验失败: %w", entry.entry.Name, err)
	}
	entry.verified = true
	return nil
}

// 职责：保存单次解析结果。使用：入库读取普通外壳前缀，启用直接使用去重的原始路径。边界：不把磁盘路径暴露给预览。
type modLayout struct {
	inspection ModPackageInspection
	prefix     string
	files      []layoutFile
}

// 职责：按来源延迟读取文件指纹。使用：同一目标出现多份来源时调用。边界：读取失败不能按相同内容放行。
func (file layoutFile) digest() (string, error) {
	if file.archive != nil {
		return file.archive.digest()
	}
	sum, _, err := HashFile(file.abs)
	return sum, err
}

// 职责：从原始条目读取有上限的清单。使用：预览、入库和游戏依赖扫描。边界：预览拒绝超限清单，磁盘上的历史大清单只跳过元数据解析。
func (file layoutFile) manifestBytes() ([]byte, error) {
	if file.archive != nil {
		if file.archive.entry.UncompressedSize64 > packagecheck.MaxModManifestBytes {
			return nil, fmt.Errorf("manifest.json 超过 256 KiB: %s", file.rel)
		}
		var raw bytes.Buffer
		if err := file.archive.copyTo(&raw); err != nil {
			return nil, err
		}
		return raw.Bytes(), nil
	}
	stream, err := os.Open(file.abs)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	raw, err := io.ReadAll(io.LimitReader(stream, packagecheck.MaxModManifestBytes+1))
	if len(raw) > packagecheck.MaxModManifestBytes {
		return nil, nil
	}
	return raw, err
}

// 职责：检查 ZIP 预览和市场上传的原始条目预算。使用：读取正文以前。边界：本机和安装器解压使用通用预算。
func checkModZipBudget(entries []*zip.File) error {
	if len(entries) > 2000 {
		return fmt.Errorf("ZIP 条目数量超过 2000")
	}
	if err := fileops.ValidateZipEntries(entries); err != nil {
		return err
	}
	var total uint64
	for _, entry := range entries {
		total += entry.UncompressedSize64
		if total > 512<<20 {
			return fmt.Errorf("ZIP 解压体积超过 512 MiB")
		}
	}
	return nil
}

// 职责：从 ZIP 中收集与磁盘遍历等价的条目。使用：压缩包只读预览。边界：保留显式空目录对外壳的影响，关闭前完成内容比对。
func inspectZipSource(filename string) (ModPackageInspection, error) {
	reader, err := zip.OpenReader(filename)
	if err != nil {
		return ModPackageInspection{}, err
	}
	defer reader.Close()
	return inspectZipEntries(reader.File)
}

// 职责：复用布局检查中产生的摘要与校验证据。使用：ZIP 预览和上传。边界：所有普通条目的正文通过后才交付结果。
func inspectZipEntries(raw []*zip.File) (ModPackageInspection, error) {
	if err := checkModZipBudget(raw); err != nil {
		return ModPackageInspection{}, err
	}
	archiveFiles := make(map[*zip.File]*layoutZipEntry, len(raw))
	for _, entry := range raw {
		if !packagecheck.IsZipDirectory(entry) {
			archiveFiles[entry] = &layoutZipEntry{entry: entry}
		}
	}
	entries, err := packagecheck.UniquePortableZipEntriesWithDigest(context.Background(), raw, func(entry *zip.File) (string, error) {
		return archiveFiles[entry].digest()
	})
	if err != nil {
		return ModPackageInspection{}, err
	}
	files := make([]layoutFile, 0, len(entries))
	directories := make(map[string]string)
	for _, entry := range entries {
		name := fileops.NormalizeZipEntryName(entry.Name)
		relative := path.Clean(name)
		if relative == "." {
			continue
		}
		// Windows 解压会创建隐含父目录并沿用首次拼写。即使子项是垃圾，普通父目录仍影响外壳识别。
		parent := ""
		parts := strings.Split(relative, "/")
		for i, part := range parts {
			if packagecheck.IsGarbagePath(part) {
				break
			}
			current := path.Join(parent, part)
			if file := archiveFiles[entry]; i == len(parts)-1 && file != nil {
				files = append(files, layoutFile{rel: current, archive: file})
				break
			}
			key := strings.ToLower(current)
			if _, exists := directories[key]; !exists {
				directories[key] = current
				files = append(files, layoutFile{rel: current, directory: true})
			}
			parent = directories[key]
		}
	}
	layout, err := inspectLayout(files)
	if err != nil {
		return layout.inspection, err
	}
	for _, entry := range entries {
		if file := archiveFiles[entry]; file != nil && !file.verified {
			if err := file.copyTo(io.Discard); err != nil {
				return ModPackageInspection{}, err
			}
		}
	}
	return layout.inspection, nil
}

// 职责：收集库目录、临时解压目录或单个 DLL。使用：入口按文件类型分派后调用。
// 边界：链接、特殊文件或访问异常中止检查；裸 DLL 按文件名处理，不创建临时副本。
func inspectDiskLayout(root string) (modLayout, error) {
	files := []layoutFile{}
	err := filepath.WalkDir(root, func(name string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name == root && entry.IsDir() {
			return packagecheck.CheckFramework(entry.Name(), true)
		}
		if packagecheck.IsGarbagePath(entry.Name()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.IsDir() && !entry.Type().IsRegular() {
			return fmt.Errorf("模组包含链接或特殊文件: %s", entry.Name())
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		if name == root {
			if !strings.EqualFold(filepath.Ext(name), ".dll") {
				return fmt.Errorf("不支持的模组文件: %s", entry.Name())
			}
			relative = entry.Name()
		}
		files = append(files, layoutFile{abs: name, rel: filepath.ToSlash(relative), directory: entry.IsDir()})
		return nil
	})
	if err != nil {
		return modLayout{}, err
	}
	return inspectLayout(files)
}

// 职责：计算所有条目共有的普通外壳和可选的 BepInEx 根。使用：ZIP 与目录传入相同格式的相对路径。
// 边界：入库保留 BepInEx，路由时才剥离；显式祖先目录不截断外壳，空的兄弟目录会截断。
// 逻辑流：从首份文件取得候选前缀 => 与所有文件和目录求共同前缀 => 遇到保留目录停止。
func layoutRoot(files []layoutFile) (prefix string, depth, trim int) {
	var common []string
	for _, file := range files {
		if !file.directory {
			parts := strings.Split(file.rel, "/")
			common = parts[:len(parts)-1]
			break
		}
	}
	for _, file := range files {
		if len(common) == 0 {
			break
		}
		parts := strings.Split(file.rel, "/")
		for i, name := range parts {
			if i >= len(common) {
				break
			}
			if (!file.directory && i == len(parts)-1) || !strings.EqualFold(name, common[i]) {
				common = common[:i]
				break
			}
		}
	}
	for depth < len(common) && !isNamedBucket(common[depth]) {
		depth++
	}
	trim = depth
	if depth < len(common) && strings.EqualFold(common[depth], "BepInEx") {
		trim++
	}
	return strings.Join(common[:depth], "/"), depth, trim
}

// 职责：先检查完整原始路径，再剥离公共前缀并验证落点。使用：单次生成体检及启用共用的唯一文件列表。
// 边界：不修改原目录；显式目录按原规则分流，普通资源保留子目录。
// 逻辑流：检查框架 => 稳定排序和选根 => 计算目标 => 同内容合并、不同内容中止。
func inspectLayout(files []layoutFile) (modLayout, error) {
	for _, file := range files {
		if err := packagecheck.CheckFramework(file.rel, file.directory); err != nil {
			return modLayout{}, err
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	prefix, depth, trim := layoutRoot(files)
	unique := files[:0]
	targets := make(packagecheck.Targets)
	for _, file := range files {
		if file.directory {
			continue
		}
		source := file.rel
		for i := 0; i < trim; i++ {
			_, file.rel, _ = strings.Cut(file.rel, "/")
		}
		file.bucket, file.rest = artifactlayout.ResolveLibraryEntry(file.rel)
		keep, err := targets.Add(file.bucket+"/"+file.rest, source, file.digest)
		if err != nil {
			return modLayout{}, err
		}
		if keep {
			unique = append(unique, file)
		}
	}
	inspection, err := describeLayout(unique, depth)
	return modLayout{inspection: inspection, prefix: prefix, files: unique}, err
}
