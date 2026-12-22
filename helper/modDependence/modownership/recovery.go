package modownership

// 文件职责：把旧来源备份的生命周期接入 V2 提交、失败、框架卸载和启动恢复。
// 使用：安装成功与版本迁移共用同一事务；中断时先撤销 V2 现有会话，再恢复被移出的来源。
// 边界：普通缓存清理不能触碰已生效的来源备份；无法证实当前目录或状态时保留现场。

import (
	"encoding/json"
	"errors"
	"fmt"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	"DysonSphereBox/helper/modDependence/installer/v2/sessionstate"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// RetireForBepInExUninstall 职责：随框架卸载退役当前根及失去市场归属的切换备份。
// 使用：在清除市场记录和当前根同步记录的事务内调用，仅在提交成功后执行返回的回收函数。
// 边界：保留其他根的纯本机操作和仍有同步记录的本机状态，不操作资源库镜像；回收失败由启动恢复重试。
// 逻辑流：1. 核验切换证据并标记退役 => 2. 复位无剩余同步记录的模组 => 3. 提交后按证据逐个丢弃备份。
func RetireForBepInExUninstall(tx *gorm.DB, bepInExRoot string) (func() error, error) {
	journals, err := readJournals(tx, preparing, pending, held)
	if err != nil {
		return nil, err
	}
	var cleanup []*journal
	var localIDs []string
	for _, j := range journals {
		if !installpath.Equal(j.Root, bepInExRoot) && j.PackageKey == "" && j.ComponentKey == "" {
			continue
		}
		if err := j.transition(tx, retired); err != nil {
			return nil, err
		}
		cleanup = append(cleanup, j)
		if j.LocalID != "" {
			localIDs = append(localIDs, j.LocalID)
		}
	}
	if len(localIDs) > 0 {
		remaining := tx.Model(&em.EnvSyncedFile{}).Select("item_id").Where("kind = ?", "mod")
		if err := tx.Model(&em.EnvItem{}).Where("kind = ? AND id IN ? AND id NOT IN (?)", "mod", localIDs, remaining).
			Update("state", environment.EnvironmentStateDisabled).Error; err != nil {
			return nil, err
		}
	}
	return func() error {
		var failures []error
		for _, j := range cleanup {
			if err := j.discard(core.GLOBAL.DB); err != nil {
				failures = append(failures, err)
			}
		}
		return errors.Join(failures...)
	}, nil
}

// CommitRemote 职责：随 V2 主包提交持有本机旧版，升级只迁移接管方身份。使用：SaveRemotePackage 的事务内调用。边界：不移除任何备份。
func CommitRemote(tx *gorm.DB, key string, replacements []sessionstate.VersionReplacement) error {
	js, err := readJournals(tx, pending, held)
	if err != nil {
		return err
	}
	for _, j := range js {
		if j.Active != remote {
			continue
		}
		if j.status == pending && j.PackageKey == key {
			if err := j.transition(tx, held); err != nil {
				return err
			}
			if j.LocalID != "" {
				if err := tx.Model(&em.EnvItem{}).Where("kind = ? AND id = ?", "mod", j.LocalID).Update("state", environment.EnvironmentStateDisabled).Error; err != nil {
					return err
				}
			}
		}
		changed := false
		for _, pair := range replacements {
			if j.ComponentKey == pair.OldComponentKey {
				j.ComponentKey = pair.NewComponentKey
				changed = true
			}
			if j.PackageKey == pair.OldComponentKey {
				j.PackageKey = pair.NewComponentKey
				changed = true
			}
		}
		if changed {
			raw, err := json.Marshal(j)
			if err != nil {
				return err
			}
			if err := tx.Model(&em.EnvOperation{}).Where("id = ? AND operation = ?", j.id, operation).Update("detail_json", datatypes.JSON(raw)).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// RollbackRemote 职责：在本次 V2 会话已完全撤销后恢复暂停的本机资源。使用：安装失败、取消及恢复。边界：只撤销本包未提交的切换。
func RollbackRemote(db *gorm.DB, key string) error {
	js, err := readJournals(db, preparing, pending)
	if err != nil {
		return err
	}
	for _, j := range js {
		if j.Active == remote && j.PackageKey == key {
			if err := j.undo(db); err != nil {
				return err
			}
		}
	}
	return nil
}

// Recover 职责：启动时按操作顺序逆序恢复未提交的文件变更。使用：在 V2 安装恢复之后、普通环境对账之前执行。边界：运行中或等待冲突的 V2 会话仍有自己的撤销责任。
// 逻辑流：清理已释放的备份，撤销未提交的本机操作，在确认安装器已回滚后恢复旧来源。
func Recover(db *gorm.DB) error {
	js, err := readJournals(db, retired, preparing, pending)
	if err != nil {
		return err
	}
	var failures []error
	for _, j := range js {
		if j.status == retired || j.status == preparing {
			if err := j.discard(db); err != nil {
				failures = append(failures, err)
			}
			continue
		}
		if j.Active == remote {
			var r im.ModInstalledPackage
			result := db.Where("package_key = ?", j.PackageKey).Take(&r)
			if result.Error != nil && !errors.Is(result.Error, gorm.ErrRecordNotFound) {
				return result.Error
			}
			if result.Error == nil && r.InstallState != "failed" {
				return fmt.Errorf("来源备份仍有未结束的安装会话：%s", j.PackageKey)
			}
		}
		if err := j.undo(db); err != nil {
			return errors.Join(append(failures, err)...)
		}
	}
	return errors.Join(failures...)
}
