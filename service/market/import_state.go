package market

// 文件职责：保存蓝图市场更新涉及的启用项和回滚顺序。
// 使用：完成全部来源预检后临时停用，写入成功后仅按旧路径恢复。
// 边界：按库路径恢复旧蓝图目录内的启用状态。

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	envHelper "DysonSphereBox/helper/environment"
	h "DysonSphereBox/helper/market"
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
	// oldBlueprints、newBlueprints 职责：跟踪已停用的旧项和已启用的新项。使用：回滚及展示实际恢复数。边界：只记录已完成的操作。
	oldBlueprints []enabledBlueprint
	newBlueprints []string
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

// suspend 职责：仅停用需要原位替换的已启用项目。使用：来源和目标验证后。边界：保留已完成操作，供中途失败时恢复。
func (state *importState) suspend(old *h.LocalImportRecord) error {
	if old == nil {
		return nil
	}
	switch old.ResourceType {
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
func (state *importState) resume(target string) error {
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
	for i := len(state.newBlueprints) - 1; i >= 0; i-- {
		_, err := state.env.DisableBlueprint(state.newBlueprints[i])
		result = errors.Join(result, err)
	}
	result = errors.Join(result, snapshot.Restore())
	if len(state.oldBlueprints) == 0 {
		return result
	}
	if err := old.CheckIntegrity(); err != nil {
		return errors.Join(result, fmt.Errorf("旧版未完整恢复，无法重新启用：%w", err))
	}
	for _, item := range state.oldBlueprints {
		_, err := state.env.EnableBlueprint(item.id)
		result = errors.Join(result, err)
	}
	return result
}
