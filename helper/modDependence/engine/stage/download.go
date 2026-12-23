package stage

// 文件职责：获取远端归档并管理兼容的 ZIP 缓存。
// 使用：远端或历史空类型组件准备。
// 边界：下载使用独立暂存文件，布局完整验证后才发布，历史命名缓存保持只读。

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/progresscalc"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"DysonSphereBox/helper/modDependence/marketplace/cachelease"
	"DysonSphereBox/helper/modDependence/marketplace/publichttp"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreindex"
)

// remoteArchives 职责：协调同一归档的准备过程。使用：读取和发布可共享 ZIP 时。边界：不同组件或缓存目录独立运行。
var remoteArchives cachelease.Group

// 职责：在已验证缓存和 HTTP 下载之间选取可用归档。使用：准备远端组件。边界：缓存验证失败时回退网络，不修改历史命名缓存。
func prepareRemote(ctx context.Context, buffer string, work *workspace, game string, item domain.Component, report progress) (domain.Prepared, error) {
	downloads := filepath.Join(buffer, "downloads")
	managed := filepath.Join(game, "BepInEx")
	parts := strings.Split(item.ComponentKey, ":")
	if len(parts) == 4 && domain.Identity(item.ComponentKey) != "" {
		parts[1], parts[2] = strings.ToLower(parts[1]), strings.ToLower(parts[2])
	}
	cache := filepath.Join(downloads, fmt.Sprintf("engine-%x.zip", sha256.Sum256([]byte(strings.Join(parts, ":")))))
	type candidate struct {
		path          string
		checkManifest bool
	}
	var paths []candidate
	var cacheErr, downloadFailure error
	cacheUsable := !directoryContains(managed, downloads) && !directoryContains(downloads, managed)
	if cacheUsable {
		cacheErr = directoryChain(downloads, false)
		cacheUsable = cacheErr == nil
	}
	if cacheUsable {
		unlock, err := remoteArchives.Lock(ctx, cache, item.DownloadURL)
		if err != nil {
			if cancelled := domain.Check(ctx); cancelled != nil {
				return domain.Prepared{}, cancelled
			}
			var phase *contract.ArtifactInstallError
			if errors.As(err, &phase) {
				return domain.Prepared{}, stageError(phase.Stage, item, phase.Err)
			}
			return domain.Prepared{}, stageError("download", item, err)
		}
		defer func() { unlock(downloadFailure) }()
		paths = append(paths, candidate{path: cache})
		if legacy, checkManifest := legacyArchive(item.ComponentKey); legacy != "" {
			paths = append(paths, candidate{path: filepath.Join(downloads, legacy), checkManifest: checkManifest})
		}
	}
	snapshot := filepath.Join(work.path, "archive.zip")
	// 缓存候选完全验证后再通知进度，避免损坏缓存回退下载时进度倒退。
	quiet := func(string, string, int, int64, int64, int64) {}
	primaryDamaged := false
	for _, old := range paths {
		if err := domain.Check(ctx); err != nil {
			return domain.Prepared{}, err
		}
		err := snapshotArchive(ctx, old.path, snapshot, work)
		if err == nil && old.path == cache {
			err = verifyArchiveReceipt(ctx, snapshot, cache)
		}
		if err == nil {
			var files []domain.File
			files, err = planArchive(ctx, snapshot, work, game, item, old.checkManifest, quiet)
			if err == nil {
				archive := old.path
				if primaryDamaged && publishArchive(ctx, snapshot, cache) {
					archive = cache
				}
				report("download", "已验证下载缓存", 40, 0, 0, 0)
				report("extract", "已解压缓存组件", 80, 0, 0, 0)
				return domain.Prepared{Component: item, Files: files, Archive: archive}, nil
			}
		}
		if diskFull(err) {
			return domain.Prepared{}, stageError("download", item, err)
		}
		if !os.IsNotExist(err) {
			cacheErr = err
			if old.path == cache {
				primaryDamaged = true
			}
		}
		if removeErr := work.removeFile(snapshot); removeErr != nil {
			return domain.Prepared{}, stageError("download", item, removeErr)
		}
	}
	if err := domain.Check(ctx); err != nil {
		return domain.Prepared{}, err
	}
	if strings.TrimSpace(item.DownloadURL) == "" {
		if cacheErr != nil {
			return domain.Prepared{}, stageError("download", item, fmt.Errorf("无可用的离线 ZIP：%w", cacheErr))
		}
		return domain.Prepared{}, stageError("download", item, fmt.Errorf("组件缺少下载地址且无可用的离线 ZIP"))
	}
	files, err := prepareDownload(ctx, snapshot, work, game, item, report)
	if err != nil {
		var pathErr *os.PathError
		if ctx.Err() == nil && !errors.As(err, &pathErr) {
			downloadFailure = err
		}
		return domain.Prepared{}, err
	}
	if err := domain.Check(ctx); err != nil {
		return domain.Prepared{}, err
	}
	var archive string
	if cacheUsable && publishArchive(ctx, snapshot, cache) {
		archive = cache
	}
	return domain.Prepared{Component: item, Files: files, Archive: archive}, nil
}

// 职责：尝试主地址及同版本备用下载地址。使用：本机没有可用归档时。边界：共享剩余网络预算，取消和本地 I/O 失败不尝试备用地址。
func prepareDownload(ctx context.Context, snapshot string, work *workspace, game string, item domain.Component, report progress) ([]domain.File, error) {
	deadline := time.Now().Add(180 * time.Second)
	attempt := func(raw string) ([]domain.File, error) {
		if err := download(ctx, raw, snapshot, time.Until(deadline), work, report); err != nil {
			return nil, stageError("download", item, err)
		}
		return planArchive(ctx, snapshot, work, game, item, true, report)
	}
	files, err := attempt(item.DownloadURL)
	var pathErr *os.PathError
	if err == nil || domain.Check(ctx) != nil || time.Until(deadline) <= 0 || errors.As(err, &pathErr) {
		return files, err
	}
	alt := thunderstoreindex.CachedAlternateURL(ctx, item.ComponentKey, item.DownloadURL)
	if alt == "" || time.Until(deadline) <= 0 {
		return nil, err
	}
	if removeErr := work.removeFile(snapshot); removeErr != nil {
		return nil, stageError("download", item, removeErr)
	}
	if files, fallbackErr := attempt(alt); fallbackErr == nil {
		return files, nil
	} else {
		return nil, errors.Join(err, fallbackErr)
	}
}

// 职责：原子提交已验证的 ZIP 缓存。使用：新下载成功后。边界：已有特殊对象保留，发布失败时文件计划仍然有效，返回结果不引用暂存 ZIP。
func publishArchive(ctx context.Context, snapshot, cache string) bool {
	if err := directoryChain(filepath.Dir(cache), true); err != nil {
		return false
	}
	stable, pending := cache+".sha256", cache+".sha256.pending"
	if !cacheReplaceable(cache) || !cacheReplaceable(stable) || !cacheReplaceable(pending) {
		return false
	}
	// 上轮可能在 ZIP 已发布时中断。先保留与当前 ZIP 匹配的证据，随后才能替换待提交摘要。
	if digest, err := readArchiveReceipt(ctx, pending); err == nil {
		if current, err := archiveDigest(ctx, cache); err == nil && digest == current {
			if err := os.Rename(pending, stable); err != nil {
				return false
			}
		}
	}
	receipt, ok := stageReceipt(ctx, snapshot, cache)
	if !ok {
		return false
	}
	defer os.Remove(receipt)
	partial := snapshot
	if !fileops.IsSubPath(filepath.Dir(filepath.Dir(cache)), snapshot) {
		// 工作区可能落在系统临时卷，缓存发布前先获得同卷副本。
		partialDir, err := os.MkdirTemp(filepath.Dir(cache), ".engine-zip-")
		if err != nil {
			return false
		}
		copyWork := trackWorkspace(partialDir, false)
		defer copyWork.release()
		partial = filepath.Join(partialDir, "archive.zip")
		if err := snapshotArchive(ctx, snapshot, partial, copyWork); err != nil {
			return false
		}
	}
	if domain.Check(ctx) != nil {
		return false
	}
	// 待提交摘要覆盖 ZIP 更换后的中断窗口，旧摘要继续覆盖 ZIP 更换前的窗口。
	if err := os.Rename(receipt, pending); err != nil {
		return false
	}
	if err := os.Rename(partial, cache); err != nil {
		_ = os.Remove(pending)
		return false
	}
	_ = os.Rename(pending, stable)
	return true
}

// 职责：计算可还原的历史 ZIP 名称并标明是否需要核验清单。使用：旧缓存查找。边界：跳过截断、字符替换或裁边损失身份的名称。
func legacyArchive(key string) (name string, checkManifest bool) {
	if domain.Identity(key) == "" || len(key) > 80 {
		return "", false
	}
	for _, char := range key {
		if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '_' || char == '-' || char == '.' || char == ':') {
			return "", false
		}
	}
	name = strings.ReplaceAll(key, ":", "-")
	if shared.SanitizePathSegment(key, "artifact") != name {
		return "", false
	}
	return name + ".zip", strings.Contains(key, "-")
}

// 职责：限制 HTTP ZIP 大小并验证完整响应。使用：缓存未命中时下载。边界：HTTP 不完整、取消和 ZIP 验证失败不会发布缓存。
func download(ctx context.Context, raw, target string, timeout time.Duration, work *workspace, report progress) error {
	if timeout <= 0 {
		return context.DeadlineExceeded
	}
	response, err := publichttp.Get(ctx, raw, timeout, "", nil)
	if err != nil {
		if cancelled := domain.Check(ctx); cancelled != nil {
			return cancelled
		}
		return err
	}
	defer response.Body.Close()
	if err := publichttp.CheckResponse(response, maxArchiveBytes, true); err != nil {
		return err
	}
	out, err := work.openOutput(target, 0o600)
	if err != nil {
		return err
	}
	meter := downloadProgress{in: contextInput{ctx, response.Body}, report: report, total: max(0, response.ContentLength)}
	report("download", "正在下载组件", 0, 0, meter.total, 0)
	n, readErr := publichttp.CopyBody(out, &meter, response.ContentLength, maxArchiveBytes)
	closeErr := out.Close()
	if err := domain.Check(ctx); err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}
	report("download", "组件下载完成", 40, n, meter.total, 0)
	return domain.Check(ctx)
}

// 职责：统计下载字节和最近区间的速度。使用：下载正文流。边界：每 200 毫秒最多一次中间回调，未知总量时百分比保持不变。
type downloadProgress struct {
	in           io.Reader
	report       progress
	total        int64
	read         int64
	lastBytes    int64
	lastReported time.Time
}

// Read 职责：读取并有节制地上报进度。使用：io.Copy。边界：保留底层读取结果。
func (p *downloadProgress) Read(buffer []byte) (int, error) {
	if p.lastReported.IsZero() {
		p.lastReported = time.Now()
	}
	n, err := p.in.Read(buffer)
	p.read += int64(n)
	now := time.Now()
	if elapsed := now.Sub(p.lastReported); elapsed >= 200*time.Millisecond {
		speed := int64(float64(p.read-p.lastBytes) / elapsed.Seconds())
		p.report("download", "正在下载组件", progresscalc.Map(0, 39, progresscalc.Percent(p.read, p.total)), p.read, p.total, speed)
		p.lastBytes, p.lastReported = p.read, now
	}
	return n, err
}
