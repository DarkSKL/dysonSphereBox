package modownership

// 文件职责：规划禁用、卸载、同源替换中可移除的文件和可恢复的旧来源。
// 使用：整批校验通过后再执行，数据库事务失败时使用本次撤销记录还原。
// 边界：保留配置、共享组件、已改动文件和其它归属，旧目录仅释放登记，恢复备份不得覆盖用户改动。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/paths"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
)

// errModifiedFile 职责：只标识常规文件摘要不符或缺失登记摘要。使用：删除或卸载时辨别允许保留的目标。
// 边界：绝不包装路径、占用和读取错误，启用、禁用、更新与来源切换仍须严格校验。
var errModifiedFile = errors.New("模组文件已被修改或缺少校验信息，已保留")

// checkLocalOwner 职责：阻止本机删除或修复其他来源的目标。使用：已核验根目录的本机同步路径。边界：只允许当前条目亲自暂停的市场归属。
func (v *Inventory) checkLocalOwner(id, path string) error {
	key := paths.NormalizeForCompare(path)
	for _, other := range v.localPaths[key] {
		if other.ItemID != id {
			return fmt.Errorf("该文件仍由其他本机模组使用，已保留：%s", path)
		}
	}
	for _, other := range v.marketPaths[key] {
		allowed := false
		for _, j := range v.journals {
			if j.Active == local && j.LocalID == id && j.ComponentKey == marketComponent(other) && j.ownsPath(path) {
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
	if v.PausedPackage(marketComponent(r)) || v.PausedPackage(r.PackageKey) && v.activeReference(marketComponent(r)) == "" {
		return "", "", fmt.Errorf("该市场模组处于备份状态，请先禁用本机版本")
	}
	key := paths.NormalizeForCompare(r.TargetPath)
	for _, other := range v.localPaths[key] {
		allowed := false
		for _, j := range v.journals {
			if j.Active == remote && j.LocalID == other.ItemID && j.ComponentKey == marketComponent(r) && j.ownsPath(r.TargetPath) {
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
	return p.queue(change{Path: rel, Before: hash})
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
	p.preserved[paths.NormalizeForCompare(path)] = true
}

// PreservedModified 职责：报告本次退出保留的具体文件。使用：市场卸载明细与恢复预检。边界：不表示共享或配置文件。
func (p *Plan) PreservedModified(path string) bool {
	return p.preserved[paths.NormalizeForCompare(path)]
}

// CleanupRemovedDirs 职责：回收本轮移除目标留下的空目录。使用：仅在卸载或禁用事务提交后调用。
// 边界：再次校验当前根与链接，止于 BepInEx 各受保护分类目录，清理失败不撤销已提交操作。
func (p *Plan) CleanupRemovedDirs() {
	if !p.committed || len(p.writes.Files) == 0 || CheckRoot(p.Root) != nil {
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

// VerifyLocalExitCopies 职责：在禁用事务提交前复核作为移除依据的镜像；使用：禁用回调最后一步；边界：只读取已纳入计划的磁盘文件，可在现有事务内调用。
func (p *Plan) VerifyLocalExitCopies(id string) error {
	for _, row := range p.localFiles[id] {
		if hash := p.checks[row.SourcePath]; hash != "" {
			if err := p.requireLocalExitCopy(row, hash); err != nil {
				return err
			}
		}
	}
	return nil
}

// DeleteLocal 职责：规划删除库项前可安全移除的游戏文件并报告保留数量。
// 使用：单项及批量删除。边界：覆盖备份恢复位置时严格校验，其余被改动文件可保留。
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
	p.trackLocalItem(id)
	_, active := p.LocalState(id)
	for _, r := range p.localFiles[id] {
		if !active && p.OldGameTarget(r.TargetPath) {
			continue
		}
		if deleting && !active && len(p.marketPaths[paths.NormalizeForCompare(r.TargetPath)]) > 0 {
			continue
		}
		rel, hash, err := p.CheckLocalFile(r)
		if err == nil || errors.Is(err, errModifiedFile) {
			if IsConfig(rel) {
				continue
			}
			if hash == "" {
				// 缺失的目标无需移除，仍要记录空位，避免提交时遗留新出现的文件。
				if err := p.remember(r.TargetPath, ""); err != nil {
					return err
				}
				continue
			}
			if !deleting || err == nil {
				if err := p.requireLocalExitCopy(r, hash); err != nil {
					return err
				}
			}
		}
		if active && hash != "" && errors.Is(err, errModifiedFile) {
			for _, j := range p.journals {
				if j.Active == local && j.LocalID == id && j.ownsPath(r.TargetPath) {
					return restoreConflict(r.TargetPath)
				}
			}
		}
		if deleting && errors.Is(err, errModifiedFile) {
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

// requireLocalExitCopy 职责：在移走游戏文件前证明镜像仍保存同样的字节；使用：禁用和删除规划；边界：任何缺失、链接或不同副本均不能授权移除游戏文件。
func (p *Plan) requireLocalExitCopy(row em.EnvSyncedFile, hash string) error {
	if !filepath.IsAbs(row.SourcePath) || paths.Equal(row.SourcePath, row.TargetPath) {
		return fmt.Errorf("原客户端镜像路径无效，已保留游戏文件：%s", row.TargetPath)
	}
	resolved, err := filepath.EvalSymlinks(row.SourcePath)
	if os.IsNotExist(err) {
		return fmt.Errorf("游戏文件没有客户端副本，已保留：%s。请先用游戏侧更新客户端镜像，再重试", row.TargetPath)
	}
	if err != nil {
		return err
	}
	if !paths.Equal(resolved, row.SourcePath) {
		return fmt.Errorf("原客户端镜像路径经过链接，已保留游戏文件：%s", row.TargetPath)
	}
	if err := p.remember(row.SourcePath, hash); err != nil {
		return fmt.Errorf("客户端镜像无法确认保存相同内容，已保留游戏文件：%s。请核对并另存已有镜像，再用游戏侧更新客户端镜像：%w", row.TargetPath, err)
	}
	return nil
}

// UninstallRemote 职责：移除未改动的独占文件，仅对最终释放的组件恢复旧来源。
// 使用：传入已剔除共享文件的集合。边界：外部改动只能保留，跨根或同路径恢复冲突必须阻断。
// 逻辑流：核对暂停状态 => 判断独占文件是否保留 => 核实共享引用 => 为最后一个引用恢复来源。
func (p *Plan) UninstallRemote(key string, exclusive []im.ModInstalledFile) error {
	if err := p.guardRemote(key, true); err != nil {
		return err
	}
	p.trackMarketKey(key)
	freed := map[string]bool{}
	p.retiring = map[string]bool{}
	seen := map[string]bool{}
	for _, r := range exclusive {
		component := marketComponent(r)
		if err := p.checkUninstallFileScope(key, r); err != nil {
			return err
		}
		pathKey := paths.NormalizeForCompare(r.TargetPath)
		rows := p.marketPaths[pathKey]
		if !slices.ContainsFunc(rows, func(existing im.ModInstalledFile) bool { return sameMarketRecord(existing, r) }) {
			return fmt.Errorf("卸载文件归属已变化：%s", r.RelativePath)
		}
		freed[component] = true
		p.trackMarketKey(component)
		p.retiring[component] = true
		if p.OldGameTarget(r.TargetPath) {
			continue
		}
		if seen[pathKey] {
			continue
		}
		seen[pathKey] = true
		if len(rows) > 1 {
			checked, err := p.checkDuplicateUninstallPath(key, pathKey, r, rows, freed)
			if err != nil {
				return err
			}
			r = checked
		}
		rel, hash, err := p.CheckMarketFile(r)
		if err != nil && !errors.Is(err, errModifiedFile) {
			return err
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
		var remaining []string
		for other := range refs {
			if other != key {
				remaining = append(remaining, other)
			}
		}
		if len(remaining) > 0 {
			if j.PackageKey == key && paths.Equal(j.Root, p.Root) {
				slices.Sort(remaining)
				next := *j
				next.PackageKey = remaining[0]
				p.migrate[j.id] = next
			}
			continue
		}
		p.retiring[j.ComponentKey] = true
		if err := p.restoreSource(j); err != nil {
			return err
		}
	}
	return nil
}

// checkUninstallFileScope 职责：核对文件是否可随指定根包退出。使用：卸载的代表记录与同路径历史登记。边界：任何其他根包的引用都禁止物理移除。
func (p *Plan) checkUninstallFileScope(key string, file im.ModInstalledFile) error {
	component := marketComponent(file)
	if component == "" || file.PackageKey != key && component != key && !p.refs[component][key] {
		return fmt.Errorf("文件不属于待卸载的模组：%s", file.RelativePath)
	}
	for owner := range p.refs[component] {
		if owner != key {
			return fmt.Errorf("文件仍由其他模组共享：%s", file.RelativePath)
		}
	}
	return nil
}

// checkDuplicateUninstallPath 职责：复核同包历史重复记录并为唯一一次删除选取有效登记。使用：登记层按物理目标去重之后。边界：跨包、无摘要、摘要不一致或仍有共享引用的记录不能一起退役。
func (p *Plan) checkDuplicateUninstallPath(key, pathKey string, file im.ModInstalledFile, rows []im.ModInstalledFile, freed map[string]bool) (im.ModInstalledFile, error) {
	selected := file
	for _, row := range rows {
		if row.PackageKey != key || file.Sha256 == "" || !strings.EqualFold(file.Sha256, row.Sha256) {
			return file, fmt.Errorf("同路径记录的归属或摘要不一致，已保留目标：%s", file.TargetPath)
		}
		if err := p.checkUninstallFileScope(key, row); err != nil {
			return file, err
		}
		component := marketComponent(row)
		freed[component], p.retiring[component] = true, true
		p.trackMarketKey(component)
		for _, j := range p.journals {
			if j.Active == remote && j.ComponentKey == component && j.ownsPath(row.TargetPath) {
				selected = row
			}
		}
	}
	if p.uninstallDuplicatePaths == nil {
		p.uninstallDuplicatePaths = make(map[string]string)
	}
	p.uninstallDuplicatePaths[pathKey] = file.TargetPath
	return selected, nil
}

// restoreSource 职责：把本次待删除且路径相同的文件合并成一次替换，并恢复旧版独有文件。使用：来源退出时调用。边界：有外部占用或备份损坏时整批拒绝。
func (p *Plan) restoreSource(j *journal) error {
	if !paths.Equal(j.Root, p.Root) {
		return fmt.Errorf("来源备份属于其他游戏目录，请切回原游戏目录恢复备份后再操作")
	}

	for i, old := range j.Files {
		dst := filepath.Join(p.Root, old.Path)
		rel, err := Relative(p.Root, dst)
		if errors.Is(err, errTargetDirectory) {
			return restoreConflict(dst)
		}
		if err != nil {
			return err
		}
		if IsConfig(rel) || old.Before == "" {
			return fmt.Errorf("模组备份文件证据无效：%s", rel)
		}
		if p.PreservedModified(dst) {
			return restoreConflict(dst)
		}
		if p.skipped[paths.NormalizeForCompare(dst)] || p.incoming[paths.NormalizeForCompare(dst)] != "" {
			return fmt.Errorf("来源备份的恢复目标与本批文件决策冲突：%s", dst)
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
		if n, ok := p.writeIndex[paths.NormalizeForCompare(rel)]; ok {
			if p.writes.Files[n].After != "" {
				return fmt.Errorf("恢复目标重复：%s", rel)
			}
			p.writes.Files[n].After = old.Before
			p.writes.Files[n].source = src
		} else {
			if err := p.remember(dst, ""); err != nil {
				if hash, digestErr := Digest(dst); digestErr == nil && hash != "" {
					return restoreConflict(dst)
				}
				return err
			}
			if err := p.queue(change{Path: rel, After: old.Before, source: src}); err != nil {
				return err
			}
		}
	}
	p.release = append(p.release, j)
	return nil
}

// restoreConflict 职责：提供来源恢复冲突的准确位置和可逆处理方式；使用：检测到玩家改动占用原目标；边界：保留当前文件和旧备份。
func restoreConflict(path string) error {
	return fmt.Errorf("来源备份的恢复位置已被占用：%s。若由其他模组管理，请先退出该模组；若是手动文件或目录，请先另存并移走，再重试恢复", path)
}

// checkRestoreOwner 职责：检查被暂停来源的原始登记仍在且未被第三方占用。使用：每个恢复目标逐一查询。边界：即使内容相同也不能接管其他资源。
func (p *Plan) checkRestoreOwner(j *journal, path, hash string) error {
	key := paths.NormalizeForCompare(path)
	locals, markets := p.localPaths[key], p.marketPaths[key]
	retiringDuplicates := j.Active == remote && p.uninstallDuplicatePaths[key] != ""
	if len(locals) > 1 || len(markets) > 1 && !retiringDuplicates {
		return fmt.Errorf("恢复目标有重复的来源登记，已保留备份：%s", path)
	}
	found := false
	for _, r := range locals {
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
	for _, r := range markets {
		if marketComponent(r) != j.ComponentKey && !(retiringDuplicates && p.retiring[marketComponent(r)]) {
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
