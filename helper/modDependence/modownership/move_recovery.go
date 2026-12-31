package modownership

// 文件职责：按同卷移动凭据恢复原件。使用：排他发布日志的逆序恢复。边界：目标已有外来文件时保留两边并等待重试。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
)

// restoreMoved 职责：撤回实际发布的对象并归还原件；使用：每项逆序恢复；边界：移动的两段均可独立重试。
// 逻辑流：核对原件所在位置 => 将本轮发布文件移到撤销槽 => 以排他移动归还原件。
func (j *journal) restoreMoved(i int, target string) error {
	f := j.Files[i]
	current, err := Digest(target)
	if err != nil {
		return err
	}
	var published bool
	if current != "" && f.After != "" {
		id, err := fileops.FileIdentity(target)
		if err != nil {
			return err
		}
		published = SamePublication(f.WrittenID, id)
	}
	var original string
	if f.Before != "" {
		old, err := j.stagedPath(i, ".old")
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil {
			moved, err := Digest(old)
			if err != nil {
				return err
			}
			if moved != "" {
				if err := checkFileEvidence(old, f.Before, f.BeforeID); err != nil {
					return err
				}
				original = old
			}
		}
		if original == "" {
			if !published && strings.EqualFold(current, f.Before) {
				return nil
			}
			backup, err := j.path(i)
			if err != nil {
				return err
			}
			return fmt.Errorf("模组原件不可用：%s。请先保留目标现有文件，再核对独立备份 %s 并将原版复制回目标后重试", target, backup)
		}
	}
	if current != "" && !published {
		if original == "" {
			return nil
		}
		return fmt.Errorf("恢复目标已有其他文件：%s。请将占用文件移到安全位置后重试，原件仍在 %s", target, original)
	}
	if published {
		undo, err := j.stagedPath(i, ".undo")
		if err != nil {
			return err
		}
		if err := checkFileEvidence(target, f.After, f.WrittenID); err != nil {
			return err
		}
		if err := fileops.MoveNew(target, undo); err != nil {
			return err
		}
		if err := checkFileEvidence(undo, f.After, f.WrittenID); err != nil {
			return err
		}
	}
	if original == "" {
		return nil
	}
	if err := fileops.EnsureSafeDirectory(j.storageRoot(), filepath.Dir(target)); err != nil {
		return err
	}
	if err := j.checkWritable(); err != nil {
		return err
	}
	if err := checkFileEvidence(original, f.Before, f.BeforeID); err != nil {
		return err
	}
	return fileops.MoveNew(original, target)
}
