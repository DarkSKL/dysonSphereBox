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
	// published 职责：保存成功移动前的对象凭据；使用：目标身份尚未读出时恢复；边界：移动失败时为空。
	published []os.FileInfo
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
	s.created.TargetIDs = make([]string, len(s.created.TargetPaths))
	s.published = make([]os.FileInfo, len(s.created.TargetPaths))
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

// Publish 职责：将本次暂存的资源排他移到已选定的位置，并记录移动前的身份。
// 使用：市场写入回调；边界：同名同内容也不复用，补齐机甲只发布缺失副本，失败只撤销已成功移动的对象。
func (s *ReplaceSnapshot) Publish(plan ImportPlan) error {
	if err := plan.CheckTargets(); err != nil {
		return err
	}
	for i, target := range s.created.TargetPaths {
		root := filepath.Dir(target)
		if err := fileops.EnsureSafeDirectory(root, root); err != nil {
			return err
		}
		if plan.directory() {
			if err := s.publishStaged(plan.SourcePath, i); err != nil {
				return err
			}
		} else if err := s.publishFile(plan, i); err != nil {
			return err
		}
	}
	return nil
}

// publishFile 职责：将已校验的文件或内联编码暂存到目标同卷；使用：逐个发布普通文件；边界：暂存目录独占，生产目标始终排他移动。
func (s *ReplaceSnapshot) publishFile(plan ImportPlan, index int) error {
	root := filepath.Dir(s.created.TargetPaths[index])
	dir, err := os.MkdirTemp(root, ".dsbox-write-market-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	staged := filepath.Join(dir, "resource")
	if plan.SourcePath == "" {
		err = os.WriteFile(staged, []byte(plan.Code), 0644)
	} else {
		err = fileops.CopyFile(plan.SourcePath, staged, 0644)
	}
	if err != nil {
		return err
	}
	return s.publishStaged(staged, index)
}

// publishStaged 职责：排他移动已校验的资源并记录凭据；使用：文件或目录发布；边界：移动成功即登记回滚凭据，目标身份读取失败也可复核。
func (s *ReplaceSnapshot) publishStaged(staged string, index int) error {
	before, err := openedResourceInfo(staged)
	if err != nil {
		return err
	}
	if err := s.created.matchesContent(staged); err != nil {
		return err
	}
	if _, err := movedResourceIdentity(staged, before); err != nil {
		return err
	}
	target := s.created.TargetPaths[index]
	if err := fileops.MoveNew(staged, target); err != nil {
		return fmt.Errorf("发布资源失败，请重新导入：%w", err)
	}
	s.published[index] = before
	identity, err := movedResourceIdentity(target, before)
	if err != nil {
		return err
	}
	s.created.TargetIDs[index] = identity
	return nil
}

// openedResourceInfo 职责：通过打开的句柄读取对象身份；使用：移动前后用 os.SameFile 比对；边界：返回前关闭句柄，避免 Windows 重命名共享冲突。
func openedResourceInfo(path string) (os.FileInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.Stat()
}

// movedResourceIdentity 职责：确认仍是本次移动的对象并读取目标完整凭据；使用：发布后登记或回收后复核。
// 边界：NTFS 可能沿用同名旧文件的创建时间；移动比较使用对象身份，持久化与后续写入仍匹配完整凭据。
func movedResourceIdentity(path string, before os.FileInfo) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !os.SameFile(before, after) {
		return "", fmt.Errorf("移动后目标不是原对象，已保留：%s", path)
	}
	identity, err := fileops.FileIdentity(path)
	if err != nil {
		return "", err
	}
	current, err := openedResourceInfo(path)
	if err != nil {
		return "", err
	}
	if !os.SameFile(after, current) {
		return "", fmt.Errorf("读取文件凭据期间目标已更换，已保留：%s", path)
	}
	return identity, nil
}

// CheckPublished 职责：在尝试恢复启用前复核本批目标；使用：市场替换已启用资源；边界：只核验本次新建对象。
func (s *ReplaceSnapshot) CheckPublished() error {
	if !s.created.sameObjects(s.created.TargetPaths) {
		return fmt.Errorf("导入目标已更换，请刷新后重试")
	}
	return s.created.CheckIntegrity()
}

// discardCreated 职责：撤销已确认是本次写入的目标。使用：市场事务回滚。边界：先排他移到同卷私有目录再复核，绝不按原路径删除已替换的对象。
func (s *ReplaceSnapshot) discardCreated(target string, before os.FileInfo, identity string) error {
	if err := s.verifyPublishedObject(target, before, identity); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(target), ".dsbox-replace-")
	if err != nil {
		return err
	}
	discard := filepath.Join(dir, "discard")
	if err := fileops.MoveNew(target, discard); err != nil {
		return errors.Join(err, os.Remove(dir))
	}
	// 已移到独占目录后再复核，移动期间替换进来的对象不能被删除。
	if err := s.verifyPublishedObject(discard, before, ""); err != nil {
		if restoreErr := fileops.MoveNew(discard, target); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("无法归还变更的文件，已保留在 %s：%w", discard, restoreErr))
		}
		return errors.Join(err, os.Remove(dir))
	}
	if err := os.RemoveAll(discard); err != nil {
		return err
	}
	return os.Remove(dir)
}

// verifyPublishedObject 职责：按移动前凭据核对对象和内容；使用：回滚前与回收后；边界：有持久化身份时一并复核，无该身份时仍须是同一对象。
func (s *ReplaceSnapshot) verifyPublishedObject(path string, before os.FileInfo, identity string) error {
	if identity != "" {
		actual, err := movedResourceIdentity(path, before)
		if err != nil || actual != identity {
			return errors.Join(err, fmt.Errorf("导入后目标身份无法确认，已保留：%s", path))
		}
	} else {
		current, err := openedResourceInfo(path)
		if err != nil {
			return err
		}
		if !os.SameFile(before, current) {
			return fmt.Errorf("导入后目标被更换，已保留：%s", path)
		}
	}
	return s.created.matchesContent(path)
}

// Restore 职责：先撤销新建目标再逆序还原已移走的旧文件。使用：任一步失败。边界：原路径被他人写入时保留双方并返回快照位置。
func (s *ReplaceSnapshot) Restore() error {
	var result error
	// 只处理确实完成排他移动的目标，尚未取得持久化身份时使用源对象凭据。
	for i, before := range s.published {
		if before == nil {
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
		result = errors.Join(result, s.discardCreated(path, before, s.created.TargetIDs[i]))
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
