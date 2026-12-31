package install

// 文件职责：生成仅包含框架核心和 Doorstop 的安装或修复计划。
// 使用：安装包解压后或已有框架需要修复配置时调用。
// 边界：保留现有插件、补丁、BepInEx 配置和非官方核心扩展，发布错误由框架事务恢复。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/modDependence/bepinex/config"
	"DysonSphereBox/helper/modDependence/bepinex/mutation"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	"DysonSphereBox/helper/modDependence/fileops"
)

// applyFramework 职责：生成框架文件变更并验证发布后的前置状态；使用：调用方持有共用写锁；边界：packRoot 为空只修复 Doorstop，未验证的布局不落盘。
func applyFramework(ctx context.Context, gameDir, packRoot string) error {
	if err := mutation.CheckCurrentGame(gameDir); err != nil {
		return err
	}
	prepared, err := os.MkdirTemp("", "dsbox-framework-prepare-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(prepared)
	changes := make([]mutation.Change, 0)
	if packRoot != "" {
		contents := filepath.Join(packRoot, "BepInEx", "core")
		overlay := filepath.Join(prepared, "BepInEx", "core")
		if err := os.MkdirAll(overlay, 0o755); err != nil {
			return err
		}
		if err := fileops.CopyDirectoryContentsWithContext(ctx, contents, overlay); err != nil {
			return err
		}
		if needs, err := frameworkChanges(gameDir, prepared, "BepInEx"); err != nil {
			return err
		} else {
			changes = append(changes, needs...)
		}
		for _, name := range []string{"winhttp.dll", ".doorstop_version"} {
			path := filepath.Join(packRoot, name)
			if _, err := fileops.FileIdentity(path); err != nil {
				if name == ".doorstop_version" && os.IsNotExist(err) {
					continue
				}
				return err
			}
			changes = append(changes, mutation.Change{RelativePath: name, Source: path})
		}
	}
	doorstop, err := prepareDoorstop(gameDir, packRoot, prepared)
	if err != nil {
		return err
	}
	if doorstop != nil {
		changes = append(changes, *doorstop)
	}
	if len(changes) == 0 {
		return nil
	}
	_, err = mutation.Run(ctx, core.GLOBAL.DB, gameDir, changes, func() error {
		status := bepinexStatus.CheckBepInExStatus(gameDir)
		if !status.Installed {
			return fmt.Errorf("BepInEx 安装不完整：%s", strings.Join(status.MissingFiles, "、"))
		}
		return nil
	}, nil)
	return err
}

// frameworkChanges 职责：合并框架核心，遇到未创建目录时整棵子树暂存；使用：只遍历已筛选的核心布局；边界：现有目录中的额外文件不会进入替换计划。
func frameworkChanges(gameDir, prepared, relative string) ([]mutation.Change, error) {
	target := filepath.Join(gameDir, relative)
	source := filepath.Join(prepared, relative)
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return []mutation.Change{{RelativePath: relative, Source: source}}, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := fileops.FileIdentity(target); err != nil {
		return nil, err
	}
	sourceInfo, err := os.Lstat(source)
	if err != nil {
		return nil, err
	}
	if info.IsDir() != sourceInfo.IsDir() {
		return nil, fmt.Errorf("已有文件占用框架路径: %s", target)
	}
	if !info.IsDir() {
		return []mutation.Change{{RelativePath: relative, Source: source}}, nil
	}
	children, err := os.ReadDir(source)
	if err != nil {
		return nil, err
	}
	var changes []mutation.Change
	for _, child := range children {
		next, err := frameworkChanges(gameDir, prepared, filepath.Join(relative, child.Name()))
		if err != nil {
			return nil, err
		}
		changes = append(changes, next...)
	}
	return changes, nil
}

// prepareDoorstop 职责：基于当前 Doorstop 配置生成最小修改；使用：框架安装或修复的准备阶段；边界：保留用户设置，拒绝覆盖已明确绑定到其他程序集的配置。
func prepareDoorstop(gameDir, packRoot, prepared string) (*mutation.Change, error) {
	const name = "doorstop_config.ini"
	source := filepath.Join(gameDir, name)
	existing := true
	if _, err := fileops.FileIdentity(source); os.IsNotExist(err) && packRoot != "" {
		existing = false
		source = filepath.Join(packRoot, name)
		if _, err := fileops.FileIdentity(source); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		return nil, err
	}
	var previous string
	if existing {
		configured, ours, err := config.DoorstopTarget(gameDir)
		if err != nil {
			return nil, err
		}
		if configured && !ours {
			return nil, errors.New("已有 Doorstop 配置指向其他程序集，已保留原配置")
		}
		if config.IsDoorstopConfigValid(gameDir) {
			return nil, nil
		}
		digest := sha256.Sum256(raw)
		previous = hex.EncodeToString(digest[:])
	}
	path := filepath.Join(prepared, name)
	if err := os.WriteFile(path, config.RepairContent(raw), 0o644); err != nil {
		return nil, err
	}
	return &mutation.Change{RelativePath: name, Source: path, ExpectedDigest: &previous}, nil
}
