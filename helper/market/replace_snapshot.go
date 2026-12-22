package market

// 文件职责：保存市场更新前的旧目标，按指纹撤销本次新建的文件或目录。
// 使用：服务在停用前完成预检，停用后暂存，登记成功后清理。
// 边界：拒绝删除没有本次创建证据的内容，无法自动恢复时保留快照并汇总错误。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
)

// ReplaceSnapshot 职责：记录同卷暂存和新写入范围。使用：每次导入使用独立实例。边界：提交与回滚互斥。
type ReplaceSnapshot struct {
	// items 职责：保存旧版原路径和临时位置。使用：逆序恢复。边界：只含成功移走的目标。
	items []replaceSnapshotItem
	// created 职责：保存写入前确认为空的目标和期望指纹。使用：失败时撤销新内容。边界：内容变化时保留现场。
	created storedImport
}

// replaceSnapshotItem 职责：描述一个旧目标的回收位置。使用：恢复或清理。边界：不记录新文件。
type replaceSnapshotItem struct {
	// target、stash 职责：分别记录原位置与同卷备份。使用：恢复时不允许覆盖新出现的文件。边界：均为本机绝对路径。
	target, stash string
	// previous 职责：记录移动前的内容凭据。使用：删除备份前复查。边界：不对外展示。
	previous LocalImportRecord
	// identity 职责：保存旧文件身份。使用：移动和清理复核。边界：同内容的新对象不能清理。
	identity string
}

// matchesContent 职责：比较指定位置的真实内容。使用：核实移走的旧目标和待撤销的新目标。边界：不跟随链接，不验证快照的文件名。
func (r LocalImportRecord) matchesContent(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if r.directory() && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		hash, err := HashImportTree(path)
		if err != nil {
			return err
		}
		if r.TreeSHA256 != "" && strings.EqualFold(hash, r.TreeSHA256) {
			return nil
		}
	} else if !r.directory() && info.Mode().IsRegular() {
		if ok, err := SHA256Matches(path, r.SHA256); err != nil {
			return err
		} else if ok {
			return nil
		}
	}
	return fmt.Errorf("内容已变化，保留文件：%s", path)
}

// Stage 职责：移走已确认归属的旧目标，并且只对空位登记本次写入预期。使用：写入前最后一步。
// 边界：中途失败仍须调用 Restore，不会因相同内容删除并发创建的未知目标。
// 逻辑流：核对当前根及旧版指纹 => 同目录逐份暂存并复验 => 确认新位置全部为空后允许写入。
func (s *ReplaceSnapshot) Stage(plan ImportPlan) error {
	if err := plan.CheckTargets(); err != nil {
		return err
	}
	if old := plan.Previous; old != nil {
		if plan.owner == nil || !plan.owner.sameObjects(old.TargetPaths) {
			return fmt.Errorf("原资源已被移动或重建，请重新导入")
		}
		if plan.RepairPath != "" {
			if err := old.CheckIntegrity(); err != nil {
				return err
			}
			// 剩余镜像只供环境服务比对复用，失败时仅清理本次新补的一份。
			plan.TargetPaths = []string{plan.RepairPath}
		} else if err := s.stash(*old, plan.owner); err != nil {
			return err
		}
	}
	for _, target := range plan.TargetPaths {
		free, err := availableImportTarget(plan.ResourceType, target, false)
		if err != nil {
			return err
		}
		if !free {
			return fmt.Errorf("导入目标已被占用，请重新导入：%s", target)
		}
	}
	s.created.LocalImportRecord = plan.LocalImportRecord
	return nil
}

// stash 职责：同卷暂存旧版并复核实际被移走的内容。使用：原位替换前调用。边界：已经暂存的项目由外层统一恢复。
func (s *ReplaceSnapshot) stash(old LocalImportRecord, owner *storedImport) error {
	for _, target := range old.TargetPaths {
		dir, err := os.MkdirTemp(filepath.Dir(target), ".dsbox-replace-")
		if err != nil {
			return err
		}
		stash := filepath.Join(dir, "previous")
		if err := fileops.MoveNew(target, stash); err != nil {
			return errors.Join(err, os.Remove(dir))
		}
		item := replaceSnapshotItem{target: target, stash: stash, previous: old, identity: owner.identity(target)}
		s.items = append(s.items, item)
		if err := item.verify(); err != nil {
			return err
		}
	}
	return nil
}

// verify 职责：复核实际被移走的对象。使用：回收后及删除前检查。边界：身份或内容不符时保留快照。
func (item replaceSnapshotItem) verify() error {
	id, err := fileops.FileIdentity(item.stash)
	if err != nil {
		return err
	}
	if id == "" || id != item.identity {
		return fmt.Errorf("旧版快照已被更换，请检查 %s", item.stash)
	}
	return item.previous.matchesContent(item.stash)
}

// Capture 职责：登记成功写入的文件身份。使用：仅在写入明确成功、恢复启用之前调用。
// 边界：只检查写入前确认为空的位置。后续回滚不得删除同路径同内容的替换文件。
func (s *ReplaceSnapshot) Capture() error {
	s.created.TargetIDs = make([]string, len(s.created.TargetPaths))
	var result error
	for i, target := range s.created.TargetPaths {
		id, err := fileops.FileIdentity(target)
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		s.created.TargetIDs[i] = id
	}
	return result
}

// Restore 职责：先撤销新建目标再逆序还原已移走的旧文件。使用：任一步失败。边界：原路径被他人写入时保留双方并返回快照位置。
func (s *ReplaceSnapshot) Restore() error {
	var result error
	// Stage 仅预检空位，未成功采集身份的候选位置不属于本次回滚范围。
	for i, id := range s.created.TargetIDs {
		if id == "" {
			continue
		}
		path := s.created.TargetPaths[i]
		free, err := unoccupied(path)
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		if free {
			continue
		}
		if !s.created.sameObjects([]string{path}) {
			result = errors.Join(result, fmt.Errorf("导入后目标被更换，已保留：%s", path))
			continue
		}
		if err := s.created.matchesContent(path); err != nil {
			result = errors.Join(result, err)
			continue
		}
		result = errors.Join(result, os.RemoveAll(path))
	}
	for i := len(s.items) - 1; i >= 0; i-- {
		item := s.items[i]
		free, err := unoccupied(item.target)
		if err != nil || !free {
			result = errors.Join(result, err, fmt.Errorf("原位置被占用，旧版已保留在 %s", item.stash))
			continue
		}
		if err := fileops.MoveNew(item.stash, item.target); err != nil {
			result = errors.Join(result, fmt.Errorf("从 %s 恢复旧版失败：%w", item.stash, err))
			continue
		}
		result = errors.Join(result, os.Remove(filepath.Dir(item.stash)))
	}
	return result
}

// Cleanup 职责：释放已提交更新的旧目标。使用：仅在索引成功后调用。边界：保留已被外部修改的备份，不能触发已提交事务的回滚。
func (s *ReplaceSnapshot) Cleanup() error {
	var result error
	for _, item := range s.items {
		if err := item.verify(); err != nil {
			result = errors.Join(result, err)
			continue
		}
		if err := os.RemoveAll(item.stash); err != nil {
			result = errors.Join(result, err)
			continue
		}
		result = errors.Join(result, os.Remove(filepath.Dir(item.stash)))
	}
	return result
}
