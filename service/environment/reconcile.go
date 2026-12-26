package environment

// 文件职责：启动阶段只读核对环境资源索引、同步状态并预热本机资源扫描。
// 使用：App 启动恢复完成后调用 ReconcileLocalResourceStates。
// 边界：只删除数据库中的失效索引和同步证据，不创建、删除、移动或覆盖任何磁盘文件。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"time"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/helper/modDependence/modownership"
	environmentModel "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// ReconcileLocalResourceStates 对账本机 Mod、蓝图索引和同步状态，并预热机甲与球壳扫描缓存。
// 职责：清理确认消失的库源，保留模组的修复依据，并复核其余状态。
// 使用：启动恢复结束后静默调用；边界：有在途操作立即跳过，不改动资源文件，跨根或路径存疑时保留同步证据。
// 逻辑流：1. 尝试独占环境操作窗口 => 2. 校验库源与登记路径 => 3. 事务清理失效记录 => 4. 复核其余文件并预热扫描。
func ReconcileLocalResourceStates(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	release, acquired := activeEnvironmentOperations.tryBeginRecovery()
	if !acquired {
		return nil
	}
	defer release()
	if core.GLOBAL.DB == nil {
		return nil
	}

	service := &EnvironmentManagerService{}
	resolver := environmentHelper.Resolver{}
	currentRoots := map[string]string{
		"mod":       service.currentTargetRootForKind("mod"),
		"blueprint": service.currentTargetRootForKind("blueprint"),
	}
	db := core.GLOBAL.DB.WithContext(ctx)
	kinds := []string{"blueprint"}
	releaseMod, modErr := service.acquireReadyModWrite()
	modReady := modErr == nil
	if modReady {
		defer releaseMod()
		kinds = append(kinds, "mod")
	}
	items := make([]environmentModel.EnvItem, 0)
	if err := db.Select("id", "kind", "library_path", "state").Where("kind IN ?", kinds).Find(&items).Error; err != nil {
		return err
	}
	var records []environmentModel.EnvSyncedFile
	if err := db.Select("item_id", "kind", "target_root_path", "target_path", "relative_path").Where("kind IN ?", kinds).Find(&records).Error; err != nil {
		return err
	}
	filesByItem := make(map[string][]environmentModel.EnvSyncedFile)
	for _, record := range records {
		filesByItem[record.ItemID] = append(filesByItem[record.ItemID], record)
	}
	var ownership modownership.Status
	pendingDeletes := map[string]bool{}
	if modReady {
		var err error
		ownership, err = modownership.ReadStatus(db)
		if err != nil {
			return err
		}
		var ids []string
		if err := service.pendingModDeleteRows(db).Pluck("item_id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			pendingDeletes[id] = true
		}
	}
	for _, item := range items {
		// 切换双方保留同步证据，不能因暂时缺少目标或库源而自动解除。
		if paused, active := ownership.LocalState(item.ID); item.Kind == "mod" && (paused || active || pendingDeletes[item.ID]) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		sourcePath, err := resolver.ResolveLibraryPath(item.Kind, item.LibraryPath)
		if err != nil {
			// 无效路径不能证明资源已经消失，保留原始记录。
			continue
		}
		_, statErr := os.Lstat(sourcePath)
		missingSource := errors.Is(statErr, fs.ErrNotExist)
		if statErr != nil && !missingSource {
			continue
		}
		files := filesByItem[item.ID]
		// 两个方向的模组修复都依赖原始坐标，即使一侧完全消失也要保留登记。
		if item.Kind == "mod" && len(files) > 0 {
			continue
		}
		if !missingSource {
			switch item.State {
			case environmentHelper.EnvironmentStateEnabled, environmentHelper.EnvironmentStateMissing, environmentHelper.EnvironmentStateConflict:
			default:
				continue
			}
			if len(files) == 0 {
				continue
			}
		}
		// 即使库源同时消失，也不能丢弃旧游戏目录的文件归属证据。
		canClean := true
		for _, synced := range files {
			if synced.Kind != item.Kind || !envpath.MatchesSyncTarget(synced, currentRoots[item.Kind]) {
				canClean = false
				break
			}
		}
		if canClean && !missingSource {
			for _, synced := range files {
				if err := ctx.Err(); err != nil {
					return err
				}
				if _, err := os.Lstat(synced.TargetPath); !errors.Is(err, fs.ErrNotExist) {
					canClean = false
					break
				}
			}
		}
		if !canClean {
			continue
		}
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("item_id = ? AND kind = ?", item.ID, item.Kind).Delete(&environmentModel.EnvSyncedFile{}).Error; err != nil {
				return err
			}
			if missingSource {
				return tx.Where("id = ? AND kind = ?", item.ID, item.Kind).Delete(&environmentModel.EnvItem{}).Error
			}
			return tx.Model(&environmentModel.EnvItem{}).Where("id = ? AND kind = ?", item.ID, item.Kind).Updates(map[string]interface{}{
				"state":      environmentHelper.EnvironmentStateDisabled,
				"updated_at": time.Now(),
			}).Error
		}); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := service.refreshManagedStateWithModPermit("all", modReady); err != nil {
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
