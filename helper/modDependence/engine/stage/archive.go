package stage

// 文件职责：验证归档、在私有目录解压并生成准备计划。
// 使用：本地 ZIP 和远端缓存、下载共享。
// 边界：仅在通过条目预算及路径预检后写入暂存目录。

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/packagecheck"
)

// maxArchiveBytes 职责：限制下载和归档快照大小。使用：获取本地、缓存、HTTP ZIP 时统一检查。边界：解压大小另由 fileops 限制。
const maxArchiveBytes = packagecheck.MaxArchiveBytes

// 职责：核对 Thunderstore ZIP 根清单的名称与版本。使用：标准下载和缓存解包前。边界：无歧义的旧缓存可没有根清单，清单不能证明作者。
func verifyThunderstoreManifest(ctx context.Context, entries []*zip.File, key domain.ThunderstoreKey, required bool) error {
	var manifest *zip.File
	for _, f := range entries {
		name := strings.TrimSuffix(strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./"), "/")
		if strings.EqualFold(name, "manifest.json") {
			if manifest != nil || !f.Mode().IsRegular() {
				return fmt.Errorf("Thunderstore ZIP 的模组身份清单无效或有歧义")
			}
			if f.UncompressedSize64 > packagecheck.MaxModManifestBytes {
				return fmt.Errorf("Thunderstore ZIP 的模组身份清单超过 256 KiB")
			}
			manifest = f
		}
	}
	if manifest == nil {
		if required {
			return fmt.Errorf("Thunderstore ZIP 缺少可验证身份的模组清单")
		}
		return nil
	}
	var data bytes.Buffer
	if err := packagecheck.CopyZipEntry(ctx, manifest, &data); err != nil {
		return fmt.Errorf("读取 Thunderstore ZIP 身份清单：%w", err)
	}
	var info struct {
		Name    string `json:"name"`
		Version string `json:"version_number"`
	}
	if json.Unmarshal(bytes.TrimPrefix(data.Bytes(), []byte{0xef, 0xbb, 0xbf}), &info) != nil ||
		!strings.EqualFold(info.Name, key.Name) || info.Version != key.Version {
		return fmt.Errorf("Thunderstore ZIP 的模组清单与组件身份不一致")
	}
	return nil
}

// 职责：把外部 ZIP 复制到本次私有目录。使用：本地归档和缓存命中。边界：仅接受普通文件，并检查复制期间的身份和大小。
func snapshotArchive(ctx context.Context, source, target string, work *workspace) error {
	parent := filepath.Dir(source)
	if err := directoryChain(parent, false); err != nil {
		return err
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer root.Close()
	in, info, err := openRegular(root, filepath.Base(source))
	if err != nil {
		return err
	}
	defer in.Close()
	if info.Size() > maxArchiveBytes {
		return fmt.Errorf("ZIP 大小超过 512 MiB")
	}
	out, err := work.openOutput(target, 0o600)
	if err != nil {
		return err
	}
	n, readErr := io.Copy(out, io.LimitReader(contextInput{ctx, in}, maxArchiveBytes+1))
	closeErr := out.Close()
	if readErr != nil {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := directoryChain(parent, false); err != nil {
		return err
	}
	current, err := os.Lstat(source)
	if err != nil || n != info.Size() || !sameSnapshot(info, current) {
		return fmt.Errorf("ZIP 在读取期间发生变化：%q", source)
	}
	return domain.Check(ctx)
}

// 职责：比较快照前后的对象和元信息。使用：归档与本地文件读取。边界：内容完整性由实际读取和哈希保证。
func sameSnapshot(before, after os.FileInfo) bool {
	return after.Mode().IsRegular() && os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())
}

// 职责：让流式读取在分块之间响应安装取消。使用：归档、下载和文件哈希。边界：不关闭底层输入。
type contextInput struct {
	ctx context.Context
	in  io.Reader
}

// Read 职责：检查取消后读取下一块。使用：io.Copy。边界：实际读取错误原样返回。
func (r contextInput) Read(p []byte) (int, error) {
	if err := domain.Check(r.ctx); err != nil {
		return 0, err
	}
	return r.in.Read(p)
}

// 职责：解压已隔离 ZIP 并生成目标计划。使用：本地归档、缓存与新下载。边界：目录和文件都位于当前工作目录内。
func planArchive(ctx context.Context, archive string, work *workspace, game string, item domain.Component, manifestRequired bool, report progress) ([]domain.File, error) {
	extracted, err := work.createExtractDir()
	if err != nil {
		return nil, stageError("extract", item, err)
	}
	if err := extract(ctx, archive, extracted, item.ComponentKey, manifestRequired, work, report); err != nil {
		if cancelled := domain.Check(ctx); cancelled != nil {
			err = cancelled
		}
		return nil, stageError("extract", item, err)
	}
	files, err := planFiles(ctx, extracted, work, false, game, item, report)
	if err != nil {
		return nil, stageError("plan", item, err)
	}
	return files, nil
}

// 职责：预检 ZIP 并逐项安全解压。使用：归档准备。边界：重复条目保留第一份相同内容，路径冲突会在解压前失败。
func extract(ctx context.Context, archive, dest, componentKey string, manifestRequired bool, work *workspace, report progress) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	if err := fileops.ValidateZipEntries(reader.File); err != nil {
		return err
	}
	entries, err := packagecheck.UniquePortableZipEntries(ctx, reader.File)
	if err != nil {
		return err
	}
	if key, ok := domain.ParseThunderstoreKey(componentKey); ok {
		if err := verifyThunderstoreManifest(ctx, entries, key, manifestRequired); err != nil {
			return err
		}
	}
	report("extract", "正在解压组件", 40, 0, int64(len(entries)), 0)
	lastPercent, lastReport := 40, time.Now()
	for index, entry := range entries {
		if err := extractWorkspaceEntry(ctx, work, filepath.Base(dest), entry); err != nil {
			return err
		}
		percent := 40 + 40*(index+1)/len(entries)
		if index+1 == len(entries) || (percent > lastPercent && time.Since(lastReport) >= 100*time.Millisecond) {
			report("extract", "正在解压组件", percent, int64(index+1), int64(len(entries)), 0)
			lastPercent, lastReport = percent, time.Now()
		}
	}
	return domain.Check(ctx)
}

// 职责：将已预检条目写入本轮创建的目录。使用：组件归档解压。边界：复用 ZIP 流校验，写入对象及半成品交由工作区登记。
func extractWorkspaceEntry(ctx context.Context, work *workspace, dest string, entry *zip.File) error {
	if err := domain.Check(ctx); err != nil {
		return err
	}
	name := strings.TrimSuffix(strings.TrimPrefix(strings.ReplaceAll(entry.Name, "\\", "/"), "./"), "/")
	if err := packagecheck.CheckRelativePath(name); err != nil {
		return err
	}
	path := filepath.Join(dest, filepath.FromSlash(name))
	if packagecheck.IsZipDirectory(entry) {
		return work.makeDirectories(path)
	}
	if err := work.makeDirectories(filepath.Dir(path)); err != nil {
		return err
	}
	out, err := work.openOutput(filepath.Join(work.path, path), entry.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	return errors.Join(packagecheck.CopyZipEntry(ctx, entry, out), out.Close())
}
