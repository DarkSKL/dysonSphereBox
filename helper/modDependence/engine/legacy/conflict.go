package legacy

// 文件职责：核对旧安装冲突的原游戏根并迁移尚未发布的冲突。
// 使用：旧会话恢复中，当前游戏目录为空或已切换时调用。
// 边界：只使用路径文本和数据库登记，不访问原游戏目录，不授予已有文件的覆盖权限。

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// declaredConflictRoot 职责：从绝对目标和相对目标核对原 BepInEx 根；使用：迁移旧冲突；边界：相对目标缺失时无法脱离当前配置定位。
func declaredConflictRoot(conflict contract.InstallConflictDTO) (string, error) {
	target := conflict.TargetPath
	volume := filepath.VolumeName(target)
	slashTarget := filepath.ToSlash(target)
	if !filepath.IsAbs(target) || filepath.Clean(target) != target || strings.HasPrefix(slashTarget, "//?/") ||
		strings.HasPrefix(slashTarget, "//./") || strings.ContainsAny(target[len(volume):], "<>:\"|?*\x00") {
		return "", fmt.Errorf("%w：绝对目标路径无效", errInvalidContinuation)
	}
	if conflict.RelativePath == "" {
		return "", nil
	}

	relative := strings.ReplaceAll(conflict.RelativePath, "\\", "/")
	native := filepath.FromSlash(relative)
	if !filepath.IsLocal(native) || filepath.Clean(native) != native || strings.ContainsAny(relative, "<>:\"|?*\x00") {
		return "", fmt.Errorf("%w：相对目标路径无效", errInvalidContinuation)
	}
	parts := strings.Split(relative, "/")
	if strings.EqualFold(parts[0], "BepInEx") {
		parts = parts[1:]
	}
	if len(parts) < 2 {
		return "", fmt.Errorf("%w：相对目标未定位 BepInEx 下的文件", errInvalidContinuation)
	}
	switch strings.ToLower(parts[0]) {
	case "plugins", "patchers", "monomod", "core", "config":
	default:
		return "", fmt.Errorf("%w：相对目标不是已知的 BepInEx 路径", errInvalidContinuation)
	}

	root := target
	for _, part := range slices.Backward(parts) {
		if strings.TrimRight(part, ". ") != part || !strings.EqualFold(filepath.Base(root), part) {
			return "", fmt.Errorf("%w：绝对与相对目标路径不一致", errInvalidContinuation)
		}
		root = filepath.Dir(root)
	}
	if !filepath.IsAbs(root) || !strings.EqualFold(filepath.Base(root), "BepInEx") {
		return "", fmt.Errorf("%w：无法确定原 BepInEx 根", errInvalidContinuation)
	}
	return root, nil
}

// migrateDetachedConflict 职责：在原根未选中时登记无写入的待确认任务；使用：冲突已通过文本校验后；边界：有写入或归属证据时保留旧行，历史决定须重新确认。
func migrateDetachedConflict(db *gorm.DB, row installed.ModInstalledPackage, intent task.Intent, snapshot contract.InstallProgressSnapshot) error {
	if intent.Root == "" {
		return fmt.Errorf("%w：缺少能确定原游戏目录的相对目标", errInvalidContinuation)
	}
	if !noWriteManifest(row.InstallManifest) {
		return fmt.Errorf("旧冲突仍有写入或登记恢复证据，请切回原游戏目录 %s", filepath.Dir(intent.Root))
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := checkUnownedComponents(tx, row.PackageKey); err != nil {
			return err
		}
		return finishMigration(tx, row, manifest{}, intent, snapshot)
	})
	if err != nil {
		return fmt.Errorf("旧冲突暂不能迁移，请切回原游戏目录 %s 核对恢复状态：%w", filepath.Dir(intent.Root), err)
	}
	return nil
}
