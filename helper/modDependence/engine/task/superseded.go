package task

// 文件职责：筛选已经完成或因当前安装变更而过期的模组任务。
// 使用：服务核对稳定安装登记后，在同一事务中调用。
// 边界：任务层只读取和清理任务表，稳定安装和游戏文件由调用方负责。

import (
	"encoding/json"
	"slices"

	state "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoremeta"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// ForgetSuperseded 职责：清理完成入口及已失效的待处理任务；使用：服务验证登记成功后传入目标根、稳定入口和版本替换；边界：仅删除当前根的有效记录，无根旧数据须有对应的明确替换。
func ForgetSuperseded(tx *gorm.DB, target, root string, installedRoots map[string]bool, replacements map[string]string) error {
	keys := []string{target}
	successors := make(map[string][]string)
	addSuccessor := func(key string) {
		if parsed, ok := domain.ParseThunderstoreKey(key); ok {
			identity := parsed.Identity()
			successors[identity] = append(successors[identity], parsed.Version)
		}
	}
	for key := range installedRoots {
		addSuccessor(key)
	}
	for _, key := range replacements {
		addSuccessor(key)
	}
	if len(successors) == 0 {
		return Forget(tx, keys...)
	}

	var pending []installed.ModInstallTask
	if err := tx.Select("package_key", "intent").Where("state IN ?", []state.State{
		state.StateConflict, state.StateFailed,
	}).Find(&pending).Error; err != nil {
		return err
	}
	for _, row := range pending {
		var saved Intent
		if err := json.Unmarshal(row.Intent, &saved); err != nil || saved.Pack.Key != row.PackageKey {
			continue
		}
		if saved.Root == "" {
			if replacements[row.PackageKey] != "" {
				keys = append(keys, row.PackageKey)
			}
			continue
		}
		if saved.CheckRoot(root) != nil {
			continue
		}
		if installedRoots[row.PackageKey] || replacements[row.PackageKey] != "" ||
			replacements[saved.PreviousKey] != "" || hasNewerSuccessor(row.PackageKey, successors) {
			keys = append(keys, row.PackageKey)
		}
	}
	return Forget(tx, keys...)
}

// hasNewerSuccessor 职责：判断同一包是否有严格递增的替换版本；使用：筛选过期任务；边界：无效键和不同作者或包名的版本不能授权清理。
func hasNewerSuccessor(key string, successors map[string][]string) bool {
	parsed, ok := domain.ParseThunderstoreKey(key)
	if !ok {
		return false
	}
	return slices.ContainsFunc(successors[parsed.Identity()], func(candidate string) bool {
		return thunderstoremeta.IsNewerVersion(candidate, parsed.Version)
	})
}
