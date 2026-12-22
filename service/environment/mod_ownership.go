package environment

// 文件职责：在既有模组操作锁内衔接文件计划与环境数据库的原子提交。
// 使用：环境管理服务的启用、禁用、市场原地更新和删除入口。
// 边界：不暴露新的 Wails 方法，不影响蓝图和其他资源。

import (
	"context"
	"fmt"
	"time"

	"DysonSphereBox/core"
	eh "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/modownership"
	em "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// applyModPlan 职责：同步库项并保存完整的新证据。使用：启用或持锁更新同一个库项。边界：确认失败不改动原文件，数据库写入失败逆序恢复。
// 逻辑流：核对来源及差异，确认并备份，提交游戏文件，原子替换同步记录和备份状态。
func (service *EnvironmentManagerService) applyModPlan(item eh.ModResource, layout eh.BepInExModSyncPlan) error {
	plan, err := modownership.NewPlan(core.GLOBAL.DB, layout.BepInExRoot)
	if err != nil {
		return err
	}
	files, err := plan.EnableLocal(item, layout)
	if err != nil {
		return err
	}
	if err := plan.Apply(context.Background()); err != nil {
		return err
	}
	return plan.Commit(func(tx *gorm.DB) error {
		record := modResourceToEnvItem(item, eh.EnvironmentStateEnabled, "library")
		if err := tx.Where("id = ? AND kind = ?", item.ID, "mod").Assign(record).FirstOrCreate(&record).Error; err != nil {
			return err
		}
		if err := tx.Where("item_id = ? AND kind = ?", item.ID, "mod").Delete(&em.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		if len(files) > 0 {
			return tx.CreateInBatches(&files, 100).Error
		}
		return nil
	})
}

// disableOwnedMod 职责：核验所有目标后禁用当前来源并恢复被备份的版本。使用：手动禁用、删除及市场更新。边界：持锁更新中的临时禁用保持原游戏文件，后续启用按同一 ID 计算差异。
// 逻辑流：拒绝暂停项，核验本轮会移除及恢复的文件，提交禁用记录，失败撤销文件变更。
func (service *EnvironmentManagerService) disableOwnedMod(id string, temporary bool) error {
	root, err := modownership.CurrentRoot()
	if err != nil {
		return err
	}
	p, err := modownership.NewPlan(core.GLOBAL.DB, root)
	if err != nil {
		return err
	}
	if err := p.GuardLocal(id); err != nil {
		return err
	}
	_, active := p.LocalState(id)
	if !active && !p.HasLocalFiles(id) {
		if path, err := service.modLibraryPathByID(id); err == nil {
			if err := service.rejectInstallerManagedMod(path); err != nil {
				return err
			}
		}
	}
	if err := p.DisableLocal(id); err != nil {
		return err
	}
	if temporary && active {
		return nil
	}
	if err := p.Apply(context.Background()); err != nil {
		return err
	}
	return p.Commit(func(tx *gorm.DB) error {
		if err := tx.Where("item_id = ? AND kind = ?", id, "mod").Delete(&em.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		return tx.Model(&em.EnvItem{}).Where("id = ? AND kind = ?", id, "mod").Updates(map[string]interface{}{"state": eh.EnvironmentStateDisabled, "updated_at": time.Now()}).Error
	})
}

// prepareModDelete 职责：统一单项和批量删除时的归属保护。使用：删除镜像前调用。边界：纯库副本不依赖游戏路径，暂停项不能丢失证据。
func (service *EnvironmentManagerService) prepareModDelete(id string) error {
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return err
	}
	paused, active := status.LocalState(id)
	if paused {
		return fmt.Errorf("本机模组正在备份中，请先卸载对应市场版本再删除")
	}
	files, err := service.loadSyncedFilesByItem(id, "mod")
	if err != nil {
		return err
	}
	if len(files) == 0 && !active {
		return nil
	}
	return service.disableOwnedMod(id, false)
}

// protectModEvidence 职责：阻止冲突处理或解除同步破坏尚在使用的备份。使用：手动解除、镜像回写和游戏侧恢复。边界：暂停和已切换两种状态都不能脱离原归属。
func (service *EnvironmentManagerService) protectModEvidence(id string) error {
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return err
	}
	if paused, active := status.LocalState(id); paused || active {
		return fmt.Errorf("该模组存在来源切换备份，请先安全退出当前来源")
	}
	return nil
}

// repairMod 职责：按用户明确确认的方向覆盖并更新同步证据。使用：环境冲突修复。边界：配置及外部归属不可回写。
func (service *EnvironmentManagerService) repairMod(id string, restoreGame bool) (EnvironmentOperationResult, error) {
	var empty EnvironmentOperationResult
	lib, err := service.modLibraryPathByID(id)
	if err != nil {
		return empty, err
	}
	library, err := (eh.Resolver{}).ResolveLibraryPath("mod", lib)
	if err != nil {
		return empty, err
	}
	root, err := modownership.CurrentRoot()
	if err != nil {
		return empty, err
	}
	p, err := modownership.NewPlan(core.GLOBAL.DB, root)
	if err != nil {
		return empty, err
	}
	rows, err := service.loadSyncedFilesByItem(id, "mod")
	if err != nil {
		return empty, err
	}
	if len(rows) == 0 {
		return empty, fmt.Errorf("未找到同步记录")
	}
	if err := p.RepairLocal(library, rows, restoreGame, service.replaceSyncedFileRecord); err != nil {
		return empty, err
	}
	if err := service.markEnvItemState(id, "mod", eh.EnvironmentStateEnabled); err != nil {
		return empty, err
	}
	message := "客户端镜像已用游戏侧更新"
	if restoreGame {
		message = "游戏侧已用客户端镜像恢复"
	}
	return service.loadConflictOperationResult(id, "mod", message)
}
