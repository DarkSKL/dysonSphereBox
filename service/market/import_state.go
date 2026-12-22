package market

// 文件职责：保存各类市场更新涉及的启用项和回滚顺序。
// 使用：完成全部来源预检后临时停用，写入成功后仅按旧路径恢复。
// 边界：模组始终使用同一会话传入的环境服务，禁止按名称猜测或重建锁外服务。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/core"
	envHelper "DysonSphereBox/helper/environment"
	h "DysonSphereBox/helper/market"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/service/environment"
)

// enabledBlueprint 职责：保留蓝图启用项。使用：按相对路径找回新版对应项。边界：未匹配路径保持未启用。
type enabledBlueprint struct {
	// id、rel 职责：分别保存启用编号和规范化库内路径。使用：回滚和重启用。边界：不使用显示名称。
	id, rel string
}

// importState 职责：记录本次实际成功的启停。使用：市场导入事务。边界：不持久化，不跨操作共享。
type importState struct {
	// env 职责：保存回调传入的环境服务。使用：整个启停及恢复过程。边界：不能脱离当前会话。
	env *environment.EnvironmentManagerService
	// registeredMod 职责：缓存按原路径定位的模组。使用：暂停检查和临时停用共用。边界：仅在本次模组锁内有效。
	registeredMod *environment.EnvironmentModItem
	// oldMod、newMod 职责：保存已停用和已恢复的模组编号。使用：逆序恢复。边界：空值表示没有对应操作。
	oldMod, newMod string
	// oldBlueprints、newBlueprints 职责：跟踪已停用的旧项和已启用的新项。使用：回滚及展示实际恢复数。边界：只记录已完成的操作。
	oldBlueprints []enabledBlueprint
	newBlueprints []string
}

// importedModAt 职责：按库源绝对路径确定市场更新对应的 Mod 及启用状态。
// 使用：原地替换前查询旧版，替换后使用 ImportMod 返回的最新列表复查新版。
// 边界：大小写不敏感，路径无效或未匹配时终止更新，避免按展示名误操作其它资源。
// 逻辑流：1. 规范化更新目标 => 2. 解析各 Mod 的库路径 => 3. 仅返回路径匹配的资源。
func (state *importState) importedModAt(mods []environment.EnvironmentModItem, target string) (environment.EnvironmentModItem, error) {
	resolver := envHelper.Resolver{}
	target = filepath.Clean(target)
	for _, item := range mods {
		path, err := resolver.ResolveLibraryPath("mod", item.LibraryPath)
		if err != nil {
			return environment.EnvironmentModItem{}, err
		}
		if strings.EqualFold(path, target) {
			return item, nil
		}
	}
	return environment.EnvironmentModItem{}, fmt.Errorf("未找到待更新的 Mod 资源: %s", target)
}

// blueprintsAt 职责：取得目标单蓝图或合集内的相关文件。使用：停用前和恢复前按相对路径匹配。
// 边界：仅遍历指定的一级目标及其子目录，不进入其它合集和旧版暂存目录。
func (state *importState) blueprintsAt(target string, enabledOnly bool) ([]enabledBlueprint, error) {
	root, err := (envHelper.Resolver{}).LibraryRoot("blueprints")
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(relative) || filepath.Base(relative) != relative {
		return nil, fmt.Errorf("蓝图更新目标不在蓝图库内")
	}
	key := strings.ToLower(relative)
	var found []enabledBlueprint
	var walk func(string) error
	walk = func(parent string) error {
		page, err := state.env.ListBlueprints(parent, "")
		if err != nil {
			return err
		}
		for _, item := range page.Items {
			rel := strings.ToLower(filepath.ToSlash(filepath.Clean(item.RelativePath)))
			if rel != key && !strings.HasPrefix(rel, key+"/") {
				continue
			}
			if item.Type == "folder" {
				if err := walk(item.ID); err != nil {
					return err
				}
			} else if !enabledOnly || item.State == envHelper.EnvironmentStateEnabled {
				found = append(found, enabledBlueprint{id: item.ID, rel: rel})
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return nil, err
	}
	return found, nil
}

// checkRegisteredMod 职责：按已登记库路径检查本机来源是否暂停。使用：模组导入锁内、任何指纹判断或另存选名前调用。
// 边界：即使玩家修改配置或新版压缩包改名，也不得改写被备份来源的市场关联。
func (state *importState) checkRegisteredMod(target string) error {
	if target == "" {
		return nil
	}
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	mods, err := state.env.ListMods("")
	if err != nil {
		return err
	}
	item, err := state.importedModAt(mods, target)
	if err != nil {
		return err
	}
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return fmt.Errorf("读取模组来源切换状态失败：%w", err)
	}
	if paused, _ := status.LocalState(item.ID); paused {
		return fmt.Errorf("当前使用 Thunderstore 版本，请先恢复本机来源后再更新该模组")
	}
	state.registeredMod = &item
	return nil
}

// suspend 职责：仅停用需要原位替换的已启用项目。使用：来源和目标验证后。边界：保留已完成操作，供中途失败时恢复。
func (state *importState) suspend(old *h.LocalImportRecord) error {
	if old == nil {
		return nil
	}
	switch old.ResourceType {
	case "mod":
		item := state.registeredMod
		if item == nil {
			return fmt.Errorf("未找到市场原先登记的模组，请刷新后重试")
		}
		if item.State == envHelper.EnvironmentStateEnabled {
			_, err := state.env.DisableMod(item.ID)
			if environment.OperationApplied(err) {
				state.oldMod = item.ID
			}
			if err != nil {
				return err
			}
		}
	case "blueprint":
		items, err := state.blueprintsAt(old.TargetPaths[0], true)
		if err != nil {
			return err
		}
		for _, item := range items {
			_, err := state.env.DisableBlueprint(item.id)
			if environment.OperationApplied(err) {
				state.oldBlueprints = append(state.oldBlueprints, item)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// resume 职责：只恢复新版仍有对应路径的已启用项。使用：文件写入并校验成功后。边界：缺失项不冒充恢复成功。
func (state *importState) resume(target string, mods []environment.EnvironmentModItem) error {
	if state.oldMod != "" {
		item, err := state.importedModAt(mods, target)
		if err != nil {
			return err
		}
		_, err = state.env.EnableMod(item.ID)
		if environment.OperationApplied(err) {
			state.newMod = item.ID
		}
		if err != nil {
			return err
		}
	}
	if len(state.oldBlueprints) == 0 {
		return nil
	}
	items, err := state.blueprintsAt(target, false)
	if err != nil {
		return err
	}
	ids := make(map[string]string, len(items))
	for _, item := range items {
		ids[item.rel] = item.id
	}
	for _, old := range state.oldBlueprints {
		if id := ids[old.rel]; id != "" {
			_, err := state.env.EnableBlueprint(id)
			if environment.OperationApplied(err) {
				state.newBlueprints = append(state.newBlueprints, id)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// rollback 职责：撤销本次启用和写入后恢复原启用项。使用：任何未提交的错误分支。
// 边界：继续尝试其余恢复并合并错误，旧目标未完整恢复时不得启用未经核验的文件。
// 逻辑流：禁用新版 => 回滚文件 => 检查原内容 => 尝试恢复所有实际停用项。
func (state *importState) rollback(snapshot *h.ReplaceSnapshot, old *h.LocalImportRecord) error {
	var result error
	if state.newMod != "" {
		_, err := state.env.DisableMod(state.newMod)
		result = errors.Join(result, err)
	}
	for i := len(state.newBlueprints) - 1; i >= 0; i-- {
		_, err := state.env.DisableBlueprint(state.newBlueprints[i])
		result = errors.Join(result, err)
	}
	result = errors.Join(result, snapshot.Restore())
	if state.oldMod == "" && len(state.oldBlueprints) == 0 {
		return result
	}
	if err := old.CheckIntegrity(); err != nil {
		return errors.Join(result, fmt.Errorf("旧版未完整恢复，无法重新启用：%w", err))
	}
	if state.oldMod != "" {
		_, err := state.env.EnableMod(state.oldMod)
		result = errors.Join(result, err)
	}
	for _, item := range state.oldBlueprints {
		_, err := state.env.EnableBlueprint(item.id)
		result = errors.Join(result, err)
	}
	return result
}
