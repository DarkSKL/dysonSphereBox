package legacy

// 文件职责：编排早期 BepInEx 安装布局的文件迁移。
// 使用：模组恢复协调器确认文件可安全处理后，由 repairLayout 调用迁移入口。
// 边界：只编排历史迁移步骤，不处理普通安装、卸载、冲突恢复或前端进度。

import (
	"errors"
	"fmt"

	"DysonSphereBox/core"
	legacyPlan "DysonSphereBox/helper/modDependence/installer/migration/legacy/plan"
	legacyRecords "DysonSphereBox/helper/modDependence/installer/migration/legacy/records"
	legacyRepair "DysonSphereBox/helper/modDependence/installer/migration/legacy/repair"
)

// RepairScopedBepInExFiles 修复早期安装器把 plugins/patchers 文件裸露到根目录的问题。
// 职责：扫描数据库中仍指向 BepInEx/plugins/*.dll 或 BepInEx/patchers/*.dll 的受管理文件并迁移。
// 使用：恢复协调器按数据库和当前游戏根目录判断是否需要修复，迁移失败时可在后续恢复中重试。
// 边界：仅迁移归属和摘要均通过校验的文件，单项失败不阻止后续计划，所有错误合并返回。
// 逻辑流：1. 查询历史裸露文件记录 => 2. 构造目标路径计划 => 3. 排序避免目录阻塞 => 4. 校验哈希并移动文件 => 5. 更新数据库路径。
func RepairScopedBepInExFiles() error {
	if core.GLOBAL.DB == nil {
		return fmt.Errorf("database is not initialized")
	}

	records, err := legacyRecords.LoadScopedBepInExFileRecords()
	if err != nil {
		return err
	}
	plans := legacyPlan.BuildScopedFileRepairPlans(records)
	legacyPlan.SortScopedFileRepairPlans(plans)
	var failures []error
	for _, item := range plans {
		if err := legacyRepair.RepairScopedFile(item); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", item.Record.PackageKey, err))
		}
	}
	return errors.Join(failures...)
}
