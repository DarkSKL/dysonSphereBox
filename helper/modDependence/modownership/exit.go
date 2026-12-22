package modownership

// 文件职责：规划禁用、卸载、同源替换中可移除的文件和可恢复的旧来源。
// 使用：整批校验通过后再执行，数据库事务失败时使用本次撤销记录还原。
// 边界：保留配置、共享组件、已改动文件和其它归属，旧目录仅释放登记，恢复备份不得覆盖用户改动。

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
)

// errModifiedFile 职责：只标识常规文件摘要不符或缺失登记摘要。使用：删除或卸载时辨别允许保留的目标。
// 边界：绝不包装路径、占用和读取错误，启用、禁用、更新与来源切换仍须严格校验。
var errModifiedFile = errors.New("模组文件已被修改或缺少校验信息，已保留")

// checkLocalOwner 职责：阻止本机删除或修复其他来源的目标。使用：已核验根目录的本机同步路径。边界：只允许当前条目亲自暂停的市场归属。
func (v *Inventory) checkLocalOwner(id, path string) error {
	key := installpath.NormalizeForCompare(path)
	for _, other := range v.localPaths[key] {
		if other.ItemID != id {
			return fmt.Errorf("该文件仍由其他本机模组使用，已保留：%s", path)
		}
	}
	for _, other := range v.marketPaths[key] {
		allowed := false
		for _, j := range v.journals {
			if j.Active == local && j.LocalID == id && j.ComponentKey == other.ComponentKey && j.ownsPath(path) {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("文件仍由模组市场管理，已保留：%s", path)
		}
	}
	return nil
}

// CheckLocalFile 职责：校验环境文件归属和摘要。使用：禁用、更新和修复。边界：摘要错误同时返回现场摘要供删除时保留，不能据此授权写入。
func (v *Inventory) CheckLocalFile(r em.EnvSyncedFile) (string, string, error) {
	if err := v.GuardLocal(r.ItemID); err != nil {
		return "", "", err
	}
	rel, err := v.localRelative(r)
	if err != nil {
		return "", "", err
	}
	if IsConfig(rel) {
		return rel, "", nil
	}
	if err := v.checkLocalOwner(r.ItemID, r.TargetPath); err != nil {
		return "", "", err
	}
	hash, err := Digest(r.TargetPath)
	if err != nil {
		return "", "", err
	}
	if r.SHA256 == "" || hash != "" && !strings.EqualFold(hash, r.SHA256) {
		return rel, hash, fmt.Errorf("%w：%s", errModifiedFile, rel)
	}
	return rel, hash, nil
}

// CheckMarketFile 职责：核验市场文件当前内容和跨来源归属。使用：更新与卸载前。边界：摘要异常只供卸载时保留文件，更新和复用仍须拦截。
func (v *Inventory) CheckMarketFile(r im.ModInstalledFile) (string, string, error) {
	rel, err := MarketRelative(v.Root, r)
	if err != nil {
		return "", "", err
	}
	if IsConfig(rel) {
		return rel, "", nil
	}
	if v.PausedPackage(r.ComponentKey) || v.PausedPackage(r.PackageKey) {
		return "", "", fmt.Errorf("该市场模组处于备份状态，请先禁用本机版本")
	}
	key := installpath.NormalizeForCompare(r.TargetPath)
	for _, other := range v.localPaths[key] {
		allowed := false
		for _, j := range v.journals {
			if j.Active == remote && j.LocalID == other.ItemID && j.ComponentKey == r.ComponentKey && j.ownsPath(r.TargetPath) {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", "", fmt.Errorf("本机资源仍登记此文件，已保留：%s", rel)
		}
	}
	hash, err := Digest(r.TargetPath)
	if err != nil {
		return "", "", err
	}
	if r.Sha256 == "" || hash != "" && !strings.EqualFold(hash, r.Sha256) {
		return rel, hash, fmt.Errorf("市场%w：%s", errModifiedFile, rel)
	}
	return rel, hash, nil
}

// remove 职责：为独占目标建立撤销信息。使用：本机禁用和市场卸载。边界：配置及已经消失的路径不加入删除清单。
func (p *Plan) remove(rel, hash string) error {
	if hash == "" || IsConfig(rel) {
		return nil
	}
	if err := p.remember(filepath.Join(p.Root, rel), hash); err != nil {
		return err
	}
	p.writes.Files = append(p.writes.Files, change{Path: rel, Before: hash})
	return nil
}

// preserveModified 职责：登记退出时跳过的外部改动文件。使用：仅在文件归属和路径核对通过后调用。
// 边界：磁盘上已经不存在的文件不计为保留，不生成删除或覆盖计划。
func (p *Plan) preserveModified(path, hash string) {
	if hash == "" {
		return
	}
	if p.preserved == nil {
		p.preserved = make(map[string]bool)
	}
	p.preserved[installpath.NormalizeForCompare(path)] = true
}

// PreservedModified 职责：报告本次退出保留的具体文件。使用：市场卸载明细与恢复预检。边界：不表示共享或配置文件。
func (p *Plan) PreservedModified(path string) bool {
	return p.preserved[installpath.NormalizeForCompare(path)]
}

// CleanupRemovedDirs 职责：回收本轮移除目标留下的空目录。使用：仅在卸载或禁用事务提交后调用。
// 边界：再次校验当前根与链接，止于 BepInEx 各受保护分类目录，清理失败不撤销已提交操作。
func (p *Plan) CleanupRemovedDirs() {
	if len(p.writes.Files) == 0 || CheckRoot(p.Root) != nil {
		return
	}
	for _, f := range p.writes.Files {
		if f.Before == "" || f.After != "" {
			continue
		}
		target := filepath.Join(p.Root, f.Path)
		rel, err := Relative(p.Root, target)
		if err != nil {
			continue
		}
		bucket, _, _ := strings.Cut(rel, "/")
		_ = environment.RemoveEmptyParents(filepath.Join(p.Root, bucket), filepath.Dir(target))
	}
}

// DisableLocal 职责：禁用本机模组并恢复市场备份。使用：普通禁用和临时更新。边界：外部改动必须先由用户处理。
func (p *Plan) DisableLocal(id string) error {
	return p.planLocalExit(id, false)
}

// DeleteLocal 职责：规划删除库项前可安全移除的游戏文件并报告保留数量。
// 使用：单项及批量删除。边界：存在来源切换时同普通禁用一样严格校验。
func (p *Plan) DeleteLocal(id string) (int, error) {
	if err := p.planLocalExit(id, true); err != nil {
		return 0, err
	}
	return len(p.preserved), nil
}

// planLocalExit 职责：区分只需释放的记录、可删除文件和需恢复的市场版本。
// 使用：禁用和删除共用。边界：旧根和市场托管重叠记录不授权删除，恢复市场备份时不放宽摘要。
// 逻辑流：检查暂停状态 => 区分仅释放记录的目标 => 核验剩余归属与摘要 => 规划移除和恢复。
func (p *Plan) planLocalExit(id string, deleting bool) error {
	if err := p.GuardLocal(id); err != nil {
		return err
	}
	_, active := p.LocalState(id)
	for _, r := range p.localFiles[id] {
		if !active && p.OldGameTarget(r.TargetPath) {
			continue
		}
		if deleting && !active && len(p.marketPaths[installpath.NormalizeForCompare(r.TargetPath)]) > 0 {
			continue
		}
		rel, hash, err := p.CheckLocalFile(r)
		if deleting && !active && errors.Is(err, errModifiedFile) {
			p.preserveModified(r.TargetPath, hash)
			continue
		}
		if err != nil {
			return err
		}
		if err := p.remove(rel, hash); err != nil {
			return err
		}
	}
	for _, j := range p.journals {
		if j.Active == local && j.LocalID == id {
			if err := p.restoreSource(j); err != nil {
				return err
			}
		}
	}
	return nil
}

// UninstallRemote 职责：移除未改动的独占文件，仅对最终释放的组件恢复旧来源。
// 使用：传入 V2 已剔除共享文件的集合。边界：外部改动只能保留，跨根或同路径恢复冲突必须阻断。
// 逻辑流：核对暂停状态 => 判断独占文件是否保留 => 核实共享引用 => 为最后一个引用恢复来源。
func (p *Plan) UninstallRemote(key string, exclusive []im.ModInstalledFile) error {
	if err := p.guardRemote(key, true); err != nil {
		return err
	}
	freed := map[string]bool{}
	for _, r := range exclusive {
		freed[r.ComponentKey] = true
		if p.OldGameTarget(r.TargetPath) {
			continue
		}
		rel, hash, err := p.CheckMarketFile(r)
		if err != nil && !errors.Is(err, errModifiedFile) {
			return err
		}
		for _, other := range p.marketPaths[installpath.NormalizeForCompare(r.TargetPath)] {
			if other.ID != r.ID {
				return fmt.Errorf("市场文件仍有其他归属，已保留：%s", rel)
			}
		}
		if errors.Is(err, errModifiedFile) {
			p.preserveModified(r.TargetPath, hash)
			continue
		}
		if err := p.remove(rel, hash); err != nil {
			return err
		}
	}
	for _, j := range p.journals {
		if j.Active != remote {
			continue
		}
		refs := p.refs[j.ComponentKey]
		if !freed[j.ComponentKey] && !refs[key] && j.PackageKey != key && j.ComponentKey != key {
			continue
		}
		shared := false
		for other := range refs {
			if other != key {
				shared = true
			}
		}
		if shared {
			continue
		}
		if err := p.restoreSource(j); err != nil {
			return err
		}
	}
	return nil
}

// restoreSource 职责：把本次待删除且路径相同的文件合并成一次替换，并恢复旧版独有文件。使用：来源退出时调用。边界：有外部占用或备份损坏时整批拒绝。
func (p *Plan) restoreSource(j *journal) error {
	if !installpath.Equal(j.Root, p.Root) {
		return fmt.Errorf("来源备份属于其他游戏目录，请切回原游戏目录恢复备份后再操作")
	}
	byPath := map[string]int{}
	for i, f := range p.writes.Files {
		byPath[installpath.NormalizeForCompare(f.Path)] = i
	}
	for i, old := range j.Files {
		dst := filepath.Join(p.Root, old.Path)
		rel, err := Relative(p.Root, dst)
		if err != nil {
			return err
		}
		if IsConfig(rel) || old.Before == "" {
			return fmt.Errorf("模组备份文件证据无效：%s", rel)
		}
		if p.PreservedModified(dst) {
			return fmt.Errorf("来源备份的恢复目标已被修改，已保留文件及备份：%s", rel)
		}
		if err := p.checkRestoreOwner(j, dst, old.Before); err != nil {
			return err
		}
		src, err := j.path(i)
		if err != nil {
			return err
		}
		if err := p.remember(src, old.Before); err != nil {
			return fmt.Errorf("来源备份校验失败：%w", err)
		}
		if n, ok := byPath[installpath.NormalizeForCompare(rel)]; ok {
			if p.writes.Files[n].After != "" {
				return fmt.Errorf("恢复目标重复：%s", rel)
			}
			p.writes.Files[n].After = old.Before
			p.writes.Files[n].source = src
		} else {
			if err := p.remember(dst, ""); err != nil {
				return err
			}
			p.writes.Files = append(p.writes.Files, change{Path: rel, After: old.Before, source: src})
		}
	}
	p.release = append(p.release, j)
	return nil
}

// checkRestoreOwner 职责：检查被暂停来源的原始登记仍在且未被第三方占用。使用：每个恢复目标逐一查询。边界：即使内容相同也不能接管其他资源。
func (p *Plan) checkRestoreOwner(j *journal, path, hash string) error {
	key := installpath.NormalizeForCompare(path)
	found := false
	for _, r := range p.localPaths[key] {
		if r.ItemID != j.LocalID {
			return fmt.Errorf("恢复目标被其他本机资源使用：%s", path)
		}
		if j.Active == remote {
			if _, err := p.localRelative(r); err != nil {
				return err
			}
			found = strings.EqualFold(r.SHA256, hash)
		}
	}
	for _, r := range p.marketPaths[key] {
		if r.ComponentKey != j.ComponentKey {
			return fmt.Errorf("恢复目标被其他市场组件使用：%s", path)
		}
		if j.Active == local {
			if _, err := MarketRelative(p.Root, r); err != nil {
				return err
			}
			found = strings.EqualFold(r.Sha256, hash)
		}
	}
	if !found {
		return fmt.Errorf("被备份的原始文件归属已变化，已保留备份：%s", path)
	}
	return nil
}
