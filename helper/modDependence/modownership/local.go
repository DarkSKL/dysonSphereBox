package modownership

// 文件职责：为资源库模组计算安全的新增、替换和移除差异。
// 使用：本机、社区、论坛导入后的启用和同一库项更新。
// 边界：配置只允许首次创建；非本项已存在的相同内容不自动纳管，修复游戏文件前检查占用。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/paths"
	em "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// EnableLocal 职责：生成本机启用差异及应保存的同步记录。使用：调用方在 Apply 前调用。边界：仅替换自有且未修改的旧文件，切换目标需独立确认。
// 逻辑流：核实来源目录和全部旧文件，预检新计划，分离配置和非己方文件，最后加入新版不再包含的旧文件。
func (p *Plan) EnableLocal(item environment.ModResource, layout environment.BepInExModSyncPlan) ([]em.EnvSyncedFile, error) {
	if !paths.Equal(layout.BepInExRoot, p.Root) {
		return nil, fmt.Errorf("模组同步根已变化")
	}
	if err := p.stageMarketOwner(item, layout.Entries); err != nil {
		return nil, err
	}
	p.trackLocalItem(item.ID)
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
			old[paths.NormalizeForCompare(r.TargetPath)] = change{Path: rel, Before: hash}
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
		if !paths.Equal(rel, entry.RelativePath) || entry.Tracked == IsConfig(rel) {
			return nil, fmt.Errorf("计划与实际模组目标不一致：%s", rel)
		}
		key := paths.NormalizeForCompare(entry.TargetPath)
		if seen[key] {
			return nil, fmt.Errorf("多个模组文件指向同一目标：%s", rel)
		}
		seen[key] = true
		if err := CheckLibraryFile(library, entry.SourcePath); err != nil {
			return nil, err
		}
		hash, size, err := paths.SHA256(entry.SourcePath)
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
				if err := p.queue(change{Path: rel, source: entry.SourcePath, After: hash}); err != nil {
					return nil, err
				}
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
			if err := p.queue(change{Path: rel, source: entry.SourcePath, Before: current, After: hash}); err != nil {
				return nil, err
			}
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

// RepairLocal 职责：按用户选定方向修复已登记文件；使用：调用方持有模组写锁；边界：原提交回调继续在单笔事务内运行。
func (p *Plan) RepairLocal(library string, rows []em.EnvSyncedFile, restoreGame bool, finalize func(*gorm.DB) error) error {
	return p.RepairLocalAndReportMissing(library, rows, restoreGame, func(tx *gorm.DB, _ int) error {
		if finalize != nil {
			return finalize(tx)
		}
		return nil
	})
}

// RepairLocalAndReportMissing 职责：修复已登记文件并报告未能回写的数量；使用：调用方持有模组写锁；边界：只有镜像回写可跳过真正缺失的游戏文件，其登记原样保留。
// 逻辑流：整批核对两端及原登记 => 同卷暂存并登记撤销证据 => 发布整批 => 在一笔事务内更新同步登记和库项状态。
func (p *Plan) RepairLocalAndReportMissing(library string, rows []em.EnvSyncedFile, restoreGame bool, finalize func(*gorm.DB, int) error) error {
	repaired, missing, err := p.prepareLocalRepair(library, rows, restoreGame)
	if err != nil {
		return err
	}
	return p.Execute(context.Background(), func(tx *gorm.DB) error {
		now := time.Now()
		for _, r := range repaired {
			result := tx.Model(&em.EnvSyncedFile{}).
				Where("id = ? AND item_id = ? AND kind = ? AND target_path = ? AND source_path = ?", r.ID, r.ItemID, "mod", r.TargetPath, r.SourcePath).
				Updates(map[string]any{"sha256": r.SHA256, "file_size": r.FileSize, "synced_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("本机文件同步证据已变化：%s", r.RelativePath)
			}
		}
		if finalize != nil {
			return finalize(tx, missing)
		}
		return nil
	})
}

// prepareLocalRepair 职责：生成双向修复的共同证据和变更清单；使用：修复事务之前；边界：镜像回写可跳过缺失，路径、归属或读取异常时整批停止。
func (p *Plan) prepareLocalRepair(library string, rows []em.EnvSyncedFile, restoreGame bool) ([]em.EnvSyncedFile, int, error) {
	if p.ctx != nil || p.planning != planningIdle || len(p.writes.Files)+len(p.switches)+len(p.release) != 0 {
		return nil, 0, fmt.Errorf("该模组计划已使用，请创建新计划")
	}
	p.planning = planningInvalid
	if !restoreGame {
		scope, err := newMirrorScope(library)
		if err != nil {
			return nil, 0, err
		}
		if err := scope.checkRoot(); err != nil {
			return nil, 0, err
		}
		if err := p.Status.CheckReadyForRoot(library); err != nil {
			return nil, 0, err
		}
		p.writes.Mirror = scope
		p.writes.Version = mirrorJournal
	}
	seen := make(map[string]bool)
	var repaired []em.EnvSyncedFile
	missing := 0
	for _, row := range rows {
		if err := p.GuardLocal(row.ItemID); err != nil {
			return nil, 0, err
		}
		rel, err := p.localRelative(row)
		if err != nil {
			return nil, 0, err
		}
		if IsConfig(rel) {
			continue
		}
		checked, err := p.planRepairFile(library, row, restoreGame, seen)
		if err != nil {
			return nil, 0, err
		}
		if checked == nil {
			missing++
			continue
		}
		repaired = append(repaired, *checked)
	}
	if len(repaired) == 0 {
		if missing > 0 {
			return nil, 0, fmt.Errorf("游戏侧没有可回写的文件，已保留同步记录。可尝试禁用当前模组以退出来源接替")
		}
		return nil, 0, fmt.Errorf("没有可修复的受管文件")
	}
	p.planning = planningIdle
	return repaired, missing, nil
}

// planRepairFile 职责：核验单条真实登记并比较两端文件；使用：修复预检；边界：只能写入当前库项，任一端重复出现在批次中都要停止。
func (p *Plan) planRepairFile(library string, row em.EnvSyncedFile, restoreGame bool, seen map[string]bool) (*em.EnvSyncedFile, error) {
	registered := false
	for _, r := range p.localFiles[row.ItemID] {
		if row.ID != 0 && r.ID == row.ID && r.Kind == row.Kind && r.SourcePath == row.SourcePath &&
			r.TargetPath == row.TargetPath && r.TargetRootPath == row.TargetRootPath && r.RelativePath == row.RelativePath && r.SHA256 == row.SHA256 {
			registered = true
			break
		}
	}
	if !registered {
		return nil, fmt.Errorf("本机文件的原同步登记已变化：%s", row.RelativePath)
	}
	if err := p.checkLocalOwner(row.ItemID, row.TargetPath); err != nil {
		return nil, err
	}
	if err := CheckLibraryFile(library, row.SourcePath); err != nil {
		return nil, err
	}
	for _, path := range []string{row.SourcePath, row.TargetPath} {
		key := paths.NormalizeForCompare(path)
		if seen[key] {
			return nil, fmt.Errorf("修复批次含重复的文件坐标：%s", path)
		}
		seen[key] = true
	}
	src, dst := row.SourcePath, row.TargetPath
	if !restoreGame {
		src, dst = dst, src
	}
	rel, err := p.writes.relativeTarget(dst)
	if err != nil {
		return nil, err
	}
	hash, size, err := paths.SHA256(src)
	if !restoreGame && errors.Is(err, fs.ErrNotExist) {
		return nil, p.remember(src, "")
	}
	if err != nil {
		return nil, fmt.Errorf("无法读取修复所需的来源文件 %s：%w", src, err)
	}
	if err := p.remember(src, hash); err != nil {
		return nil, err
	}
	before, err := Digest(dst)
	if err != nil {
		return nil, err
	}
	p.checks[dst] = before
	p.trackLocalItem(row.ItemID)
	if !strings.EqualFold(before, hash) {
		if err := p.queue(change{Path: rel, Before: before, After: hash, source: src}); err != nil {
			return nil, err
		}
	}
	row.SHA256, row.FileSize = hash, size
	return &row, nil
}
