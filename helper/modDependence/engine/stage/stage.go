package stage

// 文件职责：隔离一次组件文件准备及其清理生命周期。
// 使用：安装引擎在写入游戏文件以前调用 Prepare。
// 边界：只写缓存和私有暂存目录，准备阶段不修改 BepInEx 受管子树。

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/constant/modDependence/artifact"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/contract"
)

// Dir 职责：返回可执行文件旁的 Mod 安装缓存路径。使用：安装入口为 Prepare 提供 bufferDir。边界：沿用旧路径且不创建目录。
func Dir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位 Mod 缓存目录：%w", err)
	}
	return filepath.Join(filepath.Dir(exe), fileops.BufferRootDirName, "modDependenciesV2"), nil
}

// progress 职责：报告当前组件的处理进度。使用：下载、解压及布局准备。边界：调用一次 Prepare 时在同一调用栈报告。
type progress func(stage, status string, percent int, current, total, speed int64)

// Prepare 职责：验证并准备组件文件。使用：执行前生成带哈希的计划，成功后由调用方释放临时目录。边界：只清理可核验的暂存，复用项只有组件信息。
func Prepare(ctx context.Context, bufferDir, gameDir string, item domain.Component, report func(stage, status string, percent int, current, total, speed int64)) (result domain.Prepared, cleanup func(), err error) {
	if err := domain.Check(ctx); err != nil {
		return domain.Prepared{}, nil, err
	}
	if item.ReuseExisting {
		if report != nil {
			report("plan", "复用已安装组件", 100, 0, 0, 0)
		}
		if err := domain.Check(ctx); err != nil {
			return domain.Prepared{}, nil, err
		}
		return domain.Prepared{Component: item}, func() {}, nil
	}
	if err := domain.Validate(api.RemoteModPackageDTO{
		Key: item.ComponentKey, Source: item.Source, Namespace: item.Namespace, Name: item.Name, Version: item.Version,
		ArtifactKind: item.ArtifactKind, LocalPath: item.LocalPath, DownloadURL: item.DownloadURL,
	}); err != nil {
		return domain.Prepared{}, nil, stageError("plan", item, err)
	}
	if item.PackageKey == "" || gameDir == "" || bufferDir == "" {
		return domain.Prepared{}, nil, stageError("plan", item, fmt.Errorf("缺少根包归属、游戏目录或缓存目录"))
	}
	gameDir, err = filepath.Abs(gameDir)
	if err != nil {
		return domain.Prepared{}, nil, stageError("plan", item, err)
	}
	bufferDir, err = filepath.Abs(bufferDir)
	if err != nil {
		return domain.Prepared{}, nil, stageError("plan", item, err)
	}
	if err := directoryChain(gameDir, false); err != nil {
		return domain.Prepared{}, nil, stageError("plan", item, err)
	}
	managed := filepath.Join(gameDir, "BepInEx")
	if directoryContains(managed, bufferDir) {
		return domain.Prepared{}, nil, stageError("plan", item, fmt.Errorf("组件缓存目录位于 BepInEx 受管目录内"))
	}
	var sourceDir string
	if item.ArtifactKind == artifact.ArtifactKindLocalZip || item.ArtifactKind == artifact.ArtifactKindLocalDir {
		local, err := filepath.Abs(item.LocalPath)
		if err != nil {
			return domain.Prepared{}, nil, stageError("plan", item, err)
		}
		if item.ArtifactKind == artifact.ArtifactKindLocalDir {
			sourceDir = local
		}
		if directoryContains(managed, local) || (sourceDir != "" && directoryContains(sourceDir, managed)) {
			return domain.Prepared{}, nil, stageError("plan", item, fmt.Errorf("本地产物与 BepInEx 受管目录交叉"))
		}
	}
	workDir, recoverable, err := createWorkspace(bufferDir, managed, sourceDir)
	if err != nil {
		return domain.Prepared{}, nil, stageError("plan", item, err)
	}
	work := trackWorkspace(workDir, recoverable)
	var once sync.Once
	release := func() {
		once.Do(func() {
			work.release()
		})
	}
	retained := false
	defer func() {
		if !retained {
			release()
		}
	}()

	var last int
	emit := func(stage, status string, percent int, current, total, speed int64) {
		last = min(100, max(last, percent))
		if report != nil {
			report(stage, status, last, current, total, speed)
		}
	}
	emit("download", "正在获取组件", 0, 0, 0, 0)
	result, err = prepareFiles(ctx, bufferDir, work, gameDir, item, emit)
	if diskFull(err) && recoverable && domain.Check(ctx) == nil {
		retryDir, retryErr := createTempWorkspace(managed, sourceDir)
		if retryErr != nil {
			return domain.Prepared{}, nil, errors.Join(err, retryErr)
		}
		work.release()
		work = trackWorkspace(retryDir, false)
		result, err = prepareFiles(ctx, bufferDir, work, gameDir, item, emit)
	}
	if err != nil {
		return domain.Prepared{}, nil, err
	}
	work.seal()
	if err := checkTargets(ctx, gameDir, result.Files); err != nil {
		return domain.Prepared{}, nil, stageError("plan", item, err)
	}
	if err := domain.Check(ctx); err != nil {
		return domain.Prepared{}, nil, err
	}
	emit("plan", "组件文件已准备", 100, int64(len(result.Files)), int64(len(result.Files)), 0)
	if err := domain.Check(ctx); err != nil {
		return domain.Prepared{}, nil, err
	}
	retained = true
	return result, release, nil
}

// 职责：按来源选择本地快照或归档准备。使用：Prepare 分配独立工作目录后调用。边界：错误携带所属阶段。
func prepareFiles(ctx context.Context, buffer string, work *workspace, game string, item domain.Component, report progress) (domain.Prepared, error) {
	switch item.ArtifactKind {
	case artifact.ArtifactKindLocalDir:
		sourceDir, err := filepath.Abs(item.LocalPath)
		if err != nil {
			return domain.Prepared{}, stageError("plan", item, err)
		}
		report("download", "已选用本地目录", 40, 0, 0, 0)
		files, err := planFiles(ctx, sourceDir, work, true, game, item, report)
		if err != nil {
			return domain.Prepared{}, stageError("plan", item, err)
		}
		return domain.Prepared{Component: item, Files: files}, nil
	case artifact.ArtifactKindLocalZip:
		archive, err := filepath.Abs(item.LocalPath)
		if err != nil {
			return domain.Prepared{}, stageError("download", item, err)
		}
		snapshot := filepath.Join(work.path, "archive.zip")
		if err := snapshotArchive(ctx, archive, snapshot, work); err != nil {
			return domain.Prepared{}, stageError("download", item, err)
		}
		report("download", "已读取本地 ZIP", 40, 0, 0, 0)
		files, err := planArchive(ctx, snapshot, work, game, item, false, report)
		return domain.Prepared{Component: item, Files: files, Archive: archive}, err
	default:
		return prepareRemote(ctx, buffer, work, game, item, report)
	}
}

// 职责：创建独立工作目录。使用：优先在缓存同卷准备，不能安全创建时使用系统临时目录。边界：始终避开受管子树及导入来源。
func createWorkspace(buffer, managed, source string) (string, bool, error) {
	var bufferErr error
	if source == "" || !directoryContains(source, buffer) {
		if bufferErr = directoryChain(buffer, true); bufferErr == nil {
			var work string
			work, bufferErr = os.MkdirTemp(buffer, "engine-stage-")
			if bufferErr == nil {
				return work, true, nil
			}
		}
	}
	work, err := createTempWorkspace(managed, source)
	if err != nil && bufferErr != nil {
		return "", false, fmt.Errorf("缓存目录不可用：%v；创建临时目录：%w", bufferErr, err)
	}
	return work, false, err
}

// 职责：在系统临时目录建立独立工作区。使用：缓存不可写或空间不足时切换一次。边界：避开 BepInEx 受管目录及导入来源。
func createTempWorkspace(managed, source string) (string, error) {
	temp, err := filepath.Abs(os.TempDir())
	if err != nil {
		return "", err
	}
	if directoryContains(managed, temp) || (source != "" && directoryContains(source, temp)) {
		return "", fmt.Errorf("没有与 BepInEx 和导入来源隔离的暂存目录")
	}
	if err := directoryChain(temp, false); err != nil {
		return "", err
	}
	return os.MkdirTemp(temp, "engine-stage-")
}

// 职责：识别文件系统写入空间不足。使用：决定是否切换暂存目录。边界：普通路径或内容错误原样返回。
func diskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) ||
		(runtime.GOOS == "windows" && (errors.Is(err, syscall.Errno(112)) || errors.Is(err, syscall.Errno(39))))
}

// 职责：附加失败阶段和组件信息。使用：文件获取、解压和规划的返回边界。边界：底层错误仍可展开。
func stageError(stage string, item domain.Component, err error) error {
	var server string
	if address, parseErr := url.Parse(strings.TrimSpace(item.DownloadURL)); parseErr == nil && address.Hostname() != "" {
		server = address.Scheme + "://" + address.Host
	}
	return &contract.ArtifactInstallError{
		Stage: stage, PackageKey: item.PackageKey, ComponentKey: item.ComponentKey,
		ComponentName: item.DisplayName, ComponentVersion: item.Version, DownloadURL: server, Err: err,
	}
}
