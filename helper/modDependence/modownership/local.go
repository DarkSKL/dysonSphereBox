package modownership

// 文件职责：为资源库模组计算安全的新增、替换和移除差异。
// 使用：本机、社区、论坛导入后的启用和同一库项更新。
// 边界：配置只允许首次创建；非本项已存在的相同内容不自动纳管，修复游戏文件前检查占用。

import (
	"fmt"
	"strings"
	"time"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/installer/v2/filemeta"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	em "DysonSphereBox/model/environment"
)

// EnableLocal 职责：生成本机启用差异及应保存的同步记录。使用：调用方在 Apply 前调用。边界：仅替换自有且未修改的旧文件，切换目标需独立确认。
// 逻辑流：核实来源目录和全部旧文件，预检新计划，分离配置和非己方文件，最后加入新版不再包含的旧文件。
func (p *Plan) EnableLocal(item environment.ModResource, layout environment.BepInExModSyncPlan) ([]em.EnvSyncedFile, error) {
	if !installpath.Equal(layout.BepInExRoot, p.Root) {
		return nil, fmt.Errorf("模组同步根已变化")
	}
	if err := p.stageMarketOwner(item, layout.Entries); err != nil {
		return nil, err
	}
	library, err := (environment.Resolver{}).ResolveLibraryPath("mod", item.LibraryPath)
	if err != nil {
		return nil, err
	}
	old := map[string]change{}
	for _, r := range p.localFiles[item.ID] {
		rel, hash, err := p.CheckLocalFile(r)
		if err != nil {
			return nil, err
		}
		if !IsConfig(rel) {
			old[installpath.NormalizeForCompare(r.TargetPath)] = change{Path: rel, Before: hash}
		}
	}
	records := make([]em.EnvSyncedFile, 0, len(layout.Entries))
	seen := map[string]bool{}
	unowned := 0
	now := time.Now()
	for _, entry := range layout.Entries {
		rel, err := Relative(p.Root, entry.TargetPath)
		if err != nil {
			return nil, err
		}
		if !installpath.Equal(rel, entry.RelativePath) || entry.Tracked == IsConfig(rel) {
			return nil, fmt.Errorf("计划与实际模组目标不一致：%s", rel)
		}
		key := installpath.NormalizeForCompare(entry.TargetPath)
		if seen[key] {
			return nil, fmt.Errorf("多个模组文件指向同一目标：%s", rel)
		}
		seen[key] = true
		if err := CheckLibraryFile(library, entry.SourcePath); err != nil {
			return nil, err
		}
		hash, size, err := filemeta.SHA256(entry.SourcePath)
		if err != nil {
			return nil, err
		}
		p.checks[entry.SourcePath] = hash
		current, err := Digest(entry.TargetPath)
		if err != nil {
			return nil, err
		}
		if IsConfig(rel) {
			if current == "" {
				p.checks[entry.TargetPath] = ""
				p.writes.Files = append(p.writes.Files, change{Path: rel, source: entry.SourcePath, After: hash})
			}
			continue
		}
		previous, owned := old[key]
		delete(old, key)
		if p.Switching(entry.TargetPath) {
			current = ""
		} else {
			if err := p.checkLocalOwner(item.ID, entry.TargetPath); err != nil {
				return nil, err
			}
			if owned && current != previous.Before {
				return nil, fmt.Errorf("已同步文件被修改：%s", rel)
			}
			p.checks[entry.TargetPath] = current
			if !owned && current != "" {
				if !strings.EqualFold(current, hash) {
					return nil, fmt.Errorf("模组目标路径冲突，拒绝写入：%s", rel)
				}
				unowned++
				continue
			}
		}
		if current != hash {
			p.writes.Files = append(p.writes.Files, change{Path: rel, source: entry.SourcePath, Before: current, After: hash})
		}
		records = append(records, em.EnvSyncedFile{ItemID: item.ID, Kind: "mod", TargetRootPath: p.Root, TargetPath: entry.TargetPath, SourcePath: entry.SourcePath, RelativePath: rel, SHA256: hash, FileSize: size, SyncedAt: now})
	}
	if len(records) == 0 && unowned > 0 {
		return nil, fmt.Errorf("现有文件内容相同但不属于本机资源，已保留且未接管")
	}
	for _, removed := range old {
		if err := p.remove(removed.Path, removed.Before); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// HasLocalFiles 职责：判断当前库项是否仍有游戏侧清单。使用：删除前即使状态异常也必须检查。边界：不以列表状态代替同步证据。
func (v *Inventory) HasLocalFiles(id string) bool { return len(v.localFiles[id]) > 0 }

// LibraryManaged 职责：判断库目录或可信的作者包名是否与市场重合。使用：资源页提示。边界：最终切换由实际文件计划和数据库决定。
func LibraryManaged(dirs map[string]struct{}, item environment.ModResource) bool {
	if environment.IsInstallerManagedDir(dirs, environment.ModLibraryDirName(item.LibraryPath)) {
		return true
	}
	_, ok := dirs[resourceIdentity(item)]
	return ok
}

// RepairLocal 职责：在用户明确选择的方向更新已登记文件。使用：镜像回写、游戏恢复。边界：不触及配置、暂停项或其他来源的目标。
// 逻辑流：先核对整批路径、归属和两端当前摘要，仅向游戏回写时检查占用，再按授权方向逐项覆盖，证据写入失败则回滚该文件。
func (p *Plan) RepairLocal(library string, rows []em.EnvSyncedFile, restoreGame bool, save func(em.EnvSyncedFile) error) error {
	var eligible []em.EnvSyncedFile
	for _, r := range rows {
		if err := p.GuardLocal(r.ItemID); err != nil {
			return err
		}
		rel, err := p.localRelative(r)
		if err != nil {
			return err
		}
		if IsConfig(rel) {
			continue
		}
		if err := p.checkLocalOwner(r.ItemID, r.TargetPath); err != nil {
			return err
		}
		if err := CheckLibraryFile(library, r.SourcePath); err != nil {
			return err
		}
		for _, path := range []string{r.TargetPath, r.SourcePath} {
			hash, err := Digest(path)
			if err != nil {
				return err
			}
			p.checks[path] = hash
		}
		if (restoreGame && p.checks[r.SourcePath] == "") || (!restoreGame && p.checks[r.TargetPath] == "") {
			return fmt.Errorf("修复所需的来源文件缺失：%s", rel)
		}
		eligible = append(eligible, r)
	}
	if len(eligible) == 0 {
		return fmt.Errorf("没有可修复的受管文件，已有配置保持不变")
	}
	if restoreGame {
		if err := CheckGameNotRunning(p.Root); err != nil {
			return err
		}
	}
	if err := p.recheck(); err != nil {
		return err
	}
	for _, r := range eligible {
		if err := CheckRoot(p.Root); err != nil {
			return err
		}
		if _, err := p.localRelative(r); err != nil {
			return err
		}
		if err := CheckLibraryFile(library, r.SourcePath); err != nil {
			return err
		}
		src, dst := r.TargetPath, r.SourcePath
		if restoreGame {
			src, dst = dst, src
		}
		if err := CheckDigest(src, p.checks[src]); err != nil {
			return err
		}
		if err := CheckDigest(dst, p.checks[dst]); err != nil {
			return err
		}
		_, err := environment.OverwriteFileWithCommit(src, dst, r.RelativePath, func(file environment.SyncedFilePlan) error {
			if !strings.EqualFold(file.SHA256, p.checks[src]) {
				return fmt.Errorf("修复过程中源文件发生变化，请重新确认")
			}
			r.SHA256, r.FileSize = file.SHA256, file.FileSize
			return save(r)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
