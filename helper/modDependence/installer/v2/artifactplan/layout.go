package artifactplan

// 文件职责：在规划阶段统一检查普通模组目录。
// 使用：PlanFiles 遍历解压目录或手动来源时调用。
// 边界：跳过系统垃圾、拒绝框架和链接，保留无 DLL 的整合包清单。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	v2Artifact "DysonSphereBox/helper/modDependence/installer/v2/artifact"
	"DysonSphereBox/helper/modDependence/installer/v2/cancel"
	"DysonSphereBox/helper/modDependence/packagecheck"
)

// 职责：按原始目录识别框架和垃圾，逐个交付普通文件。使用：调用方只生成计划，整次遍历通过后才能复制。
// 边界：不依赖文件后缀判断整合包有效性，检查失败或取消时立即停止。
// 逻辑流：检查取消与目录项 => 跳过垃圾目录 => 拒绝框架和特殊文件 => 回调生成相对落点。
func walkInstallLayout(ctx context.Context, root string, artifact v2Artifact.Artifact, visit func(string, string) error) error {
	return filepath.WalkDir(root, func(source string, entry os.DirEntry, walkErr error) error {
		if err := cancel.Check(ctx); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if source != root && packagecheck.IsGarbagePath(entry.Name()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.IsDir() && !entry.Type().IsRegular() {
			return fmt.Errorf("模组包含链接或特殊文件: %s", entry.Name())
		}
		relative, err := filepath.Rel(root, source)
		if err != nil {
			return err
		}
		if source == root {
			return packagecheck.CheckFramework(entry.Name(), entry.IsDir())
		}
		if err := packagecheck.CheckFramework(relative, entry.IsDir()); err != nil {
			return fmt.Errorf("%s: %w", artifact.DisplayName, err)
		}
		if entry.IsDir() {
			return nil
		}
		return visit(source, filepath.ToSlash(relative))
	})
}
