package market

// 文件职责：按身份和摘要完成社区模组恢复的磁盘步骤。
// 使用：正常提交、同进程回滚及启动恢复；边界：未知对象保留，删除只作用于已验证的私有暂存内容。

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/constant/logging"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/helper/system"
)

// modIndexGuard 职责：把索引、日志或备份证据绑定到当前路径；使用：预检和各次移动尝试；边界：空证据只允许路径不存在。
type modIndexGuard struct {
	path     string
	evidence modIndexEvidence
}

// verify 职责：确认文件仍符合本次移动前的预期；使用：每次尝试前；边界：无证据时任何占位均拦截。
func (guard modIndexGuard) verify() error {
	if guard.evidence.ID != "" {
		return verifyModIndex(guard.path, guard.evidence, true)
	}
	if _, err := os.Lstat(guard.path); !os.IsNotExist(err) {
		if err == nil {
			err = os.ErrExist
		}
		return &os.PathError{Op: "确认社区索引位置空缺", Path: guard.path, Err: err}
	}
	return nil
}

// checkModIndexMove 职责：复核发布或回滚所依赖的临时文件、旧目标及备份；使用：在移动系统调用前；边界：备份可缺省，移动源必须有证据。
func checkModIndexMove(source, target modIndexGuard, backups []modIndexGuard) error {
	if source.evidence.ID == "" {
		return fmt.Errorf("缺少社区索引移动来源证据：%s", source.path)
	}
	for _, backup := range backups {
		if backup.path != "" {
			if err := backup.verify(); err != nil {
				return err
			}
		}
	}
	if err := source.verify(); err != nil {
		return err
	}
	return target.verify()
}

// verifyMarketModTree 职责：验证移动后的同一树；使用：发布、还原及清理；边界：只允许 NTFS 同名移动造成根创建时间变化。
func verifyMarketModTree(ctx context.Context, path string, want []tree.Entry) ([]tree.Entry, error) {
	if len(want) == 0 {
		return nil, fmt.Errorf("缺少社区模组目录证据")
	}
	actual, err := fileops.FileIdentity(path)
	if err != nil {
		return nil, err
	}
	expected := slices.Clone(want)
	for i := range expected {
		if (expected[i].Relative == "" || expected[i].Relative == ".") && modownership.SamePublication(expected[i].ID, actual) {
			expected[i].ID = actual
			break
		}
	}
	return tree.Verify(ctx, path, expected, false)
}

// readModIndexEvidence 职责：读取受控索引的对象与指纹；使用：发布前后及回滚；边界：链接和特殊文件无有效证据。
func readModIndexEvidence(path string) (modIndexEvidence, error) {
	id, err := fileops.FileIdentity(path)
	if os.IsNotExist(err) {
		return modIndexEvidence{}, nil
	}
	if err != nil {
		return modIndexEvidence{}, err
	}
	hash, _, err := paths.SHA256(path)
	if err != nil {
		return modIndexEvidence{}, err
	}
	after, err := fileops.FileIdentity(path)
	if err != nil {
		return modIndexEvidence{}, err
	}
	if after != id {
		return modIndexEvidence{}, fmt.Errorf("读取市场索引时对象已变化")
	}
	return modIndexEvidence{ID: id, Digest: hash}, nil
}

// verifyModIndex 职责：验证路径仍包含指定版本和对象；使用：对账、替换及回滚；边界：已经恢复的旧副本可按原摘要识别。
func verifyModIndex(path string, want modIndexEvidence, exact bool) error {
	actual, err := readModIndexEvidence(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual.Digest, want.Digest) || exact && want.ID != "" && !modownership.SamePublication(want.ID, actual.ID) {
		return fmt.Errorf("社区模组市场索引已变化：%s", path)
	}
	return nil
}

// restoreLibrary 职责：识别并逆序还原可能只完成一半的库目录移动；使用：SQLite 未提交；边界：目标有未知内容时不覆盖原位置。
func (j modImportJournal) restoreLibrary(ctx context.Context, target, stage string) error {
	if len(j.Old) > 0 {
		if _, err := verifyMarketModTree(ctx, target, j.Old); err == nil {
			return nil
		}
	}
	candidate, backup := filepath.Join(stage, j.Target), filepath.Join(stage, modPreviousTree)
	if _, err := os.Lstat(target); err == nil {
		if _, err := verifyMarketModTree(ctx, target, j.New); err != nil {
			if _, stagedErr := verifyMarketModTree(ctx, candidate, j.New); stagedErr == nil {
				if len(j.Old) == 0 {
					// 本次对象仍在暂存，原路径的外来对象不参与回滚。
					return nil
				}
				_, backupErr := os.Lstat(backup)
				id, identityErr := fileops.FileIdentity(target)
				if os.IsNotExist(backupErr) && identityErr == nil && modownership.SamePublication(j.Old[0].ID, id) {
					// 原目录仍在原位，保留后来由用户修改的内容。
					return nil
				}
			}
			return err
		}
		if _, err := os.Lstat(stage); os.IsNotExist(err) {
			return fmt.Errorf("社区模组恢复暂存目录丢失")
		} else if err != nil {
			return err
		}
		if err := fileops.MoveNew(target, candidate); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if len(j.Old) == 0 {
		return nil
	}
	if _, err := verifyMarketModTree(ctx, backup, j.Old); err != nil {
		return err
	}
	return fileops.MoveNew(backup, target)
}

// restoreIndex 职责：撤销仅属于本次导入的索引发布；使用：SQLite 未提交时；边界：不覆盖其它进程写入的索引。
func (j modImportJournal) restoreIndex(index, stage string) (err error) {
	if j.NewIndex.Digest == "" {
		// 新索引证据总在替换前落盘，此时当前索引的变化与本次发布无关。
		return nil
	}
	if err := verifyModIndex(index, j.OldIndex, false); err == nil {
		return nil
	}
	if err := verifyModIndex(index, j.NewIndex, true); err != nil {
		if verifyModIndex(filepath.Join(filepath.Dir(index), j.PendingIndex), j.NewIndex, true) == nil {
			// 完整待发布对象仍在原位，正式索引没有由本次事务替换。
			return nil
		}
		return err
	}
	if j.OldIndex.Digest == "" {
		return removeModIndex(index, j.NewIndex)
	}
	backup := filepath.Join(stage, modPreviousIndex)
	backupEvidence, err := readModIndexEvidence(backup)
	if err != nil {
		return err
	}
	if !strings.EqualFold(backupEvidence.Digest, j.OldIndex.Digest) {
		return fmt.Errorf("社区模组市场索引备份已变化：%s", backup)
	}
	// 恢复采用通过摘要核对的内容，备份是否能删除由独立的登记身份决定。
	temp, err := os.CreateTemp(filepath.Dir(index), ".imports-*.tmp")
	if err != nil {
		return err
	}
	name := temp.Name()
	id, err := fileops.FileIdentity(name)
	if err != nil {
		return errors.Join(err, temp.Close())
	}
	source := modIndexGuard{name, modIndexEvidence{ID: id}}
	defer func() {
		if err != nil {
			err = errors.Join(err, source.removeTemporary())
		}
	}()
	if err := copyModIndex(backup, temp); err != nil {
		return err
	}
	source.evidence.Digest = j.OldIndex.Digest
	return moveModIndexFile(source, modIndexGuard{index, j.NewIndex}, modIndexGuard{backup, backupEvidence})
}

// copyModIndex 职责：写入并同步旧索引副本；使用：发布前备份及回滚时恢复；边界：关闭调用方已排他创建的目标句柄。
func copyModIndex(source string, target *os.File) error {
	file, err := os.Open(source)
	if err != nil {
		return errors.Join(err, target.Close())
	}
	_, err = io.Copy(target, file)
	if err == nil {
		err = target.Sync()
	}
	return errors.Join(err, file.Close(), target.Close())
}

// cleanupPendingIndex 职责：按身份和已知内容清理索引临时文件；使用：提交或回滚收尾；边界：无完整内容证据时只删除原来的空文件。
func (j modImportJournal) cleanupPendingIndex(index string) error {
	if j.PendingIndex == "" {
		return nil
	}
	path := filepath.Join(filepath.Dir(index), j.PendingIndex)
	evidence := j.NewIndex
	if evidence.Digest == "" {
		evidence = j.writtenIndex
		if evidence.Digest == "" {
			evidence.ID = j.PendingIndexID
		}
	}
	return (modIndexGuard{path, evidence}).removeTemporary()
}

// removeTemporary 职责：清理本次创建的索引或日志暂存；使用：回滚和失败收尾；边界：未登记内容的暂存须为空，未知非空内容保持原状。
func (guard modIndexGuard) removeTemporary() error {
	if guard.evidence.Digest == "" {
		guard.evidence.Digest = fmt.Sprintf("%x", sha256.Sum256(nil))
	}
	return removeModIndex(guard.path, guard.evidence)
}

// removeModIndex 职责：排他清理仍属于本次写入的单个索引对象；使用：回滚新建索引与回收预留文件；边界：外部替换对象留在原位。
func removeModIndex(path string, expected modIndexEvidence) error {
	evidence, err := tree.Capture(context.Background(), path)
	if err != nil || len(evidence) == 0 {
		return err
	}
	if len(evidence) != 1 || !strings.EqualFold(evidence[0].Digest, expected.Digest) ||
		!modownership.SamePublication(expected.ID, evidence[0].ID) {
		return fmt.Errorf("市场索引暂存或恢复记录证据不符，已保留文件：%s", path)
	}
	return tree.RemoveVerified(path, evidence)
}

// cleanupStage 职责：回收已确认的旧副本或退回暂存的新版；使用：市场和数据库状态一致后；边界：只移除已验证的目录内容。
func (j modImportJournal) cleanupStage(ctx context.Context, stage string) error {
	if err := j.checkStage(stage); err != nil {
		return err
	}
	var result error
	for _, item := range []struct {
		name    string
		entries []tree.Entry
	}{{modPreviousTree, j.Old}, {j.Target, j.New}} {
		path := filepath.Join(stage, item.name)
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		expected := slices.Clone(item.entries)
		if len(expected) == 0 {
			return fmt.Errorf("垃圾回收没有目录证据：%s", path)
		}
		actual, err := fileops.FileIdentity(path)
		if err == nil && modownership.SamePublication(expected[0].ID, actual) {
			expected[0].ID = actual
		}
		if err == nil {
			err = tree.RemoveVerified(path, expected)
		}
		result = errors.Join(result, err)
	}
	if result != nil {
		return result
	}
	root := tree.Entry{Relative: ".", ID: j.StageID, Dir: true}
	backup := filepath.Join(stage, modPreviousIndex)
	if j.IndexBackupID != "" {
		if err := removeModIndex(backup, modIndexEvidence{ID: j.IndexBackupID, Digest: j.OldIndex.Digest}); err != nil {
			return err
		}
	} else if j.OldIndex.Digest != "" {
		evidence, err := readModIndexEvidence(backup)
		if err != nil {
			return err
		}
		if evidence.ID != "" {
			if !strings.EqualFold(evidence.Digest, j.OldIndex.Digest) {
				return fmt.Errorf("社区模组市场索引备份已变化：%s", backup)
			}
			// 目录内只剩摘要相符的旧版备份时，保留原件和目录并正常关闭恢复记录。
			if _, err := tree.Verify(ctx, stage, []tree.Entry{root, {Relative: modPreviousIndex, ID: evidence.ID, Digest: evidence.Digest}}, false); err != nil {
				return err
			}
			system.RecordLogSilently(system.LogEntry{Namespace: "system.recovery.marketModImportLegacyBackup",
				Source: "backend.market", Level: logging.Warn, Handler: logging.System, Action: "保留旧版社区模组索引备份",
				Reason: "旧恢复日志缺少备份对象身份", Data: map[string]interface{}{"operationID": j.OperationID, "backup": backup}})
			return nil
		}
	}
	// 最终只移除身份仍相符的空根目录，意外出现的目录内容不会被递归删除。
	return tree.RemoveVerified(stage, []tree.Entry{root})
}
