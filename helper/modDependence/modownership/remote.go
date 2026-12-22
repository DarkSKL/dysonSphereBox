package modownership

// 文件职责：把安装计划与两套归属、当前文件及被暂停版本逐个核对。
// 使用：V2 下载解压完成后和版本替换前调用。
// 边界：只预检和记录预期摘要，是否弹出普通文件冲突由 copyfiles 决定。

import (
	"fmt"
	"strings"

	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	"DysonSphereBox/helper/modDependence/installer/v2/installplan"
)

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

// CheckReuse 职责：同版本跳过和依赖复用前核验主包、组件及共享引用的实际文件。
// 使用：复用现有归属快照，将已检查的目标加入确认后的二次核对。
// 边界：配置与纯元数据包可以没有受管文件。已登记的非配置文件缺失、被替换或跨根时停止，不自动重装。
func (p *Plan) CheckReuse(key string) error {
	if err := p.GuardRemote(key); err != nil {
		return fmt.Errorf("无法复用模组 %s，请核对当前游戏目录和来源：%w", key, err)
	}
	if len(p.refs[key]) > 0 && p.activeReference(key) == "" {
		return fmt.Errorf("组件 %s 的引用包均已暂停并备份，请先恢复市场版本", key)
	}
	for component, owners := range p.refs {
		if owners[key] && p.PausedPackage(component) {
			return fmt.Errorf("依赖 %s 已暂停并备份，请先恢复市场版本", component)
		}
	}
	for component, rows := range p.marketFiles {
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
				return fmt.Errorf("无法复用模组 %s：%w", key, err)
			}
			if IsConfig(rel) {
				continue
			}
			if hash == "" {
				return fmt.Errorf("模组 %s 的受管文件缺失：%s。请核对游戏目录，恢复原文件或卸载后重新安装", key, rel)
			}
			p.checks[file.TargetPath] = hash
		}
	}
	return CheckRoot(p.Root)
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
