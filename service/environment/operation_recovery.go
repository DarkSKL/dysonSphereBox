package environment

// 文件职责：恢复中断的环境操作并限定临时文件清理范围。
// 使用：应用启动或显式恢复时在恢复窗口内执行。
// 边界：保留独立恢复流程负责的记录，未确认的游戏目录不纳入清理。

import (
	"errors"
	"fmt"
	"strings"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	environmentModel "DysonSphereBox/model/environment"
	modRecovery "DysonSphereBox/service/modDependence/recovery"
)

// resourceRecovery 职责：共用启动与运行时的旧布局检查结果；使用：环境恢复入口；边界：模组写入许可保护其检查状态。
var resourceRecovery modRecovery.Coordinator

// RecoverInterruptedOperations 恢复应用中断的文件和环境管理操作。
// 职责：将启动恢复和运行中重试汇合到同一个入口。
// 使用：启动和环境页进入时调用；用户释放占用或切回原目录后可再次调用。
// 边界：有活跃环境操作时本轮静默跳过，只收束已中断的事务。
func (service *EnvironmentManagerService) RecoverInterruptedOperations() (EnvironmentRecoverySummary, error) {
	summary := EnvironmentRecoverySummary{RemovedPaths: []string{}, FailedPaths: []string{}}
	db := core.GLOBAL.DB
	if db == nil {
		return summary, fmt.Errorf("环境管理数据库未初始化")
	}

	// 先避开正在执行的环境操作，再释放探测锁。市场导入先持索引锁，再登记环境操作。
	probe, available := activeEnvironmentOperations.tryBeginRecovery()
	if !available {
		return summary, nil
	}
	probe()

	err := resourceRecovery.Run(db, func(window modRecovery.Window) error {
		release, acquired := activeEnvironmentOperations.tryBeginRecovery()
		if !acquired {
			return nil
		}
		defer release()
		return service.recoverEnvironmentOperations(window, &summary)
	})
	return summary, err
}

// recoverEnvironmentOperations 职责：收束环境操作并清理各类资源的临时文件；使用：模组编排回调；边界：没有许可或仍有交叉证据时保留模组记录。
// 逻辑流：1. 在既有许可内恢复库删除及首次纳管 => 2. 按资源清理暂存并复核同步状态 => 3. 逐项标记成功。
func (service *EnvironmentManagerService) recoverEnvironmentOperations(window modRecovery.Window, summary *EnvironmentRecoverySummary) error {
	var failures []error
	syncReady := window.ModPermit && window.LibraryReady && window.ModFilesReady
	if window.ModPermit && window.LibraryReady {
		// 该服务副本只在当前许可内用于库恢复，复用现有持锁入口。
		locked := EnvironmentManagerService{modImportLocked: true}
		failures = append(failures, locked.recoverModLibraryDeletes(core.GLOBAL.DB, summary))
		if syncReady {
			if err := locked.recoverModInitialSyncs(core.GLOBAL.DB, summary); err != nil {
				failures = append(failures, err)
				syncReady = false
			}
		}
	}
	pending, err := service.listRecoverableEnvironmentOperations()
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	summary.PendingOperations += len(pending)
	if len(pending) == 0 {
		return errors.Join(failures...)
	}

	groups := make(map[string][]environmentModel.EnvOperation)
	var kinds []string
	for _, operation := range pending {
		if (operation.Kind == "mod" || operation.Kind == "all") && !window.ModFilesReady {
			continue
		}
		if (operation.Kind == "mod" || operation.Kind == "all") && operation.Operation == "initial_sync" && !syncReady {
			continue
		}
		if _, exists := groups[operation.Kind]; !exists {
			kinds = append(kinds, operation.Kind)
		}
		groups[operation.Kind] = append(groups[operation.Kind], operation)
	}
	if len(kinds) == 0 {
		return errors.Join(failures...)
	}

	managedState, stateErr := service.refreshManagedStateWithModPermit("all", window.ModFilesReady)
	if stateErr == nil {
		summary.ManagedState = &managedState
	} else {
		failures = append(failures, fmt.Errorf("托管状态复核失败：%w", stateErr))
	}

	for _, kind := range kinds {
		operations := groups[kind]
		target := service.buildTemporaryCleanupTarget(operations)
		if !syncReady || target.ModImportTemp == "" {
			// 蓝图或存档根可能与模组暂存重叠，即使本组没有模组导入也须保护。
			modTemp, _ := (environmentHelper.Resolver{}).LibraryRoot("environment", "import-tmp")
			target.ProtectedModRoots = append(target.ProtectedModRoots, modTemp)
		}
		cleanup := environmentHelper.CleanupInterruptedTemporaryFiles(target)
		summary.RemovedPaths = append(summary.RemovedPaths, cleanup.RemovedPaths...)
		summary.FailedPaths = append(summary.FailedPaths, cleanup.FailedPaths...)
		if len(cleanup.FailedPaths) > 0 {
			failures = append(failures, fmt.Errorf("%s 临时文件仍无法清理：%s。请解除占用后重新进入资源页", kind, strings.Join(cleanup.FailedPaths, "；")))
		}
		if stateErr != nil || len(cleanup.FailedPaths) > 0 {
			summary.FailedOperations += len(operations)
			continue
		}
		for _, operation := range operations {
			err := service.finishEnvironmentOperation(operation.ID, envOperationStatusRecovered, "环境操作已恢复", operationDetailPayload{
				Plan: map[string]interface{}{"recoveredFrom": operation.Status},
				Result: map[string]interface{}{
					"removedPathCount": len(cleanup.RemovedPaths),
					"retainedPaths":    cleanup.RetainedPaths,
					"checkedRecords":   managedState.CheckedRecords,
					"changedItems":     managedState.ChangedItems,
					"conflictItems":    managedState.ConflictItems,
					"missingItems":     managedState.MissingItems,
				},
				Issues: managedState.Issues,
			})
			if err != nil {
				summary.FailedOperations++
				failures = append(failures, fmt.Errorf("环境操作 %d 收尾失败：%w", operation.ID, err))
				continue
			}
			summary.RecoveredOperations++
		}
	}
	return errors.Join(failures...)
}

// listRecoverableEnvironmentOperations 查询需要启动恢复的环境操作。
// 职责：筛选 pending、running、committed、rollback 状态的 operation。
// 使用：RecoverInterruptedOperations 调用。
// 边界：只读取环境管理 operation 表，不处理系统日志。
func (service *EnvironmentManagerService) listRecoverableEnvironmentOperations() ([]environmentModel.EnvOperation, error) {
	records := []environmentModel.EnvOperation{}
	statuses := []string{
		envOperationStatusPending,
		envOperationStatusRunning,
		envOperationStatusCommitted,
		envOperationStatusRollback,
	}
	if err := core.GLOBAL.DB.Where("status IN ?", statuses).
		Where("operation NOT IN ?", []string{"bepinex_framework_mutation", "mod_source_switch", modDeleteOperation, "legacy_mod_install_archive"}).
		Order("id").Find(&records).Error; err != nil {
		return nil, err
	}
	return records, nil
}

// buildTemporaryCleanupTarget 职责：仅为已中断操作及所属类型选择受控清理范围；使用：环境恢复；边界：模组游戏目录和客户端库永远保留给登记恢复。
func (service *EnvironmentManagerService) buildTemporaryCleanupTarget(operations []environmentModel.EnvOperation) environmentHelper.TemporaryCleanupTarget {
	resolver := environmentHelper.Resolver{}
	var target environmentHelper.TemporaryCleanupTarget
	modLib, _ := resolver.LibraryRoot("plugins")
	gameMods := envpath.BepInExRoot(resolver.ResolveModRoot().Path)
	target.ProtectedModRoots = []string{modLib, gameMods}
	for _, op := range operations {
		if op.Kind == "mod" || op.Kind == "all" {
			if op.Operation == "import" || op.Operation == "initial_sync" {
				target.ModImportTemp, _ = resolver.LibraryRoot("environment", "import-tmp")
			}
		}
		if op.Kind == "blueprint" || op.Kind == "all" {
			target.BlueprintLibrary, _ = resolver.LibraryRoot("blueprints")
			if blueprint := resolver.ResolveBlueprintRoot(); !blueprint.NeedConfirm {
				target.BlueprintRoot = blueprint.Path
			}
		}
		if op.Kind == "save" || op.Kind == "all" {
			if saves := resolver.ResolveSaveRoot(); !saves.NeedConfirm {
				target.SaveRoot = saves.Path
			}
		}
	}
	return target
}
