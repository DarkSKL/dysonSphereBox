package environment

// 文件职责：处理同步冲突和解除记录。
// 使用：资源页选择回写、恢复或解除后按资源类型分派。
// 边界：模组写入必须获得原有许可，蓝图写入必须复核目标根与登记路径。

import (
	"fmt"
	"strings"

	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/environment/blueprintlib"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/utils"
)

// UpdateClientMirrorFromGame 用游戏侧文件更新客户端镜像。
// 职责：在用户确认保留游戏侧改动后，把同步记录中的目标文件覆盖回 AppData 镜像并刷新 hash 证据。
// 使用：环境页冲突资源右键“用游戏侧更新客户端镜像”调用。
// 边界：只处理已有同步记录的 Mod/蓝图；任一文件复制或数据库提交失败都会返回错误，不宣称冲突已解决。
func (service *EnvironmentManagerService) UpdateClientMirrorFromGame(itemId string, kind string) (EnvironmentOperationResult, error) {
	normalizedKind, err := environmentHelper.SyncRecordKind(kind)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return service.runRecordedLocalResourceOperation("update_client_mirror", normalizedKind, itemId, map[string]interface{}{
		"itemId": itemId,
		"kind":   normalizedKind,
	}, func() (EnvironmentOperationResult, error) {
		if normalizedKind == "mod" {
			return service.withModTargetGuard(func() (EnvironmentOperationResult, error) {
				return service.repairMod(itemId, false)
			})
		}
		return service.repairBlueprintSync(itemId, false)
	})
}

// RestoreGameFromClientMirror 用客户端镜像恢复游戏侧文件。
// 职责：在用户确认以客户端镜像为准后，覆盖游戏侧同步目标并刷新同步记录 hash。
// 使用：环境页冲突资源右键“用客户端镜像恢复游戏侧”调用。
// 边界：只处理已有同步记录的 Mod/蓝图；文件被占用或权限不足时返回失败并保留数据库状态。
func (service *EnvironmentManagerService) RestoreGameFromClientMirror(itemId string, kind string) (EnvironmentOperationResult, error) {
	normalizedKind, err := environmentHelper.SyncRecordKind(kind)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return service.runRecordedLocalResourceOperation("restore_game_target", normalizedKind, itemId, map[string]interface{}{
		"itemId": itemId,
		"kind":   normalizedKind,
	}, func() (EnvironmentOperationResult, error) {
		if normalizedKind != "mod" {
			return service.repairBlueprintSync(itemId, true)
		}
		return service.withModTargetGuard(func() (EnvironmentOperationResult, error) {
			return service.repairMod(itemId, true)
		})
	})
}

// UnlinkEnvironmentSyncRecord 解除环境资源同步记录。
// 职责：只删除指定资源的同步文件记录并把 EnvItem 标记为 disabled，不删除客户端镜像或游戏真实文件。
// 使用：环境页冲突资源右键“解除同步记录”二次确认后调用。
// 边界：不做文件删除；数据库提交失败时返回错误并保留原记录。
func (service *EnvironmentManagerService) UnlinkEnvironmentSyncRecord(itemId string, kind string) (EnvironmentOperationResult, error) {
	normalizedKind, err := environmentHelper.SyncRecordKind(kind)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return service.runRecordedLocalResourceOperation("unlink_sync_record", normalizedKind, itemId, map[string]interface{}{
		"itemId": itemId,
		"kind":   normalizedKind,
	}, func() (EnvironmentOperationResult, error) {
		if normalizedKind == "mod" {
			return service.withModTargetGuard(func() (EnvironmentOperationResult, error) {
				if err := service.protectModEvidence(itemId); err != nil {
					return EnvironmentOperationResult{}, err
				}
				return service.unlinkEnvironmentSyncRecordWithoutOperation(itemId, normalizedKind)
			})
		}
		return service.unlinkEnvironmentSyncRecordWithoutOperation(itemId, normalizedKind)
	})
}

// repairBlueprintSync 职责：在已登记的操作中修复蓝图同步证据。
// 使用：蓝图冲突入口根据 restoreGame 选择写入游戏或写回镜像；模组使用单独的持锁修复流程。
// 边界：先检查整批记录，再按原顺序逐个覆盖并分别提交证据，任一失败停止，不合并事务。
// 逻辑流：1. 读取记录并校验真实根 => 2. 按选定方向逐个写入并更新指纹 => 3. 标记启用并刷新列表。
func (service *EnvironmentManagerService) repairBlueprintSync(itemId string, restoreGame bool) (EnvironmentOperationResult, error) {
	const kind = "blueprint"
	records, err := service.loadSyncedFilesByItem(itemId, kind)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	if len(records) == 0 {
		return EnvironmentOperationResult{}, fmt.Errorf("未找到同步记录")
	}
	root := (environmentHelper.Resolver{}).ResolveBlueprintRoot()
	if strings.TrimSpace(root.Path) == "" || root.NeedConfirm {
		return EnvironmentOperationResult{}, fmt.Errorf("当前蓝图根目录尚未确认或不可用，请先确认目录后再处理冲突")
	}
	for _, record := range records {
		if !envpath.SameRecordedPath(record.TargetRootPath, root.Path) || !envpath.MatchesSyncTarget(record, root.Path) {
			return EnvironmentOperationResult{}, fmt.Errorf("同步记录对应的目标根目录已变更或路径不匹配，请先确认当前目录或解除同步记录后重新同步: %s", record.TargetPath)
		}
	}
	message := "客户端镜像已用游戏侧更新"
	if restoreGame {
		message = "游戏侧已用客户端镜像恢复"
	}
	for _, record := range records {
		source, target := record.TargetPath, record.SourcePath
		if restoreGame {
			source, target = record.SourcePath, record.TargetPath
		}
		if !utils.FileExists(source) {
			if restoreGame {
				return EnvironmentOperationResult{}, fmt.Errorf("客户端镜像不存在，无法恢复游戏侧: %s", source)
			}
			return EnvironmentOperationResult{}, fmt.Errorf("目标文件不存在，无法回写客户端镜像: %s", source)
		}
		plan, err := environmentHelper.OverwriteSingleFileWithEvidence(source, target, record.RelativePath)
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		record.SHA256, record.FileSize = plan.SHA256, plan.FileSize
		if err := service.replaceSyncedFileRecord(record); err != nil {
			return EnvironmentOperationResult{}, err
		}
	}
	if err := service.markEnvItemState(itemId, kind, environmentHelper.EnvironmentStateEnabled); err != nil {
		return EnvironmentOperationResult{}, err
	}
	return service.loadConflictOperationResult(itemId, kind, message)
}

// unlinkEnvironmentSyncRecordWithoutOperation 执行解除同步记录的真实数据库清理逻辑。
// 职责：删除同步文件记录并把资源状态降为 disabled，保留真实文件供用户手动处理。
// 使用：UnlinkEnvironmentSyncRecord 的 operation wrapper 调用。
// 边界：不删除任何真实文件；数据库失败时不应被前端视为成功。
func (service *EnvironmentManagerService) unlinkEnvironmentSyncRecordWithoutOperation(itemId string, kind string) (EnvironmentOperationResult, error) {
	if kind == "mod" {
		return service.unlinkModSyncRecord(itemId)
	}
	if err := service.deleteEnvSyncedFiles(itemId, kind); err != nil {
		return EnvironmentOperationResult{}, err
	}
	if err := service.markEnvItemState(itemId, kind, environmentHelper.EnvironmentStateDisabled); err != nil {
		return EnvironmentOperationResult{}, err
	}
	return service.loadConflictOperationResult(itemId, kind, "同步记录已解除")
}

// loadConflictOperationResult 构造冲突处理后的统一返回值。
// 职责：刷新对应资源列表并返回简短成功消息。
// 使用：冲突恢复和解除同步记录成功后调用。
// 边界：只负责消息与列表刷新，不做额外状态修改。
func (service *EnvironmentManagerService) loadConflictOperationResult(itemId string, kind string, message string) (EnvironmentOperationResult, error) {
	switch kind {
	case "mod":
		items, err := service.ListMods("")
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		for index := range items {
			if items[index].ID == itemId {
				return EnvironmentOperationResult{Message: message, Mod: &items[index]}, nil
			}
		}
		return EnvironmentOperationResult{Message: message, Mods: items}, nil
	case "blueprint":
		_, node, _ := blueprintlib.Lookup(itemId)
		page, err := service.ListBlueprints(node.ParentID, "")
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		return EnvironmentOperationResult{Message: message, BlueprintPage: &page}, nil
	default:
		return EnvironmentOperationResult{}, fmt.Errorf("不支持的同步记录类型: %s", kind)
	}
}
