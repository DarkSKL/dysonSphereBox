package environment

// 文件职责：编排本机模组启用、禁用和单项删除。
// 使用：环境管理资源页及社区市场更新。
// 边界：操作失败时保留错误，游戏文件由归属计划处理。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
	environmentModel "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// EnableMod 启用客户端资源库中的目录型 Mod。
// 职责：创建环境操作记录，并把 AppData/plugins 下的 Mod 镜像同步到游戏 BepInEx/plugins。
// 使用：环境页 Mod 卡片左键启用时调用。
// 边界：目标文件存在且 hash 不同时返回冲突错误，不静默覆盖未知文件。
// @MCP:tool
// @MCP:name enable_mod
// @MCP:group mod
// @MCP:description 启用本地资源库中的 Mod 并同步到游戏目录
// @MCP:displayName 启用模组
// @MCP:prompt 适用场景：当用户需要「启用模组」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolEnableMod
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:required itemId
func (service *EnvironmentManagerService) EnableMod(itemId string) (EnvironmentOperationResult, error) {
	return service.runRecordedLocalResourceOperation("enable", "mod", itemId, map[string]interface{}{
		"itemId": itemId,
	}, func() (EnvironmentOperationResult, error) {
		release, err := service.acquireModWrite()
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		defer release()
		return service.enableModWithoutOperation(itemId)
	})
}

// enableModWithoutOperation 执行 Mod 启用的真实同步逻辑。
// 职责：复制目录、校验目标文件并保存同步记录。
// 使用：EnableMod 登记操作后调用。
// 边界：不创建 operation 记录，不发 Wails 事件。
// 逻辑流：1. 解析库源和 BepInEx 根 => 2. 核验安装归属及目标冲突 => 3. 按桶复制并保存受管文件证据。
func (service *EnvironmentManagerService) enableModWithoutOperation(itemId string) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	modRoot := resolver.ResolveModRoot()
	if modRoot.Path == "" {
		return EnvironmentOperationResult{}, fmt.Errorf("未配置有效的 Mod 目标目录")
	}
	libraryRoot, err := resolver.LibraryRoot("plugins")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	mods, err := environmentHelper.ScanMods(libraryRoot)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	var selected *environmentHelper.ModResource
	for index := range mods {
		if mods[index].ID == itemId {
			selected = &mods[index]
			break
		}
	}
	if selected == nil {
		return EnvironmentOperationResult{}, fmt.Errorf("未找到 Mod 资源")
	}
	if !selected.Supported {
		return EnvironmentOperationResult{}, fmt.Errorf("%s", selected.Warning)
	}
	sourcePath, err := resolver.ResolveLibraryPath("mod", selected.LibraryPath)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	bepRoot := envpath.BepInExRoot(modRoot.Path)
	if err := service.checkPendingModDelete(itemId); err != nil {
		return EnvironmentOperationResult{}, err
	}
	if err := service.checkModFramework(bepRoot); err != nil {
		return EnvironmentOperationResult{}, err
	}
	syncPlan, err := service.planModEnable(itemId, sourcePath, bepRoot)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	if err := service.applyModPlan(*selected, syncPlan); err != nil {
		return EnvironmentOperationResult{}, err
	}

	return service.loadConflictOperationResult(itemId, "mod", "Mod 已启用")
}

// planModEnable 职责：为首次纳管项还原实际游戏布局；使用：重新启用；边界：导入包继续按 BepInEx 包体规则落盘。
func (service *EnvironmentManagerService) planModEnable(id, source, root string) (environmentHelper.BepInExModSyncPlan, error) {
	var item environmentModel.EnvItem
	if err := core.GLOBAL.DB.Model(&environmentModel.EnvItem{}).Select("source_type").Where("id = ? AND kind = ?", id, "mod").Scan(&item).Error; err != nil {
		return environmentHelper.BepInExModSyncPlan{}, err
	}
	name := filepath.Base(source)
	if item.SourceType != "detected" {
		return environmentHelper.PlanBepInExModSync(source, root, name)
	}
	plan := environmentHelper.BepInExModSyncPlan{BepInExRoot: root, PackageDirName: name}
	entries, err := tree.Capture(context.Background(), source)
	if err != nil {
		return plan, err
	}
	for _, entry := range entries {
		if entry.Dir {
			continue
		}
		relative := filepath.Join("plugins", name, entry.Relative)
		plan.Entries = append(plan.Entries, environmentHelper.BepInExModSyncEntry{
			SourcePath: filepath.Join(source, entry.Relative), TargetPath: filepath.Join(root, relative),
			RelativePath: filepath.ToSlash(relative), Bucket: "plugins", Tracked: true,
		})
	}
	if len(plan.Entries) == 0 {
		return plan, fmt.Errorf("首次纳管的模组镜像没有可恢复的文件：%s", source)
	}
	return plan, nil
}

// DisableMod 禁用客户端资源库中的目录型 Mod。
// 职责：创建环境操作记录，只删除本系统登记且 hash 未变化的目标文件。
// 使用：环境页 Mod 卡片左键禁用时调用。
// 边界：目标文件被外部修改时拒绝删除并返回错误，避免误删用户文件。
// @MCP:tool
// @MCP:name disable_mod
// @MCP:group mod
// @MCP:description 禁用本地资源库中的 Mod
// @MCP:displayName 禁用模组
// @MCP:prompt 适用场景：当用户需要「禁用模组」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolDisableMod
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:required itemId
func (service *EnvironmentManagerService) DisableMod(itemId string) (EnvironmentOperationResult, error) {
	return service.runRecordedLocalResourceOperation("disable", "mod", itemId, map[string]interface{}{
		"itemId": itemId,
	}, func() (EnvironmentOperationResult, error) {
		release, err := service.acquireModWrite()
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		defer release()
		return service.disableModWithoutOperation(itemId)
	})
}

// disableModWithoutOperation 执行 Mod 禁用的真实文件删除逻辑。
// 职责：按同步记录安全删除目标文件并刷新列表。
// 使用：DisableMod 登记操作后调用。
// 边界：不创建 operation 记录，不发 Wails 事件。
func (service *EnvironmentManagerService) disableModWithoutOperation(itemId string) (EnvironmentOperationResult, error) {
	if err := service.disableOwnedMod(itemId); err != nil {
		return EnvironmentOperationResult{}, err
	}
	return service.loadConflictOperationResult(itemId, "mod", "Mod 已禁用")
}

// DeleteMod 删除客户端 Mod 资源库项目。
// 职责：记录操作，按归属移除未改动的独占文件，再删除客户端镜像和数据库记录。
// 使用：环境页 Mod 删除操作调用。
// 边界：禁用失败时停止删除，避免同时丢失游戏侧和客户端侧文件。
// @MCP:tool
// @MCP:name delete_mod
// @MCP:group mod
// @MCP:description 删除本地资源库中的指定 Mod；已启用时先安全禁用并移除同步文件，删除后不可恢复
// @MCP:displayName 删除模组
// @MCP:prompt 适用场景：当用户需要「删除模组」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认目标 Mod；删除后不可恢复，必须先根据真实回执确认结果。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolDeleteMod
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:required itemId
func (service *EnvironmentManagerService) DeleteMod(itemId string) (EnvironmentOperationResult, error) {
	return service.runRecordedLocalResourceOperation("delete", "mod", itemId, map[string]interface{}{
		"itemId": itemId,
	}, func() (EnvironmentOperationResult, error) {
		release, err := service.acquireModWrite()
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		defer release()
		return service.deleteModWithoutOperation(itemId)
	})
}

// deleteModWithoutOperation 执行 Mod 删除的真实资源库清理逻辑。
// 职责：退出当前归属，再删除客户端镜像和数据库记录，并告知保留的游戏侧文件数。
// 使用：DeleteMod 登记操作后调用。
// 边界：不创建 operation 记录；禁用失败直接返回。
// 逻辑流：1. 定位库源 => 2. 核对归属并按需禁用 => 3. 删除镜像和索引。
func (service *EnvironmentManagerService) deleteModWithoutOperation(itemId string) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	libraryRoot, err := resolver.LibraryRoot("plugins")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	mods, err := environmentHelper.ScanMods(libraryRoot)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	var selected *environmentHelper.ModResource
	for index := range mods {
		if mods[index].ID == itemId {
			selected = &mods[index]
			break
		}
	}
	if selected == nil {
		return EnvironmentOperationResult{}, fmt.Errorf("未找到 Mod 资源")
	}
	targetPath, err := resolver.ResolveLibraryPath("mod", selected.LibraryPath)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	preserved, committed, cleanupErr := service.deleteLocalModResource(itemId, libraryRoot, targetPath)
	if !committed {
		return EnvironmentOperationResult{}, cleanupErr
	}
	message := "Mod 资源已删除"
	if preserved > 0 {
		message += fmt.Sprintf("，已保留 %d 个被修改的游戏侧文件", preserved)
	}
	if cleanupErr != nil {
		message += "，隔离副本清理待重试"
	}
	items, err := service.ListMods("")
	if err != nil {
		message += "，列表暂未刷新"
	}
	if cleanupErr != nil || err != nil {
		message += "，请重新进入“资源”页"
	}
	return EnvironmentOperationResult{Message: message, Mods: items}, nil
}

// deleteLocalModResource 职责：在同一变更中释放游戏侧和库项登记；使用：单项及批量删除；边界：数据库失败时原位置被占用则保留暂存副本。
// 逻辑流：1. 验证游戏归属和客户端库路径 => 2. 将库项移到同卷独占目录 => 3. 提交登记和归属变更 => 4. 提交后清理或失败时无覆盖还原。
func (service *EnvironmentManagerService) deleteLocalModResource(id, libraryRoot, target string) (preserved int, committed bool, err error) {
	plan, preserved, err := service.prepareModDelete(id, target)
	if err != nil {
		return 0, false, err
	}
	db := core.GLOBAL.DB
	row, evidence, err := service.prepareModLibraryDelete(db, id, libraryRoot, target)
	if err != nil {
		return 0, false, err
	}
	save := func(tx *gorm.DB) error {
		if err := service.verifyModDeleteIndex(tx, row, evidence); err != nil {
			return err
		}
		if err := evidence.checkRoot(libraryRoot); err != nil {
			return err
		}
		if _, err := tree.Verify(context.Background(), target, evidence.Entries, false); err != nil {
			return err
		}
		if err := fileops.MoveNew(target, evidence.stage()); err != nil {
			return err
		}
		if err := tx.Where("item_id = ? AND kind = ?", id, "mod").Delete(&environmentModel.EnvSyncedFile{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ? AND kind = ?", id, "mod").Delete(&environmentModel.EnvItem{}).Error; err != nil {
			return err
		}
		return service.updateModDeleteState(tx, row, modDeleteCommitted)
	}
	if plan == nil {
		err = db.Transaction(save)
	} else {
		err = plan.Execute(context.Background(), save)
	}
	// 以已提交的登记为准，即使提交结果返回错误，也不会猜测磁盘该还原还是清理。
	var persisted environmentModel.EnvOperation
	if readErr := db.Where("id = ?", row.ID).Take(&persisted).Error; readErr != nil {
		return preserved, err == nil, errors.Join(err, readErr)
	}
	committed = persisted.Status == modDeleteCommitted || persisted.Status == modDeletePurging
	_, recoveryErr := service.settleModLibraryDelete(db, persisted, libraryRoot)
	if !committed && err == nil {
		err = fmt.Errorf("无法确认模组删除已提交，请重新进入“资源”页核对")
	}
	return preserved, committed, errors.Join(err, recoveryErr)
}
