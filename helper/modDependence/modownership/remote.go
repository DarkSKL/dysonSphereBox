package modownership

// 文件职责：核验已安装组件及已安装旧版本的复用条件。
// 使用：同版本主包、依赖复用及版本替换前调用。
// 边界：仅纯缺失可交由安装器重新规划，归属和摘要异常须拦截。

import (
	"errors"
	"fmt"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/domain"
)

// ErrManagedFileMissing 职责：标识复用范围内仅缺失非配置受管文件的情况。
// 使用：安装器通过 errors.Is 判断是否可以重新规划该组件。
// 边界：来源、归属、摘要或路径异常均不包装此错误，重新规划仍须通过正常预检。
var ErrManagedFileMissing = errors.New("受管文件缺失")

// activeReference 职责：查找仍在使用组件的未暂停主包。使用：核验共享文件和无文件依赖。边界：只读现有引用，不修改登记归属。
func (v *Inventory) activeReference(component string) string {
	for owner := range v.refs[component] {
		if !v.PausedPackage(owner) {
			return owner
		}
	}
	return ""
}

// reuseName 职责：将 Thunderstore 标识转换为可读的作者、模组名和版本。
// 使用：仅用于复用失败提示。边界：未知格式保留原标识，不参与归属判断。
func reuseName(key string) string {
	parsed, ok := domain.ParseThunderstoreKey(key)
	if !ok {
		return key
	}
	return fmt.Sprintf("%s-%s (v%s)", parsed.Namespace, parsed.Name, strings.TrimPrefix(parsed.Version, "v"))
}

// CheckReuse 职责：核验主包及其全部关联组件，包括登记在其他包名下的共享文件。
// 使用：同版本主包跳过安装前调用。边界：配置和纯元数据包不要求存在受管文件。
func (p *Plan) CheckReuse(key string) error {
	return p.checkReuse(key, true)
}

// CheckComponentReuse 职责：核验指定组件的受管文件和未接管目标。
// 使用：批次中每个组件分别预检。边界：依赖可能已规划补齐但尚未写盘，仍须检查来源和暂停状态。
func (p *Plan) CheckComponentReuse(key string) error {
	return p.checkReuse(key, false)
}

// checkReuse 职责：区分可补齐的纯缺失与必须停止的安全异常。
// 使用：整包检查包含关联组件，批次检查仅扫描当前组件的文件。
// 边界：任何错误都不提交本轮摘要，硬性错误始终优先于缺失。
// 逻辑流：1. 检查来源和引用 => 2. 扫描全部目标并暂存摘要 => 3. 复核游戏根 => 4. 返回错误或合并摘要。
func (p *Plan) checkReuse(key string, includeDependencies bool) error {
	var blocked, missing error
	if err := p.GuardRemote(key); err != nil {
		blocked = fmt.Errorf("无法复用模组 %s，请核对当前游戏目录和来源：%w", reuseName(key), err)
	}
	if len(p.refs[key]) > 0 && p.activeReference(key) == "" && blocked == nil {
		blocked = fmt.Errorf("组件 %s 的引用包均已暂停并备份，请先恢复市场版本", reuseName(key))
	}
	for component, owners := range p.refs {
		if owners[key] && p.PausedPackage(component) && blocked == nil {
			blocked = fmt.Errorf("依赖 %s 已暂停并备份，请先恢复市场版本", reuseName(component))
		}
	}
	checks := make(map[string]string)
	for component, rows := range p.marketFiles {
		if !includeDependencies && component != key {
			continue
		}
		owners := p.refs[component]
		for _, file := range rows {
			if file.PackageKey != key && component != key && !owners[key] {
				continue
			}
			// 共享文件可能登记在已暂停的主包名下。只在本次只读核验中使用仍活动的真实引用，不移交归属。
			if owners[file.PackageKey] && p.PausedPackage(file.PackageKey) {
				if owner := p.activeReference(component); owner != "" {
					file.PackageKey = owner
				}
			}
			rel, hash, err := p.CheckMarketFile(file)
			if err != nil {
				if blocked == nil {
					blocked = fmt.Errorf("无法复用模组 %s：%w", reuseName(component), err)
				}
				continue
			}
			if IsConfig(rel) {
				continue
			}
			if hash == "" {
				if missing == nil {
					missing = fmt.Errorf("模组 %s 的%w：%s", reuseName(component), ErrManagedFileMissing, rel)
				}
				continue
			}
			checks[file.TargetPath] = hash
		}
	}
	if err := CheckRoot(p.Root); err != nil && blocked == nil {
		blocked = fmt.Errorf("无法复用模组 %s：%w", reuseName(key), err)
	}
	if blocked != nil {
		return blocked
	}
	untrackedMissing, err := p.checkUntrackedReuse(key, includeDependencies)
	if err != nil {
		return err
	}
	if missing == nil {
		missing = untrackedMissing
	}
	if missing != nil {
		return missing
	}
	for path, hash := range checks {
		p.checks[path] = hash
	}
	return nil
}

// CheckVersion 职责：同源升级前连同旧版独有文件一起预检。使用：所有组件写入之前调用。边界：变更过的旧版不得自动删除。
func (p *Plan) CheckVersion(component string) error {
	if _, valid := domain.ParseThunderstoreKey(component); !valid {
		return nil
	}
	for key, rows := range p.marketFiles {
		if !domain.SamePackage(key, component) || strings.EqualFold(component, key) {
			continue
		}
		for _, r := range rows {
			rel, hash, err := p.CheckMarketFile(r)
			if err != nil {
				return err
			}
			if !IsConfig(rel) {
				p.checks[r.TargetPath] = hash
			}
		}
	}
	return nil
}
