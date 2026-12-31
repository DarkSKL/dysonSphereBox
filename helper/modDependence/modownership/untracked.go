package modownership

// 文件职责：只读核对安装时未接管的候选目标。
// 使用：同版整包和共享组件复用。
// 边界：只检查当前游戏根中的存在性，坐标和检查结果均不进入文件归属或写入清单。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"DysonSphereBox/helper/modDependence/engine/domain"
	im "DysonSphereBox/model/modDependence/installed"
)

// checkUntrackedReuse 职责：核对已复用组件的未接管文件；使用：安装根和受管文件核验通过后；边界：缺失走普通补装，路径或登记异常优先返回。
func (p *Plan) checkUntrackedReuse(key string, includeDependencies bool) (missing, blocked error) {
	keys := []string{key}
	if includeDependencies {
		for component, owners := range p.refs {
			if component != key && owners[key] {
				keys = append(keys, component)
			}
		}
	}
	slices.Sort(keys)
	var observed []string
	for batch := range slices.Chunk(keys, 200) {
		var rows []im.ModInstalledComponent
		if err := p.db.Select("component_key", "raw").Where("component_key IN ?", batch).
			Order("component_key").Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("读取模组未接管文件登记：%w", err)
		}
		for _, row := range rows {
			pending, err := domain.UntrackedInstallPaths(row.Raw)
			if err != nil {
				return nil, fmt.Errorf("模组 %s：%w", reuseName(row.ComponentKey), err)
			}
			if row.ComponentKey == key && !includeDependencies {
				observed = pending
			}
			for _, relative := range pending {
				exists, err := untrackedTargetExists(p.Root, relative)
				if err != nil {
					return nil, fmt.Errorf("模组 %s：%w", reuseName(row.ComponentKey), err)
				}
				if !exists && missing == nil {
					missing = fmt.Errorf("模组 %s 的未接管目标缺失 %s：%w", reuseName(row.ComponentKey), relative, ErrManagedFileMissing)
				}
			}
		}
	}
	if !includeDependencies && missing == nil && p.planning == planningInvalid {
		if len(observed) == 0 {
			delete(p.reusedUntracked, key)
		} else {
			if p.reusedUntracked == nil {
				p.reusedUntracked = make(map[string][]string)
			}
			p.reusedUntracked[key] = observed
		}
	}
	return missing, nil
}

// recheckUntrackedReuse 职责：复核仍按复用处理的外部占位；使用：文件发布前和提交前；边界：刷新或退役组件由本次完整计划负责。
func (p *Plan) recheckUntrackedReuse() error {
	for _, component := range p.writes.MarketKeys {
		if p.refreshed[component] || p.retiring[component] {
			continue
		}
		for _, relative := range p.reusedUntracked[component] {
			if err := domain.Check(p.ctx); err != nil {
				return err
			}
			exists, err := untrackedTargetExists(p.Root, relative)
			if err != nil {
				return fmt.Errorf("模组 %s：%w", reuseName(component), err)
			}
			if !exists {
				return fmt.Errorf("模组 %s 的未接管目标 %q 在安装期间被移走，请重试：%w", reuseName(component), relative, ErrManagedFileMissing)
			}
		}
	}
	return nil
}

// untrackedTargetExists 职责：核对已验证的相对坐标及目录链；使用：复用前检查外部占位；边界：普通文件或已跳过的目录只认作占位，链接和特殊对象拦截。
func untrackedTargetExists(root, relative string) (bool, error) {
	target := filepath.Join(root, filepath.FromSlash(relative))
	if _, err := Relative(root, target); err != nil && !errors.Is(err, errTargetDirectory) {
		return false, fmt.Errorf("无法核对未接管目标 %q 的目录链", relative)
	}
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !info.Mode().IsRegular() && !info.IsDir() {
		return false, fmt.Errorf("无法核对未接管目标 %q 的文件类型", relative)
	}
	return true, nil
}
