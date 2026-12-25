package archive

// 文件职责：将已校验的 BepInEx ZIP 写入独立暂存目录并发布。
// 使用：框架下载或缓存命中后。
// 边界：失败时回收本次半成品，上一份解压目录保留到本次完成。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/bepinex/contract"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/marketplace/cachelease"
	"DysonSphereBox/helper/modDependence/packagecheck"
)

// extractionTargets 职责：协调重复的框架解压。使用：同一缓存和版本的重试。边界：仅串行同一目标的暂存与发布。
var extractionTargets cachelease.Group

// PackageName 职责：校验框架缓存名称。使用：下载或解压前。边界：保留既有名称格式，拒绝不明确的 Windows 路径。
func PackageName(pkg *contract.BepInExPackage) (string, error) {
	if pkg == nil {
		return "", fmt.Errorf("缺少 BepInEx 包元数据")
	}
	for _, part := range []string{pkg.Owner, pkg.Name, pkg.Version} {
		if strings.Contains(part, "/") || packagecheck.CheckRelativePath(part) != nil {
			return "", fmt.Errorf("BepInEx 包名称或版本无效")
		}
	}
	name := strings.Join([]string{pkg.Owner, pkg.Name, pkg.Version}, "-")
	if len(name) > 210 {
		return "", fmt.Errorf("BepInEx 缓存名称过长")
	}
	return name, nil
}

// CacheDirectory 职责：定位并创建框架缓存目录。使用：下载和解压前。边界：从卷根检查父链，不沿目录链接写入。
func CacheDirectory(dir string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("缺少 BepInEx 缓存目录")
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	root := filepath.VolumeName(absolute) + string(os.PathSeparator)
	if err := fileops.EnsureSafeDirectory(root, absolute); err != nil {
		return "", err
	}
	return absolute, nil
}

// ExtractPackage 职责：发布完整框架解压目录。使用：框架安装。边界：返回专用缓存中的目录。
func ExtractPackage(bufferDir string, zipPath string, pkg *contract.BepInExPackage) (string, error) {
	return ExtractPackageWithContext(context.Background(), bufferDir, zipPath, pkg)
}

// ExtractPackageWithContext 职责：解压和发布框架 ZIP，并传递取消信号。使用：可取消的框架安装。边界：只写专用缓存目录。
// 逻辑流：检查归档与目标 => 私有目录解压 => 保留旧副本直至新目录替换成功 => 清理暂存文件。
func ExtractPackageWithContext(ctx context.Context, bufferDir string, zipPath string, pkg *contract.BepInExPackage) (string, error) {
	if ctx.Err() != nil {
		return "", fileops.ErrInstallCancelled
	}
	name, err := PackageName(pkg)
	if err != nil {
		return "", err
	}
	buffer, err := CacheDirectory(bufferDir)
	if err != nil {
		return "", err
	}
	extractPath := filepath.Join(buffer, "extract-"+name)
	unlock, err := extractionTargets.Lock(ctx, extractPath, "")
	if err != nil {
		return "", fileops.ErrInstallCancelled
	}
	defer unlock(nil)
	reader, entries, err := openPackage(ctx, zipPath, pkg)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	work, err := os.MkdirTemp(buffer, ".dsbox-bepinex-extract-")
	if err != nil {
		return "", err
	}
	keepWork := false
	defer func() {
		if !keepWork {
			_ = os.RemoveAll(work)
		}
	}()
	stage := filepath.Join(work, "new")
	if err := os.Mkdir(stage, 0o700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(stage)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if err := packagecheck.ExtractZipFile(ctx, entry, root); err != nil {
			root.Close()
			if ctx.Err() != nil {
				return "", fileops.ErrInstallCancelled
			}
			return "", err
		}
	}
	if err := root.Close(); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", fileops.ErrInstallCancelled
	}
	if info, err := os.Lstat(extractPath); err == nil {
		if info.Mode().Type() != os.ModeDir {
			return "", fmt.Errorf("框架解压路径被占用：%s", extractPath)
		}
		previous := filepath.Join(work, "previous")
		if err := fileops.MoveNew(extractPath, previous); err != nil {
			return "", err
		}
		if err := fileops.MoveNew(stage, extractPath); err != nil {
			restoreErr := fileops.MoveNew(previous, extractPath)
			keepWork = restoreErr != nil
			return "", fileops.WithRollback(err, restoreErr)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	} else if err := fileops.MoveNew(stage, extractPath); err != nil {
		return "", err
	}
	return extractPath, nil
}
