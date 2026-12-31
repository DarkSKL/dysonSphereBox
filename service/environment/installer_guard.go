package environment

// 文件职责：协调环境管理 Mod 写入与模组市场安装器之间的目录归属和串行保护。
// 使用：EnvironmentManagerService 的 Mod 列表、首次纳管、启用、禁用和删除流程调用。
// 边界：只读取安装记录并拒绝冲突操作，不修改安装器记录、不调用安装或卸载流程。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/helper/market"
	"DysonSphereBox/helper/modDependence/bepinex/mutation"
	"DysonSphereBox/helper/modDependence/engine/legacy"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/modownership"
	em "DysonSphereBox/model/environment"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// installerManagedModDirs 读取模组市场安装器托管的插件目录集合。
// 职责：按登记的绝对目标提取 BepInEx/plugins 一级目录，避免历史相对路径误标其他包。
// 使用：ListMods 和首次纳管。边界：未初始化或未选择游戏路径时返回空集合。
func (service *EnvironmentManagerService) installerManagedModDirs(pluginsRoot string) (map[string]struct{}, error) {
	dirs := make(map[string]struct{})
	db := core.GLOBAL.DB
	if db == nil || !filepath.IsAbs(pluginsRoot) {
		return dirs, nil
	}
	var targets []string
	if err := db.Model(&installed.ModInstalledFile{}).Pluck("target_path", &targets).Error; err != nil {
		return nil, err
	}
	for _, target := range targets {
		if name := service.modPluginDir(pluginsRoot, target); name != "" {
			dirs[name] = struct{}{}
		}
	}
	return dirs, nil
}

// modPluginDir 职责：提取绝对目标的一级插件目录；使用：资源列表和纳管筛选；边界：其它根和 plugins 根下的裸文件不属于一级目录。
func (service *EnvironmentManagerService) modPluginDir(pluginsRoot, target string) string {
	relative, inPlugins := strings.CutPrefix(paths.NormalizeForCompare(target), paths.NormalizeForCompare(pluginsRoot)+"/")
	if name, _, hasFile := strings.Cut(relative, "/"); inPlugins && hasFile {
		return name
	}
	return ""
}

// modLibraryPathByID 按资源 ID 查找资源库 Mod 相对路径。
// 职责：为禁用前的托管目录判断提供资源库路径。
// 使用：disableModWithoutOperation 调用。
// 边界：资源库中已不存在时返回错误，不继续删除游戏侧文件。
func (service *EnvironmentManagerService) modLibraryPathByID(itemId string) (string, error) {
	libraryRoot, err := environmentHelper.Resolver{}.LibraryRoot("plugins")
	if err != nil {
		return "", err
	}
	mods, err := environmentHelper.ScanMods(libraryRoot)
	if err != nil {
		return "", err
	}
	for _, mod := range mods {
		if mod.ID == itemId {
			return mod.LibraryPath, nil
		}
	}
	return "", fmt.Errorf("未找到 Mod 资源")
}

// withModTargetGuard 职责：让镜像修复和解绑与安装器互斥；使用：相关环境操作的业务闭包；边界：由闭包按该库项实际登记的根复核恢复范围。
func (service *EnvironmentManagerService) withModTargetGuard(action func() (EnvironmentOperationResult, error)) (EnvironmentOperationResult, error) {
	release, err := service.acquireModWrite()
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	defer release()
	return action()
}

// acquireModWrite 职责：获取安装引擎共享写入许可；使用：本机及社区库和游戏文件操作；边界：同步回调可复用已持有的许可。
func (service *EnvironmentManagerService) acquireModWrite() (func(), error) {
	if service.modImportLocked {
		return func() {}, nil
	}
	return task.Acquire()
}

// acquireReadyModWrite 职责：在共享写入许可内核对恢复状态；使用：更改游戏文件或同步证据；边界：检查失败即释放许可。
func (service *EnvironmentManagerService) acquireReadyModWrite() (func(), error) {
	release, err := service.acquireModWrite()
	if err != nil {
		return nil, err
	}
	if err := service.checkModRecovery(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// checkModRecovery 职责：保护未完成文件变更的备份和归属；使用：取得写入许可后；边界：正常持有的来源备份仍由具体计划检查。
func (service *EnvironmentManagerService) checkModRecovery() error {
	return service.checkModRecoveryForRoot("")
}

// checkModRecoveryForRoot 职责：按已校验的目标根保护恢复中的文件；使用：调用方还需检查同一库项在其他根的证据；边界：范围不明等同全局保护。
func (service *EnvironmentManagerService) checkModRecoveryForRoot(root string) error {
	if err := service.checkLegacyModRecovery(); err != nil {
		return err
	}
	return service.checkModOwnershipForRoot(root)
}

// checkLegacyModRecovery 职责：保留旧安装记录检查；使用：框架和原根核实后创建归属计划；边界：新引擎同根日志由 NewPlan 重试。
func (service *EnvironmentManagerService) checkLegacyModRecovery() error {
	db := core.GLOBAL.DB
	if db == nil {
		return fmt.Errorf("环境管理数据库未初始化")
	}
	return legacy.CheckReady(db)
}

// checkModOwnershipForRoot 职责：按物理范围检查新引擎归属日志；使用：已核对写入许可的游戏或库操作；边界：旧版兼容约束由原调用点继续处理。
func (service *EnvironmentManagerService) checkModOwnershipForRoot(root string) error {
	db := core.GLOBAL.DB
	if db == nil {
		return fmt.Errorf("环境管理数据库未初始化")
	}
	status, err := modownership.ReadStatus(db)
	if err != nil {
		return err
	}
	if err := status.CheckReadyForRoot(root); err != nil {
		return fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
	}
	return nil
}

// checkModLibraryRecovery 职责：保护只修改单个便携库项的操作；使用：已核对该条目没有同步文件和来源备份时；边界：仍按条目身份核查所有游戏根。
func (service *EnvironmentManagerService) checkModLibraryRecovery(id, libraryPath string) error {
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return err
	}
	return service.checkModLibraryEvidence(status, id, libraryPath)
}

// checkModLibraryEvidence 职责：检查库项路径和跨根日志归属；使用：便携库操作及市场暂停预检；边界：一个库项的镜像日志不保护整个插件库。
func (service *EnvironmentManagerService) checkModLibraryEvidence(status modownership.Status, id, libraryPath string) error {
	if err := status.CheckReadyForRoot(libraryPath); err != nil {
		return fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
	}
	if err := status.CheckLocalEvidence(core.GLOBAL.DB, id); err != nil {
		return fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
	}
	return nil
}

// checkModFramework 职责：拒绝在前置框架仍恢复时变更此游戏根下的文件；使用：本机模组写入；边界：调用方提供已核对的 BepInEx 根。
func (service *EnvironmentManagerService) checkModFramework(root string) error {
	return mutation.CheckAvailable(core.GLOBAL.DB, filepath.Dir(root))
}

// checkModEvidenceRoots 职责：解除同步前保护涉及的游戏安装和归属记录；使用：显式解绑；边界：无有效根时保留全局保护，旧目录已消失时仅释放登记。
func (service *EnvironmentManagerService) checkModEvidenceRoots(id string) error {
	files, err := service.loadSyncedFilesByItem(id, "mod")
	if err != nil {
		return err
	}
	checked := make(map[string]bool)
	unknown := len(files) == 0
	for _, file := range files {
		root := envpath.BepInExRoot(file.TargetRootPath)
		if !filepath.IsAbs(root) || !paths.Equal(filepath.Base(root), "BepInEx") ||
			!envpath.MatchesSyncTarget(file, root) {
			unknown = true
			continue
		}
		key := paths.NormalizeForCompare(root)
		if checked[key] {
			continue
		}
		checked[key] = true
		if err := service.checkModRecoveryForRoot(root); err != nil {
			return err
		}
		if _, err := os.Lstat(filepath.Join(filepath.Dir(root), "DSPGAME.exe")); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := service.checkModFramework(root); err != nil {
			return err
		}
	}
	if unknown {
		return service.checkModRecovery()
	}
	return nil
}

// checkPendingModDelete 职责：保护删除、首次纳管或社区发布尚待恢复的库项和同步证据；使用：导入、启停、修复、解绑和删除；边界：其他库项独立操作。
func (service *EnvironmentManagerService) checkPendingModDelete(id string) error {
	return service.checkModItemWrite(id, 0)
}

// checkModItemWrite 职责：检查同一库项的未完成写入；使用：取得模组许可后的逐项检查；边界：只有社区发布可排除自己尚未绑定范围的暂存记录。
func (service *EnvironmentManagerService) checkModItemWrite(id string, ownMarketOperation uint) error {
	db := core.GLOBAL.DB
	if db == nil {
		return fmt.Errorf("环境管理数据库未初始化")
	}
	if err := service.checkPendingModInitialSync(db, id); err != nil {
		return err
	}
	return service.checkModDeleteAndMarketWrite(db, id, ownMarketOperation)
}

// checkModDeleteAndMarketWrite 职责：检查可能交叉的删除和社区发布；使用：普通库项写入及首次纳管恢复；边界：首次纳管只跳过其专用凭据检查。
func (service *EnvironmentManagerService) checkModDeleteAndMarketWrite(db *gorm.DB, id string, ownMarketOperation uint) error {
	var count int64
	err := service.pendingModDeleteRows(db).Where("item_id = ?", id).Count(&count).Error
	if err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("本机模组有未完成的删除恢复，请重新进入“资源”页重试恢复")
	}
	return market.CheckModImportLibraryWrite(db, id, ownMarketOperation)
}

// modLibraryNameAvailable 职责：识别会继承旧归属的空库位置；使用：新建本机或社区库项前；边界：只读登记，停用且无文件凭据的空位置可复用。
func (service *EnvironmentManagerService) modLibraryNameAvailable(name string) (bool, error) {
	db := core.GLOBAL.DB
	if db == nil {
		return false, fmt.Errorf("环境管理数据库未初始化")
	}
	id := environmentHelper.ModLibraryItemID(name)
	status, err := modownership.ReadStatus(db)
	if err != nil {
		return false, err
	}
	if paused, active := status.LocalState(id); paused || active {
		return false, nil
	}
	var count int64
	if err := service.pendingModDeleteRows(db).Where("item_id = ?", id).Count(&count).Error; err != nil || count > 0 {
		return false, err
	}
	if err := db.Model(&em.EnvItem{}).Where("id = ? AND kind = ? AND state = ?", id, "mod", environmentHelper.EnvironmentStateEnabled).
		Count(&count).Error; err != nil || count > 0 {
		return false, err
	}
	err = db.Model(&em.EnvSyncedFile{}).Where("item_id = ? AND kind = ?", id, "mod").Count(&count).Error
	return count == 0, err
}
