package environment

// 文件职责：编排单个蓝图启停和已有游戏蓝图的首次纳管。
// 使用：蓝图库或首次同步调用并保存同步证据。
// 边界：写入前复核目录与文件归属，不能接管未知文件。

import (
	"fmt"
	"os"
	"path/filepath"

	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/environment/blueprintlib"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/helper/modDependence/fileops"
)

// EnableBlueprint 启用客户端资源库中的单个蓝图。
// 职责：创建环境操作记录，并把客户端蓝图文件同步到真实 BlueprintRoot。
// 使用：蓝图卡片左键启用时调用。
// 边界：蓝图目录 needConfirm 时拒绝写入；目标文件冲突时返回错误。
// @MCP:tool
// @MCP:name enable_blueprint
// @MCP:group blueprint
// @MCP:description 启用本地资源库中的指定蓝图并同步到游戏蓝图目录；目录未确认或目标冲突时失败
// @MCP:displayName 启用蓝图
// @MCP:prompt 适用场景：当用户需要「启用蓝图」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain blueprint
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolEnableBlueprint
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:required itemId
func (service *EnvironmentManagerService) EnableBlueprint(itemId string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("enable", "blueprint", itemId, map[string]interface{}{
		"itemId": itemId,
	}, func() (EnvironmentOperationResult, error) {
		return service.enableBlueprintWithoutOperation(itemId, false)
	})
}

// EnableGeneratedBlueprint 启用刚保存的生成蓝图并更新游戏侧同名文件。
// 职责：记录覆盖意图，同步资源库内的指定蓝图并更新同步证据。
// 使用：量化工作台保存后选择「立即启用」时调用。
// 边界：只覆盖该蓝图对应的相对路径；游戏蓝图目录未确认时仍拒绝写入。
func (service *EnvironmentManagerService) EnableGeneratedBlueprint(itemId string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("enable", "blueprint", itemId, map[string]interface{}{
		"itemId":    itemId,
		"overwrite": true,
	}, func() (EnvironmentOperationResult, error) {
		return service.enableBlueprintWithoutOperation(itemId, true)
	})
}

// enableBlueprintWithoutOperation 执行蓝图启用的真实同步逻辑。
// 职责：复制单个蓝图文件并保存同步记录。
// 使用：普通启用与生成蓝图启用入口在登记操作后调用。
// 边界：普通启用只复用已登记目标；生成器明确确认覆盖后允许更新未纳管的同名普通文件。
// 逻辑流：核对根目录和同步记录 => 保护未纳管目标 => 排他创建新文件或按明确授权更新自有目标 => 登记同步证据。
func (service *EnvironmentManagerService) enableBlueprintWithoutOperation(itemId string, overwrite bool) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	blueprintRoot := resolver.ResolveBlueprintRoot()
	if blueprintRoot.Path == "" || blueprintRoot.NeedConfirm {
		return EnvironmentOperationResult{}, fmt.Errorf("蓝图目录尚未确认")
	}
	libraryRoot, blueprints, err := blueprintlib.Scan()
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	selected, ok := blueprintlib.FindNode(blueprints, itemId, "blueprint")
	if !ok {
		return EnvironmentOperationResult{}, fmt.Errorf("未找到蓝图资源")
	}

	relativePath := filepath.FromSlash(selected.RelativePath)
	sourcePath := filepath.Join(libraryRoot, relativePath)
	targetPath := filepath.Join(blueprintRoot.Path, relativePath)
	records, err := service.loadSyncedFilesByItem(itemId, "blueprint")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	owned := len(records) == 1 && envpath.SameRecordedPath(records[0].TargetPath, targetPath) &&
		envpath.SameRecordedPath(records[0].TargetRootPath, blueprintRoot.Path) && envpath.SameRecordedPath(records[0].SourcePath, sourcePath)
	if len(records) > 0 && !owned {
		return EnvironmentOperationResult{}, fmt.Errorf("蓝图同步位置已变化，请先核对原同步记录")
	}
	if fileops.IsSubPath(blueprintRoot.Path, libraryRoot) || fileops.IsSubPath(libraryRoot, blueprintRoot.Path) {
		return EnvironmentOperationResult{}, fmt.Errorf("游戏蓝图目录与客户端蓝图库重叠，无法启用")
	}
	if err := fileops.EnsureSafeDirectory(libraryRoot, filepath.Dir(sourcePath)); err != nil {
		return EnvironmentOperationResult{}, err
	}
	if err := fileops.EnsureSafeDirectory(blueprintRoot.Path, filepath.Dir(targetPath)); err != nil {
		return EnvironmentOperationResult{}, err
	}
	info, statErr := os.Lstat(targetPath)
	if statErr != nil && !os.IsNotExist(statErr) {
		return EnvironmentOperationResult{}, statErr
	}
	if statErr == nil && !info.Mode().IsRegular() {
		return EnvironmentOperationResult{}, fmt.Errorf("蓝图目标不是普通文件: %s", targetPath)
	}
	unmanaged := fmt.Errorf("游戏中已有同名蓝图，尚未由本蓝图托管。请先执行“同步本机内容”纳管原文件，或为蓝图改名")
	if selected.Extension == ".json" {
		unmanaged = fmt.Errorf("游戏中已有同名 JSON 文件，不会自动接管，请为蓝图改名")
	}
	if statErr == nil && !owned && !overwrite {
		return EnvironmentOperationResult{}, unmanaged
	}
	save := func(plan environmentHelper.SyncedFilePlan) error {
		item := blueprintlib.ItemRecord(selected, environmentHelper.EnvironmentStateEnabled, "library")
		return service.saveEnabledItemAndFiles(item, "blueprint", blueprintRoot.Path, []environmentHelper.SyncedFilePlan{plan})
	}
	if overwrite {
		_, err = environmentHelper.OverwriteFileWithCommit(sourcePath, targetPath, relativePath, save)
	} else {
		_, err = environmentHelper.ImportFilesIntoRootWithCommit([]string{sourcePath}, filepath.Dir(targetPath), func(plans []environmentHelper.ImportedFilePlan) error {
			if !plans[0].Created && !owned {
				return unmanaged
			}
			return save(plans[0].SyncEvidence(relativePath))
		})
	}
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	page, err := service.ListBlueprints(selected.ParentID, "")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return EnvironmentOperationResult{Message: "蓝图已启用", BlueprintPage: &page}, nil
}

// DisableBlueprint 禁用客户端资源库中的单个蓝图。
// 职责：创建环境操作记录，只删除已登记且 hash 未变化的游戏侧蓝图文件。
// 使用：蓝图卡片左键禁用时调用。
// 边界：目标文件被修改时拒绝删除，避免覆盖玩家在游戏侧的改动。
// @MCP:tool
// @MCP:name disable_blueprint
// @MCP:group blueprint
// @MCP:description 禁用本地资源库中的指定蓝图并移除游戏侧同步文件；游戏侧文件被修改时拒绝删除
// @MCP:displayName 禁用蓝图
// @MCP:prompt 适用场景：当用户需要「禁用蓝图」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain blueprint
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolDisableBlueprint
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:required itemId
func (service *EnvironmentManagerService) DisableBlueprint(itemId string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("disable", "blueprint", itemId, map[string]interface{}{
		"itemId": itemId,
	}, func() (EnvironmentOperationResult, error) {
		return service.disableBlueprintWithoutOperation(itemId)
	})
}

// disableBlueprintWithoutOperation 执行蓝图禁用的真实删除逻辑。
// 职责：按同步记录安全删除目标文件并刷新目录页。
// 使用：DisableBlueprint 登记操作后调用。
// 边界：不创建 operation 记录。
func (service *EnvironmentManagerService) disableBlueprintWithoutOperation(itemId string) (EnvironmentOperationResult, error) {
	_, node, _ := blueprintlib.Lookup(itemId)
	if err := service.disableSyncedItem(itemId, "blueprint"); err != nil {
		return EnvironmentOperationResult{}, err
	}
	page, err := service.ListBlueprints(node.ParentID, "")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return EnvironmentOperationResult{Message: "蓝图已禁用", BlueprintPage: &page}, nil
}

// syncExistingBlueprints 职责：按用户明确选择纳管游戏中的 .txt/.bp 蓝图，包括已有同内容库副本的蓝图。
// 使用：仅由 RunInitialSync 的 blueprint/all 分支调用；边界：不接管异内容目标，不覆盖其它位置的同步证据。
// 逻辑流：一次扫描真实蓝图 => 逐项核对已有归属 => 复制或复用同内容副本 => 登记成功后才计算新增数。
func (service *EnvironmentManagerService) syncExistingBlueprints(resolver environmentHelper.Resolver) (int, []string) {
	blueprintRoot := resolver.ResolveBlueprintRoot()
	if blueprintRoot.Path == "" || !blueprintRoot.Exists || blueprintRoot.NeedConfirm {
		return 0, []string{}
	}
	libraryRoot, err := resolver.LibraryRoot("blueprints")
	if err != nil {
		return 0, []string{err.Error()}
	}
	if fileops.IsSubPath(blueprintRoot.Path, libraryRoot) || fileops.IsSubPath(libraryRoot, blueprintRoot.Path) {
		return 0, []string{"游戏蓝图目录与客户端蓝图库重叠，无法纳管"}
	}
	blueprints, err := environmentHelper.ScanBlueprints(blueprintRoot.Path)
	if err != nil {
		return 0, []string{err.Error()}
	}
	synced := 0
	failures := []string{}
	for _, blueprint := range blueprints {
		if blueprint.Type != "blueprint" || (blueprint.Extension != ".txt" && blueprint.Extension != ".bp") {
			continue
		}
		relative := filepath.FromSlash(blueprint.RelativePath)
		sourcePath := filepath.Join(blueprintRoot.Path, relative)
		targetPath := filepath.Join(libraryRoot, relative)
		records, err := service.loadSyncedFilesByItem(blueprint.ID, "blueprint")
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", relative, err))
			continue
		}
		if len(records) != 0 {
			if len(records) != 1 || !envpath.SameRecordedPath(records[0].TargetPath, sourcePath) ||
				!envpath.SameRecordedPath(records[0].TargetRootPath, blueprintRoot.Path) || !envpath.SameRecordedPath(records[0].SourcePath, targetPath) {
				failures = append(failures, fmt.Sprintf("%s: 请先核对原蓝图同步记录", relative))
			}
			continue
		}
		if err := fileops.EnsureSafeDirectory(libraryRoot, filepath.Dir(targetPath)); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", relative, err))
			continue
		}
		_, err = environmentHelper.ImportFilesIntoRootWithCommit([]string{sourcePath}, filepath.Dir(targetPath), func(plans []environmentHelper.ImportedFilePlan) error {
			item := blueprintlib.ItemRecord(blueprint, environmentHelper.EnvironmentStateEnabled, "detected")
			item.SizeBytes = plans[0].FileSize
			plan := plans[0].SyncEvidence(relative)
			plan.SourcePath, plan.TargetPath = targetPath, sourcePath
			return service.saveEnabledItemAndFiles(item, "blueprint", blueprintRoot.Path, []environmentHelper.SyncedFilePlan{plan})
		})
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", relative, err))
			continue
		}
		synced++
	}
	return synced, failures
}
