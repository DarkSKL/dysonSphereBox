package modownership

// 文件职责：把安装计划与两套归属、当前文件及被暂停版本逐个核对。
// 使用：V2 跳过同版本主包、预检组件和替换版本前调用。
// 边界：仅纯缺失可交由安装器重新规划，文件覆盖与冲突决策由 copyfiles 负责。

import (
	"errors"
	"fmt"
	"strings"

	"DysonSphereBox/helper/modDependence/installer/artifactlayout"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	"DysonSphereBox/helper/modDependence/installer/v2/installplan"
)

// ErrManagedFileMissing 职责：标识复用范围内仅缺失非配置受管文件的情况。
// 使用：安装器通过 errors.Is 判断是否可以重新规划该组件。
// 边界：来源、归属、摘要或路径异常均不包装此错误，重新规划仍须通过正常预检。
var ErrManagedFileMissing = errors.New("受管文件缺失")

// Target 职责：表达本次复制前允许观察到的旧状态。使用：冲突预检和最终写入。边界：不能用空摘要认领第三方文件。
type Target struct {
	// Before 是移出旧来源后、复制之前的预期摘要。
	Before string
	// Owned 仅指同一安装组件或其同源前版。
	Owned bool
	// Foreign 和 Shared 防止静默移交其他组件和共享依赖。
	Foreign, Shared bool
	// Config 永远不会被安装器接管。
	Config bool
}

// InspectRemote 职责：评估安装器对该文件的处置权限。使用：预检时调用。边界：确认前不移除本机资源，配置和不属于自己的同内容文件不接管。
func (p *Plan) InspectRemote(f installplan.File) (Target, error) {
	var result Target
	rel, err := Relative(p.Root, f.TargetPath)
	if err != nil {
		return result, err
	}
	if !installpath.Equal(f.RelativePath, rel) && !installpath.Equal(f.RelativePath, "BepInEx/"+rel) {
		return result, fmt.Errorf("模组计划与游戏目标不一致：%s", rel)
	}
	if f.Sha256 == "" {
		return result, fmt.Errorf("安装文件缺少摘要：%s", rel)
	}
	if err := p.remember(f.SourcePath, f.Sha256); err != nil {
		return result, err
	}
	actual, err := Digest(f.TargetPath)
	if err != nil {
		return result, err
	}
	if err := p.remember(f.TargetPath, actual); err != nil {
		return result, err
	}
	result.Before = actual
	result.Config = IsConfig(rel)
	if result.Config {
		return result, nil
	}
	if !f.Tracked {
		return result, fmt.Errorf("非配置文件缺少安装跟踪：%s", rel)
	}
	if p.Switching(f.TargetPath) {
		result.Before = ""
		return result, nil
	}
	key := installpath.NormalizeForCompare(f.TargetPath)
	for _, r := range p.localPaths[key] {
		paused, _ := p.LocalState(r.ItemID)
		if !paused {
			return result, fmt.Errorf("存在未经授权的本机模组归属：%s", rel)
		}
	}
	for _, r := range p.marketPaths[key] {
		if _, _, err := p.CheckMarketFile(r); err != nil {
			return result, err
		}
		if r.ComponentKey == f.ComponentKey || Identity(f.ComponentKey) != "" && Identity(f.ComponentKey) == Identity(r.ComponentKey) {
			result.Owned = true
		} else {
			result.Foreign = true
			result.Shared = len(p.refs[r.ComponentKey]) > 1 || len(p.marketPaths[key]) > 1
		}
	}
	if result.Foreign && actual == "" {
		return result, fmt.Errorf("目标仍由其他组件登记，不能直接接管：%s", rel)
	}
	return result, nil
}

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
	owner, name, ok := artifactlayout.SplitThunderstoreKey(key)
	if !ok {
		return key
	}
	version := strings.TrimSpace(key[strings.LastIndex(key, ":")+1:])
	if version == "" {
		return owner + "-" + name
	}
	return fmt.Sprintf("%s-%s (v%s)", owner, name, strings.TrimPrefix(version, "v"))
}

// CheckReuse 职责：核验主包及其全部关联组件，包括登记在其他包名下的共享文件。
// 使用：同版本主包跳过安装前调用。边界：配置和纯元数据包不要求存在受管文件。
func (p *Plan) CheckReuse(key string) error {
	return p.checkReuse(key, true)
}

// CheckComponentReuse 职责：只核验指定组件自身的受管文件。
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
	id := Identity(component)
	if id == "" {
		return nil
	}
	for key, rows := range p.marketFiles {
		if Identity(key) != id || strings.EqualFold(component, key) {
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
