package environment

// 文件职责：复核环境资源状态及登记路径。
// 使用：资源页刷新和中断恢复调用，逐项返回异常摘要。
// 边界：保留历史模组根兼容和写入许可检查，复核不自动覆盖文件。

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/helper/modDependence/modownership"
	environmentModel "DysonSphereBox/model/environment"

	"gorm.io/gorm"
)

// RefreshManagedState 复核已托管资源与真实目标文件的一致性。
// 职责：比较目标根、路径、文件存在性和 hash，标记缺失或冲突，并恢复已完全一致的异常资源。
// 使用：环境页进入、用户点击刷新或操作失败后调用。
// 边界：不会删除或覆盖任何真实文件；根目录变化时只标记冲突并保留旧绝对路径。
// 逻辑流：1. 创建复核 operation => 2. 解析当前目标根 => 3. 遍历同步记录核对 root/hash/存在性 => 4. 更新资源状态 => 5. 写入复核摘要。
func (service *EnvironmentManagerService) RefreshManagedState(kind string) (EnvironmentManagedStateSummary, error) {
	normalizedKind := environmentHelper.ManagedStateKind(kind)
	operationID, err := service.recordEnvironmentOperationStart("refresh_state", normalizedKind, "", map[string]interface{}{
		"kind": normalizedKind,
	})
	if err != nil {
		return EnvironmentManagedStateSummary{}, err
	}
	defer activeEnvironmentOperations.releaseOperation(operationID)

	summary, runErr := service.refreshManagedStateWithoutOperation(normalizedKind)
	summary.OperationID = operationID
	if runErr != nil {
		finishErr := service.finishEnvironmentOperation(operationID, envOperationStatusFailed, runErr.Error(), operationDetailPayload{
			Plan:    map[string]interface{}{"kind": normalizedKind},
			Failure: map[string]interface{}{"message": runErr.Error()},
		})
		if finishErr != nil {
			runErr = errors.Join(runErr, fmt.Errorf("环境操作 %d 收尾失败：%w", operationID, finishErr))
		}
		return EnvironmentManagedStateSummary{}, runErr
	}

	if err := service.finishEnvironmentOperation(operationID, envOperationStatusSuccess, "托管状态已复核", operationDetailPayload{
		Plan: map[string]interface{}{"kind": normalizedKind},
		Result: map[string]interface{}{
			"checkedRecords": summary.CheckedRecords,
			"checkedItems":   summary.CheckedItems,
			"changedItems":   summary.ChangedItems,
			"conflictItems":  summary.ConflictItems,
			"missingItems":   summary.MissingItems,
		},
		Issues: summary.Issues,
	}); err != nil {
		if normalizedKind == "mod" && summary.ChangedItems > 0 {
			service.reportAppliedModFinishFailure(operationID, "refresh_state", "", "托管状态已复核", err)
			return summary, nil
		}
		return EnvironmentManagedStateSummary{}, err
	}
	return summary, nil
}

// refreshManagedStateWithoutOperation 执行不包含 operation 生命周期的状态复核。
// 职责：按资源汇总全部同步证据，优先标记冲突，其次为缺失，证据完全一致时恢复启用。
// 使用：手动复核、启动恢复和静默对账在各自的操作窗口内调用。
// 边界：只更新数据库；无记录的资源不处理，正常证据只允许 missing 或 conflict 回到 enabled。
// 逻辑流：1. 读取同步证据 => 2. 对照当前根逐条复核 => 3. 按最终状态分组 => 4. 事务内只更新实际变化的资源。
func (service *EnvironmentManagerService) refreshManagedStateWithoutOperation(kind string) (EnvironmentManagedStateSummary, error) {
	if kind == "blueprint" {
		return service.refreshManagedStateWithModPermit(kind, false)
	}
	release, err := service.acquireReadyModWrite()
	if err != nil {
		if kind == "mod" {
			return EnvironmentManagedStateSummary{}, err
		}
		return service.refreshManagedStateWithModPermit(kind, false)
	}
	defer release()
	return service.refreshManagedStateWithModPermit(kind, true)
}

// refreshManagedStateWithModPermit 职责：复核可安全更新的同步记录；使用：刷新和启动对账；边界：未取得模组许可时保留原登记状态。
func (service *EnvironmentManagerService) refreshManagedStateWithModPermit(kind string, modReady bool) (EnvironmentManagedStateSummary, error) {
	if core.GLOBAL.DB == nil {
		return EnvironmentManagedStateSummary{}, fmt.Errorf("database is not initialized")
	}

	records := []environmentModel.EnvSyncedFile{}
	query := core.GLOBAL.DB.Model(&environmentModel.EnvSyncedFile{})
	if kind != "all" {
		query = query.Where("kind = ?", kind)
	}
	if err := query.Find(&records).Error; err != nil {
		return EnvironmentManagedStateSummary{}, err
	}

	summary := EnvironmentManagedStateSummary{Kind: kind, CheckedRecords: len(records), Issues: []EnvironmentManagedStateIssue{}}
	var ownership modownership.Status
	pendingDeletes := map[string]bool{}
	if modReady {
		var err error
		ownership, err = modownership.ReadStatus(core.GLOBAL.DB)
		if err != nil {
			return summary, err
		}
		var ids []string
		if err := service.pendingModDeleteRows(core.GLOBAL.DB).Pluck("item_id", &ids).Error; err != nil {
			return summary, err
		}
		for _, id := range ids {
			pendingDeletes[id] = true
		}
	}
	itemStateByID := map[string]string{}
	currentRoots := map[string]string{
		"mod":       service.currentTargetRootForKind("mod"),
		"blueprint": service.currentTargetRootForKind("blueprint"),
	}

	for _, record := range records {
		// 来源切换主动移出文件，旧清单必须保留到恢复完成。
		if paused, _ := ownership.LocalState(record.ItemID); record.Kind == "mod" && (!modReady || paused || pendingDeletes[record.ItemID]) {
			summary.CheckedRecords--
			continue
		}
		if _, checked := itemStateByID[record.ItemID]; !checked {
			itemStateByID[record.ItemID] = environmentHelper.EnvironmentStateEnabled
		}
		issue, hasIssue := service.inspectSyncedRecord(record, currentRoots[record.Kind])
		if !hasIssue {
			continue
		}
		summary.Issues = append(summary.Issues, issue)
		if previousState := itemStateByID[record.ItemID]; previousState == environmentHelper.EnvironmentStateConflict {
			continue
		}
		itemStateByID[record.ItemID] = issue.State
	}

	summary.CheckedItems = len(itemStateByID)
	if len(itemStateByID) == 0 {
		return summary, nil
	}

	idsByState := make(map[string][]string)
	for id, state := range itemStateByID {
		idsByState[state] = append(idsByState[state], id)
	}
	summary.ConflictItems = len(idsByState[environmentHelper.EnvironmentStateConflict])
	summary.MissingItems = len(idsByState[environmentHelper.EnvironmentStateMissing])
	now := time.Now()
	if err := core.GLOBAL.DB.Transaction(func(tx *gorm.DB) error {
		for state, ids := range idsByState {
			for batch := range slices.Chunk(ids, 500) {
				update := tx.Model(&environmentModel.EnvItem{}).Where("id IN ? AND state <> ?", batch, state)
				if state == environmentHelper.EnvironmentStateEnabled {
					update = update.Where("state IN ?", []string{environmentHelper.EnvironmentStateMissing, environmentHelper.EnvironmentStateConflict})
				}
				result := update.Updates(map[string]interface{}{"state": state, "updated_at": now})
				if result.Error != nil {
					return result.Error
				}
				summary.ChangedItems += int(result.RowsAffected)
			}
		}
		return nil
	}); err != nil {
		return EnvironmentManagedStateSummary{}, err
	}

	return summary, nil
}

// inspectSyncedRecord 复核单条同步记录。
// 职责：检查当前目标根、登记目标根、目标路径和 hash 是否仍一致。
// 使用：refreshManagedStateWithoutOperation 遍历同步文件时调用。
// 边界：只返回问题描述，不更新数据库，不删除任何文件。
func (service *EnvironmentManagerService) inspectSyncedRecord(record environmentModel.EnvSyncedFile, currentRoot string) (EnvironmentManagedStateIssue, bool) {
	issue := EnvironmentManagedStateIssue{
		ItemID:       record.ItemID,
		Kind:         record.Kind,
		RelativePath: record.RelativePath,
		TargetPath:   record.TargetPath,
		ExpectedRoot: currentRoot,
		RecordedRoot: record.TargetRootPath,
	}
	if currentRoot == "" {
		issue.State = environmentHelper.EnvironmentStateConflict
		issue.Reason = "missing_current_root"
		issue.Message = "当前目标根目录不可用，已标记冲突"
		return issue, true
	}
	if record.Kind == "mod" && !envpath.MatchesModRoot(record.TargetRootPath, currentRoot) || record.Kind != "mod" && !envpath.SameRecordedPath(record.TargetRootPath, currentRoot) {
		issue.State = environmentHelper.EnvironmentStateConflict
		issue.Reason = "root_changed"
		issue.Message = "目标根目录已变化，旧同步记录需要人工确认"
		return issue, true
	}
	if !envpath.MatchesSyncTarget(record, currentRoot) {
		issue.State = environmentHelper.EnvironmentStateConflict
		issue.Reason = "target_path_mismatch"
		issue.Message = "同步目标路径与当前根目录不一致，已标记冲突"
		return issue, true
	}
	if _, err := os.Stat(record.TargetPath); err != nil {
		if os.IsNotExist(err) {
			issue.State = environmentHelper.EnvironmentStateMissing
			issue.Reason = "missing_target"
			issue.Message = "目标文件缺失，已标记不可用"
			return issue, true
		}
		issue.State = environmentHelper.EnvironmentStateConflict
		issue.Reason = "target_stat_failed"
		issue.Message = fmt.Sprintf("无法读取目标文件状态: %v", err)
		return issue, true
	}
	if strings.TrimSpace(record.SHA256) == "" {
		issue.State = environmentHelper.EnvironmentStateConflict
		issue.Reason = "missing_hash"
		issue.Message = "同步记录缺少 hash，已标记冲突"
		return issue, true
	}
	currentSHA256, _, err := environmentHelper.HashFile(record.TargetPath)
	if err != nil {
		issue.State = environmentHelper.EnvironmentStateConflict
		issue.Reason = "hash_failed"
		issue.Message = fmt.Sprintf("计算目标文件 hash 失败: %v", err)
		return issue, true
	}
	if currentSHA256 != record.SHA256 {
		issue.State = environmentHelper.EnvironmentStateConflict
		issue.Reason = "hash_mismatch"
		issue.Message = "目标文件已被外部修改，已标记冲突"
		return issue, true
	}
	return EnvironmentManagedStateIssue{}, false
}

// currentTargetRootForKind 返回指定资源类型当前解析目标根。
// 职责：为禁用和复核提供同一套当前根目录判断。
// 使用：disableSyncedItem 和 inspectSyncedRecord 相关流程调用。
// 边界：只支持 mod、blueprint；其它类型返回空字符串。
func (service *EnvironmentManagerService) currentTargetRootForKind(kind string) string {
	resolver := environmentHelper.Resolver{}
	switch kind {
	case "mod":
		return envpath.BepInExRoot(resolver.ResolveModRoot().Path)
	case "blueprint":
		return resolver.ResolveBlueprintRoot().Path
	default:
		return ""
	}
}
