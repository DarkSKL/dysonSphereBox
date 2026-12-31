package stage

// 文件职责：筛选普通模组文件、生成落点并计算内容摘要。
// 使用：暂存 ZIP 或本地目录已通过来源检查后调用。
// 边界：只读取目标现状，本地目录中的原文件只读，后续执行使用暂存副本。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/artifactlayout"
	"DysonSphereBox/helper/modDependence/packagecheck"
)

// 职责：生成单组件文件计划。使用：解压目录和本地目录共用。边界：snapshot 为真时固定本地源内容，解压文件复用工作区写入摘要。
func planFiles(ctx context.Context, source string, work *workspace, snapshot bool, game string, item domain.Component, report progress) ([]domain.File, error) {
	if err := directoryChain(source, false); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := packagecheck.CheckFramework(filepath.Base(source), true); err != nil {
		return nil, err
	}
	var evidence map[string]os.FileInfo
	if snapshot {
		evidence = make(map[string]os.FileInfo)
	}
	// 保存原始条目序号，保持暂存文件命名和归档布局的处理顺序。
	type sourceEntry struct {
		relative string
		ordinal  int
		mode     fs.FileMode
	}
	var inputs []sourceEntry
	err = walkComponentEntries(ctx, root, func(relative string, entry fs.DirEntry, ordinal int) error {
		if evidence != nil {
			from := filepath.FromSlash(relative)
			info, err := root.Lstat(from)
			if err != nil {
				return err
			}
			if info.Mode().Type() != entry.Type() {
				return fmt.Errorf("本地组件目录在读取期间发生变化：%q", filepath.Join(source, from))
			}
			evidence[from] = info
		}
		if relative != "." {
			inputs = append(inputs, sourceEntry{relative: relative, ordinal: ordinal, mode: entry.Type()})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	report("plan", "正在分析组件文件", 80, 0, 0, 0)
	files := make([]domain.File, 0, len(inputs))
	targets := make(packagecheck.Targets)
	var bytes int64
	desc := item.Descriptor()
	for _, input := range inputs {
		if err := domain.Check(ctx); err != nil {
			return nil, err
		}
		if err := packagecheck.CheckRelativePath(input.relative); err != nil {
			return nil, err
		}
		if err := packagecheck.CheckFramework(input.relative, input.mode.IsDir()); err != nil {
			return nil, err
		}
		if input.mode.IsDir() {
			continue
		}
		if !input.mode.IsRegular() {
			return nil, fmt.Errorf("模组包含链接或特殊文件：%q", input.relative)
		}
		target := artifactlayout.ResolveTarget(input.relative, desc)
		if err := packagecheck.CheckRelativePath(filepath.ToSlash(target.RelativePath)); err != nil {
			return nil, err
		}
		abs := filepath.Join(game, target.RelativePath)
		from := filepath.FromSlash(input.relative)
		staged := filepath.Join(source, from)
		if snapshot {
			staged = filepath.Join(work.path, fmt.Sprintf("file-%05d", input.ordinal))
		}
		limit := min(fileops.MaxZipFileBytes, fileops.MaxZipTotalBytes-bytes)
		digest, size, err := fileDigest(ctx, root, from, staged, limit, work, snapshot, evidence[from])
		if err != nil {
			return nil, err
		}
		bytes += size
		keep, err := targets.Add(target.RelativePath, input.relative, func() (string, error) { return digest, nil })
		if err != nil {
			return nil, err
		}
		if !keep {
			continue
		}
		files = append(files, domain.File{
			PackageKey: item.PackageKey, ComponentKey: item.ComponentKey, SourcePath: staged,
			TargetPath: abs, RelativePath: target.RelativePath, Sha256: digest, FileSize: size, Tracked: target.Tracked,
		})
	}
	if evidence != nil {
		if err := verifyLocalEvidence(ctx, source, root, evidence); err != nil {
			return nil, err
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("组件 %q 没有可安装文件", item.ComponentKey)
	}
	return files, nil
}

// 职责：按同一预算和垃圾项过滤规则枚举组件。使用：收集计划输入与复核来源集合。边界：枚举值只用于路径与类型，证据元信息由固定根读取。
func walkComponentEntries(ctx context.Context, root *os.Root, visit func(string, fs.DirEntry, int) error) error {
	var ordinal int
	return fs.WalkDir(root.FS(), ".", func(relative string, entry fs.DirEntry, walkErr error) error {
		if err := domain.Check(ctx); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if relative != "." {
			ordinal++
			if ordinal > fileops.MaxZipEntries {
				return fmt.Errorf("组件目录条目数量超过 %d", fileops.MaxZipEntries)
			}
			if packagecheck.IsGarbagePath(entry.Name()) {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
		}
		return visit(relative, entry, ordinal)
	})
}

// 职责：复核两次目录枚举的集合、类型和对象身份，以及普通文件的大小和时间。使用：所有文件复制后。边界：目录变更按实际条目和身份判定。
func verifyLocalEvidence(ctx context.Context, source string, root *os.Root, evidence map[string]os.FileInfo) error {
	remaining := len(evidence)
	err := walkComponentEntries(ctx, root, func(relative string, entry fs.DirEntry, _ int) error {
		name := filepath.FromSlash(relative)
		before := evidence[name]
		after, err := root.Lstat(name)
		if err != nil || before == nil || before.Mode().Type() != after.Mode().Type() ||
			entry.Type() != after.Mode().Type() || !os.SameFile(before, after) ||
			(before.Mode().IsRegular() && (before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()))) {
			return fmt.Errorf("本地组件目录在读取期间发生变化：%q", filepath.Join(source, name))
		}
		remaining--
		return nil
	})
	if err != nil {
		return err
	}
	if remaining != 0 {
		return fmt.Errorf("本地组件目录在读取期间发生变化：%q", source)
	}
	if err := directoryChain(source, false); err != nil {
		return err
	}
	current, err := os.Lstat(source)
	if err != nil || current.Mode().Type() != os.ModeDir || !os.SameFile(evidence["."], current) {
		return fmt.Errorf("本地组件目录在读取期间发生变化：%q", source)
	}
	return nil
}

// 职责：预检本次计划的游戏目标。使用：归档布局和内容完整性校验完成后。边界：当前游戏目录阻塞不影响缓存有效性。
func checkTargets(ctx context.Context, game string, files []domain.File) error {
	directories := make(map[string]bool)
	for _, file := range files {
		if err := domain.Check(ctx); err != nil {
			return err
		}
		if err := checkTarget(game, file.TargetPath, directories); err != nil {
			return err
		}
	}
	return nil
}

// 职责：确认目标位于游戏目录下且现有目录链无链接。使用：记录落点前。边界：通过验证的父目录仅在当前组件内去重，执行时仍须复核。
func checkTarget(game, target string, checked map[string]bool) error {
	if target == game || !fileops.IsSubPath(game, target) {
		return fmt.Errorf("组件目标路径越界：%q", target)
	}
	parent := filepath.Dir(target)
	if !checked[parent] {
		if err := directoryChain(parent, false); err != nil {
			return err
		}
		checked[parent] = true
	}
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() && info.Mode().Type() != os.ModeDir {
		return fmt.Errorf("组件目标是链接或特殊文件：%q", target)
	}
	return nil
}

// 职责：流式计算哈希并按需固定一份源文件。使用：每个可安装文件。边界：大小或身份变化时当前计划失败。
func fileDigest(ctx context.Context, root *os.Root, name, staged string, limit int64, work *workspace, copyFile bool, expected os.FileInfo) (string, int64, error) {
	in, info, err := openRegular(root, name)
	if err != nil {
		return "", 0, err
	}
	defer in.Close()
	if expected != nil && !sameSnapshot(expected, info) {
		return "", 0, fmt.Errorf("组件文件在读取期间发生变化：%q", name)
	}
	if info.Size() > limit {
		return "", 0, fmt.Errorf("组件单文件或累计大小超限：%q", name)
	}
	if !copyFile {
		rel, err := filepath.Rel(work.path, staged)
		if err != nil {
			return "", 0, err
		}
		entry := work.objects[workspaceKey(rel)]
		if entry.ID != "" {
			id, err := workspaceReceiptID(root, name, in)
			if err != nil || id != entry.ID {
				return "", 0, fmt.Errorf("解压文件已变化：%q", name)
			}
			return entry.Digest, info.Size(), domain.Check(ctx)
		}
	}
	hash := sha256.New()
	var writer io.Writer = hash
	var out *workspaceOutput
	if copyFile {
		out, err = work.openOutput(staged, 0o600)
		if err != nil {
			return "", 0, err
		}
		writer = out
	}
	size, err := io.Copy(writer, io.LimitReader(contextInput{ctx, in}, limit+1))
	if out != nil {
		closeErr := out.Close()
		if err == nil {
			err = closeErr
		}
	}
	if err != nil {
		return "", 0, err
	}
	after, err := root.Lstat(name)
	if err != nil || size != info.Size() || !sameSnapshot(info, after) {
		return "", 0, fmt.Errorf("组件文件在读取期间发生变化：%q", name)
	}
	if out != nil {
		return out.digest(), size, nil
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}
