package modownership

// 文件职责：规划禁用、卸载、同源替换中可移除的文件和可恢复的旧来源。
// 使用：整批校验通过后再执行，数据库事务失败时使用本次撤销记录还原。
// 边界：保留配置、共享组件、已改动文件和其它归属，拒绝脱离当前游戏根的历史记录。

import (
	"fmt"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
)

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

// CheckLocalFile 职责：校验环境文件归属和摘要。使用：禁用、更新和修复。边界：允许清理已消失的登记，不允许删除改动后的文件。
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
		return "", "", fmt.Errorf("模组文件已被修改或缺少校验信息，已保留：%s", rel)
	}
	return rel, hash, nil
}

// CheckMarketFile 职责：核验市场文件当前内容和跨来源归属。使用：更新与卸载前。边界：被同一市场组件暂停的本机证据不属于仍在使用的文件。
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
		return "", "", fmt.Errorf("市场模组文件已被修改或缺少校验信息，已保留：%s", rel)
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

// DisableLocal 职责：预检本机文件并附加需要恢复的市场文件。使用：禁用和单项或批量删除。边界：原来源被暂停时拒绝操作。
func (p *Plan) DisableLocal(id string) error {
	if err := p.GuardLocal(id); err != nil {
		return err
	}
	for _, r := range p.localFiles[id] {
		rel, hash, err := p.CheckLocalFile(r)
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

// UninstallRemote 职责：仅为本次卸载最终释放的组件恢复旧来源。使用：传入 V2 已剔除共享文件的集合。边界：最后一个引用消失前保留原来源备份。
func (p *Plan) UninstallRemote(key string, exclusive []im.ModInstalledFile) error {
	if err := p.GuardRemote(key); err != nil {
		return err
	}
	freed := map[string]bool{}
	for _, r := range exclusive {
		rel, hash, err := p.CheckMarketFile(r)
		if err != nil {
			return err
		}
		for _, other := range p.marketPaths[installpath.NormalizeForCompare(r.TargetPath)] {
			if other.ID != r.ID {
				return fmt.Errorf("市场文件仍有其他归属，已保留：%s", rel)
			}
		}
		if err := p.remove(rel, hash); err != nil {
			return err
		}
		freed[r.ComponentKey] = true
	}
	for _, j := range p.journals {
		if j.Active != remote {
			continue
		}
		refs := p.refs[j.ComponentKey]
		if !freed[j.ComponentKey] && !refs[key] && j.PackageKey != key {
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
		return fmt.Errorf("来源备份与游戏目录不一致，请切回原游戏目录")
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
