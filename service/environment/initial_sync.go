package environment

// 文件职责：编排本机资源的首次纳管与预览。
// 使用：环境页确认后按类型同步已有文件并汇总结果。
// 边界：预览不授予写入许可，实际同步仍按资源类型重新校验。

import (
	"fmt"

	environmentHelper "DysonSphereBox/helper/environment"
)

// PreviewInitialSync 返回首次同步预览。
// 职责：按 kind 统计真实游戏目录中可纳管资源数量。
// 使用：环境页首次进入或点击“同步本机内容”前展示预览。
// 边界：只读预览，不复制、不写入数据库、不登记同步文件。
func (service *EnvironmentManagerService) PreviewInitialSync(kind string) (EnvironmentInitialSyncPreview, error) {
	resolver := environmentHelper.Resolver{}
	return service.buildInitialSyncPreview(
		environmentHelper.PreviewKind(kind),
		resolver.ResolveModRoot(),
		resolver.ResolveBlueprintRoot(),
		resolver.ResolveSaveRoot(),
	), nil
}

// RunInitialSync 执行首次同步纳管。
// 职责：把游戏真实目录中已有 Mod/蓝图复制进客户端资源库并补同步记录，存档只刷新最近索引。
// 使用：环境页用户确认“同步本机内容”后调用。
// 边界：存档不复制；单个资源失败会记录到 Failures 并继续处理其它资源。
// 逻辑流：1. 归一化同步范围 => 2. Mod 复制进资源库并登记 enabled => 3. 蓝图复制进镜像并登记 enabled => 4. 存档刷新索引 => 5. 返回最新概览。
func (service *EnvironmentManagerService) RunInitialSync(request EnvironmentInitialSyncRequest) (EnvironmentInitialSyncResult, error) {
	kind := environmentHelper.PreviewKind(request.Kind)
	operationID, err := service.recordEnvironmentOperationStart("initial_sync", kind, "", map[string]interface{}{
		"kind": kind,
	})
	if err != nil {
		return EnvironmentInitialSyncResult{}, err
	}
	defer activeEnvironmentOperations.releaseOperation(operationID)

	result := EnvironmentInitialSyncResult{Kind: kind, Failures: []string{}}
	resolver := environmentHelper.Resolver{}

	if kind == "all" || kind == "mod" {
		release, guardErr := service.acquireModWrite()
		if guardErr != nil {
			_ = service.finishEnvironmentOperation(operationID, envOperationStatusFailed, guardErr.Error(), operationDetailPayload{
				Plan:    map[string]interface{}{"kind": kind},
				Failure: map[string]interface{}{"message": guardErr.Error()},
			})
			return EnvironmentInitialSyncResult{}, guardErr
		}
		defer release()
		synced, failures := service.syncExistingMods(resolver)
		result.SyncedMods = synced
		result.Failures = append(result.Failures, failures...)
	}
	if kind == "all" || kind == "blueprint" {
		synced, failures := service.syncExistingBlueprints(resolver)
		result.SyncedBlueprints = synced
		result.Failures = append(result.Failures, failures...)
	}
	if kind == "all" || kind == "save" {
		saves, err := service.RefreshSaves()
		if err != nil {
			result.Failures = append(result.Failures, fmt.Sprintf("存档索引失败: %v", err))
		} else {
			result.IndexedSaves = len(saves)
		}
	}

	overview, err := service.GetOverview()
	if err != nil {
		_ = service.finishEnvironmentOperation(operationID, envOperationStatusFailed, err.Error(), operationDetailPayload{
			Plan:    map[string]interface{}{"kind": kind},
			Failure: map[string]interface{}{"message": err.Error()},
		})
		return EnvironmentInitialSyncResult{}, err
	}
	result.Overview = overview
	result.OperationID = operationID
	status := envOperationStatusSuccess
	message := "首次同步已完成"
	if len(result.Failures) > 0 {
		message = "首次同步完成，部分资源失败"
		if kind == "mod" && result.SyncedMods == 0 {
			status = envOperationStatusFailed
			message = "没有模组纳管成功"
		}
	}
	if err := service.finishEnvironmentOperation(operationID, status, message, operationDetailPayload{
		Plan: map[string]interface{}{"kind": kind},
		Result: map[string]interface{}{
			"syncedMods":       result.SyncedMods,
			"syncedBlueprints": result.SyncedBlueprints,
			"indexedSaves":     result.IndexedSaves,
			"failureCount":     len(result.Failures),
			"failures":         result.Failures,
		},
	}); err != nil {
		if kind == "mod" && result.SyncedMods > 0 {
			result.Failures = append(result.Failures, service.reportAppliedModFinishFailure(operationID, "initial_sync", "", "", err))
			return result, nil
		}
		return EnvironmentInitialSyncResult{}, err
	}
	return result, nil
}

// buildInitialSyncPreview 构建首次同步预览。
// 职责：按目录解析结果统计真实目录中可纳管资源数量并生成提示文案。
// 使用：GetOverview 和 PreviewInitialSync 调用。
// 边界：不执行纳管；目录缺失时对应数量为 0。
func (service *EnvironmentManagerService) buildInitialSyncPreview(kind string, modRoot environmentHelper.RootResolution, blueprintRoot environmentHelper.RootResolution, saveRoot environmentHelper.RootResolution) EnvironmentInitialSyncPreview {
	preview := EnvironmentInitialSyncPreview{Kind: kind}
	if (kind == "all" || kind == "mod") && modRoot.Exists {
		// 预览和实际纳管按同样条件筛选，实际执行仍会重新检查归属并报告失败。
		if libraryRoot, err := (environmentHelper.Resolver{}).LibraryRoot("plugins"); err == nil {
			sources, _ := service.newModSyncSources(modRoot.Path, libraryRoot)
			preview.Mods = len(sources)
		}
	}
	if kind == "all" || kind == "blueprint" {
		preview.Blueprints = environmentHelper.CountBlueprintFiles(blueprintRoot.Path)
	}
	if kind == "all" || kind == "save" {
		saves, _ := environmentHelper.ScanSaves(saveRoot.Path)
		preview.Saves = len(saves)
	}
	preview.Message = fmt.Sprintf("发现本机已有 %d 个 Mod、%d 个蓝图、%d 个存档。", preview.Mods, preview.Blueprints, preview.Saves)
	return preview
}
