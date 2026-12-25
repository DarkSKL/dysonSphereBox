package install

// 文件职责：安装、跳过或修复当前游戏目录中的 BepInEx 前置框架。
// 使用：Mod 安装流程、BepInEx 服务和无头服务器准备流程在需要确保前置框架可用时调用。
// 边界：只处理 BepInEx 包下载、解压、复制和 Doorstop 修复；实际写入前检查占用，不管理市场状态。

import (
	"DysonSphereBox/core"
	bepinexArchive "DysonSphereBox/helper/modDependence/bepinex/archive"
	"DysonSphereBox/helper/modDependence/bepinex/contract"
	"DysonSphereBox/helper/modDependence/bepinex/mutation"
	"DysonSphereBox/helper/modDependence/bepinex/remote"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	"DysonSphereBox/helper/modDependence/fileops"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// InstallAt 职责：在指定的游戏目录安装、修复或确认 BepInEx；使用：调用方已预检目标并持共享写入许可。
// 边界：内部不改选目录，每次实际变更前以及提交时复核当前配置和游戏占用。
func InstallAt(ctx context.Context, gameDir string) (*contract.BepInExInstallResult, error) {
	if ctx.Err() != nil {
		return nil, fileops.ErrInstallCancelled
	}
	if err := mutation.CheckSelectedGame(gameDir); err != nil {
		return nil, err
	}
	if err := mutation.CheckAvailable(core.GLOBAL.DB, gameDir); err != nil {
		return nil, err
	}
	status := bepinexStatus.CheckBepInExStatus(gameDir)
	if status.CoreExists && status.PreloaderExists && status.WinHTTPExists && status.DoorstopExists && !status.DoorstopValid {
		if err := applyFramework(ctx, gameDir, ""); err != nil {
			return nil, err
		}
		status = bepinexStatus.CheckBepInExStatus(gameDir)
		return &contract.BepInExInstallResult{GameDir: gameDir, Installed: false, Skipped: true, Message: "BepInEx 已安装，已修复 Doorstop 配置", Status: status}, nil
	}
	if status.Installed {
		if err := mutation.CheckSelectedGame(gameDir); err != nil {
			return nil, err
		}
		return &contract.BepInExInstallResult{GameDir: gameDir, Installed: false, Skipped: true, Message: "BepInEx 已安装，已确认 Doorstop 配置", Status: status}, nil
	}
	if err := mutation.CheckCurrentGame(gameDir); err != nil {
		return nil, err
	}
	pkg, err := remote.ResolveLatestBepInExPackageWithContext(ctx)
	if err != nil {
		return nil, err
	}
	bufferDir, err := remote.BufferDir()
	if err != nil {
		return nil, err
	}
	zipPath, err := remote.DownloadPackageWithContext(ctx, bufferDir, pkg)
	if err != nil {
		return nil, err
	}
	extractPath, err := bepinexArchive.ExtractPackageWithContext(ctx, bufferDir, zipPath, pkg)
	if err != nil {
		return nil, err
	}
	packRoot := filepath.Join(extractPath, "BepInExPack")
	if info, err := os.Stat(packRoot); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("BepInEx package structure is invalid: missing BepInExPack")
	}
	if err := applyFramework(ctx, gameDir, packRoot); err != nil {
		return nil, err
	}
	nextStatus := bepinexStatus.CheckBepInExStatus(gameDir)
	if !nextStatus.Installed {
		return nil, fmt.Errorf("BepInEx install incomplete, missing: %s", strings.Join(nextStatus.MissingFiles, ", "))
	}
	return &contract.BepInExInstallResult{GameDir: gameDir, BufferDir: bufferDir, Installed: true, Skipped: false, Message: "BepInEx 安装完成", Package: pkg, ZipPath: zipPath, ExtractPath: extractPath, Status: nextStatus}, nil
}
