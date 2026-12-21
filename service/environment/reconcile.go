package environment

// 文件职责：启动阶段只读核对环境资源索引、同步状态并预热本机资源扫描。
// 使用：App 启动恢复完成后调用 ReconcileLocalResourceStates。
// 边界：只删除数据库中的失效索引和同步证据，不创建、删除、移动或覆盖任何磁盘文件。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	environmentModel "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// ReconcileLocalResourceStates 对账本机 Mod、蓝图索引和同步状态，并预热机甲与球壳扫描缓存。
// 职责：清理数据库内已不存在的库源和游戏侧已全删的同步证据；使用：应用启动静默同步；边界：不触碰任何用户磁盘文件，取消上下文立即停止后续步骤。
func ReconcileLocalResourceStates(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if core.GLOBAL.DB == nil {
		return nil
	}
	resolver := environmentHelper.Resolver{}
	roots := map[string]string{}
	for _, kind := range []string{"mod", "blueprint"} {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := "blueprints"
		if kind == "mod" {
			name = "plugins"
		}
		root, err := resolver.LibraryRoot(name)
		if err != nil {
			return err
		}
		roots[kind] = root
	}
	items := make([]environmentModel.EnvItem, 0)
	if err := core.GLOBAL.DB.WithContext(ctx).Where("kind IN ?", []string{"mod", "blueprint"}).Find(&items).Error; err != nil {
		return err
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		root := roots[item.Kind]
		sourcePath, valid := localResourceSourcePath(root, item.LibraryPath)
		missingSource := !valid
		if !missingSource {
			_, statErr := os.Lstat(sourcePath)
			missingSource = errors.Is(statErr, fs.ErrNotExist)
		}
		if missingSource {
			if err := core.GLOBAL.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if err := tx.Where("item_id = ?", item.ID).Delete(&environmentModel.EnvSyncedFile{}).Error; err != nil {
					return err
				}
				return tx.Where("id = ?", item.ID).Delete(&environmentModel.EnvItem{}).Error
			}); err != nil {
				return err
			}
			continue
		}
		if item.State != environmentHelper.EnvironmentStateEnabled {
			continue
		}
		files := make([]environmentModel.EnvSyncedFile, 0)
		if err := core.GLOBAL.DB.WithContext(ctx).Where("item_id = ?", item.ID).Find(&files).Error; err != nil {
			return err
		}
		if len(files) == 0 {
			continue
		}
		allMissing := true
		for _, synced := range files {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, statErr := os.Lstat(synced.TargetPath); !errors.Is(statErr, fs.ErrNotExist) {
				allMissing = false
				break
			}
		}
		if allMissing {
			if err := core.GLOBAL.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if err := tx.Where("item_id = ?", item.ID).Delete(&environmentModel.EnvSyncedFile{}).Error; err != nil {
					return err
				}
				return tx.Model(&environmentModel.EnvItem{}).Where("id = ?", item.ID).Updates(map[string]interface{}{
					"state":      environmentHelper.EnvironmentStateDisabled,
					"updated_at": time.Now(),
				}).Error
			}); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := (&EnvironmentManagerService{}).refreshManagedStateWithoutOperation("all"); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, _ = environmentHelper.ScanManagedAssets("mecha", "")
	if err := ctx.Err(); err != nil {
		return err
	}
	_, _ = environmentHelper.ScanManagedAssets("shell", "")
	return ctx.Err()
}

func localResourceSourcePath(root, libraryPath string) (string, bool) {
	if root == "" || strings.TrimSpace(libraryPath) == "" || filepath.IsAbs(libraryPath) {
		return "", false
	}
	path := filepath.Join(root, filepath.FromSlash(libraryPath))
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) || filepath.Clean(rel) == "." {
		return "", false
	}
	return path, true
}
