package r2modman

// 文件职责：保存事务证据、排他移动包文件并提交清单。
// 使用：确认变更范围且持有盒子 Profile 锁后调用。
// 边界：文件移动从不覆盖已有位置；只在匹配原始快照时替换 mods.yml。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
)

// maxJournalBytes 职责：限制 Profile 恢复证据的大小。使用：JSON 落盘及读取。边界：含两份有独立上限的清单与有限移动条目。
const maxJournalBytes int64 = 64 << 20

// 职责：核对根和清单快照后保存备份及待执行日志。使用：完成对话框确认后。边界：不覆盖旧备份或未完成日志。
func persistPlan(root string, plan changePlan) error {
	if err := checkRootIdentity(root, plan.journal.RootID); err != nil {
		return err
	}
	if err := checkManifestSnapshot(root, plan.journal.Before, plan.journal.BeforeID); err != nil {
		return err
	}
	if err := validateJournal(root, plan.journal, false); err != nil {
		return fmt.Errorf("Profile 变更无法安全提交或恢复：%w", err)
	}
	content, err := json.Marshal(plan.journal)
	if err != nil {
		return err
	}
	if int64(len(content)) > maxJournalBytes {
		return fmt.Errorf("Profile 恢复日志过大")
	}
	backup, err := prepareDestination(root, plan.backup+"/mods.yml")
	if err != nil {
		return err
	}
	if err := writeNew(backup, plan.journal.Before, 0o600); err != nil {
		return err
	}
	journal, err := prepareDestination(root, journalRelativePath)
	if err != nil {
		return err
	}
	return writeNew(journal, content, 0o600)
}

// 职责：验证并移动包文件，最终提交 YAML。使用：待执行日志完整落盘后。边界：清单或文件已变更时停止，由持锁入口检查是否可恢复。
func applyMoves(root string, journal changeJournal) error {
	if err := checkRootIdentity(root, journal.RootID); err != nil {
		return err
	}
	if err := checkManifestSnapshot(root, journal.Before, journal.BeforeID); err != nil {
		return err
	}
	for _, move := range journal.Moves {
		if err := checkRootIdentity(root, journal.RootID); err != nil {
			return err
		}
		if err := moveFile(root, move, move.From, move.To); err != nil {
			return err
		}
	}
	if _, err := inspectMoveStates(root, journal, true); err != nil {
		return err
	}
	path := filepath.Join(root, "mods.yml")
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	temp, cleanup, err := stageWrite(path, journal.After, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer cleanup()
	if err := verifyMovedPackageCoverage(root, journal.Moves); err != nil {
		return err
	}
	if err := checkRootIdentity(root, journal.RootID); err != nil {
		return err
	}
	if err := checkManifestSnapshot(root, journal.Before, journal.BeforeID); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

// 职责：确认待提交包中没有计划外的文件。使用：已逐项验证移动证据且即将发布清单。边界：回滚只处理先前记录的对象，保留外部新增文件。
func verifyMovedPackageCoverage(root string, moves []fileMove) error {
	dirs := make(map[string]bool)
	expected := make(map[string]bool, len(moves))
	for _, move := range moves {
		pkg := strings.SplitN(move.From, "/", 4)[2]
		dirs[pkg] = true
		if !strings.HasPrefix(move.To, backupPrefix) {
			expected[modKey(move.To)] = true
		}
	}
	for pkg := range dirs {
		if err := walkProfileFiles(root, packageDirectories(pkg), func(relative string) error {
			key := modKey(relative)
			if !expected[key] {
				return fmt.Errorf("变更期间包中出现了计划外文件：%s", relative)
			}
			delete(expected, key)
			return nil
		}); err != nil {
			return err
		}
	}
	if len(expected) != 0 {
		return fmt.Errorf("移动完成后有 Profile 包文件缺失，请检查外部改动")
	}
	return nil
}

// 职责：核对根对象是否仍是计划时的 Profile。使用：执行与恢复。边界：旧日志缺少根身份时仍需依赖路径和文件证据。
func checkRootIdentity(root, want string) error {
	if want == "" {
		return nil
	}
	got, err := fileops.FileIdentity(root)
	if err != nil || got != want {
		return fmt.Errorf("Profile 根目录已变化，保留恢复证据")
	}
	return nil
}

// 职责：检查当前清单的内容和对象仍符合计划。使用：显示快照、移动前和清单提交前。边界：旧日志无法提供原对象时仍须匹配字节。
func checkManifestSnapshot(root string, want []byte, wantID string) error {
	data, err := readProfileFile(root, "mods.yml", maxManifestBytes)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, want) {
		return fmt.Errorf("mods.yml 已被其他程序修改，未覆盖外部变更")
	}
	if wantID != "" {
		id, err := fileops.FileIdentity(filepath.Join(root, "mods.yml"))
		if err != nil || id != wantID {
			return fmt.Errorf("mods.yml 文件对象已被替换，未覆盖外部变更")
		}
	}
	return nil
}

// 职责：在安全 Profile 链内创建目标父目录。使用：排他移动与写入。边界：不删除已有目录或中间文件。
func prepareDestination(root, relative string) (string, error) {
	path, err := safeProfilePath(root, relative)
	if err != nil {
		return "", err
	}
	if err := fileops.EnsureSafeDirectory(root, filepath.Dir(path)); err != nil {
		return "", err
	}
	return safeProfilePath(root, relative)
}

// 职责：核实源身份、内容并排他移动到空位。使用：执行和逆序回滚。边界：已有目标不可覆盖，并核对移动后的对象身份。
func moveFile(root string, move fileMove, from, to string) error {
	source, err := safeProfilePath(root, from)
	if err != nil {
		return err
	}
	target, err := prepareDestination(root, to)
	if err != nil {
		return err
	}
	if err := verifyEvidence(root, from, move); err != nil {
		return err
	}
	if err := fileops.MoveNew(source, target); err != nil {
		return fmt.Errorf("无法排他移动 %s：%w", from, err)
	}
	if move.ID != "" {
		if id, err := fileops.FileIdentity(target); err != nil || id != move.ID {
			return fmt.Errorf("移动后的文件对象已变化：%s", to)
		}
	}
	return nil
}

// 职责：记录普通文件身份、大小和 SHA-256。使用：移动计划与恢复证据。边界：大小超限或读取前后可检测的文件变化时舍弃证据。
func captureEvidence(root, relative string) (string, string, int64, error) {
	path, err := safeProfilePath(root, relative)
	if err != nil {
		return "", "", 0, err
	}
	before, err := os.Lstat(path)
	if err != nil {
		return "", "", 0, err
	}
	if !before.Mode().IsRegular() || before.Size() > fileops.MaxZipFileBytes {
		return "", "", 0, fmt.Errorf("Profile 包文件类型或大小无效：%s", relative)
	}
	id, err := fileops.FileIdentity(path)
	if err != nil {
		return "", "", 0, err
	}
	base, err := os.OpenRoot(root)
	if err != nil {
		return "", "", 0, err
	}
	defer base.Close()
	file, err := base.Open(filepath.FromSlash(relative))
	if err != nil {
		return "", "", 0, err
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil || !os.SameFile(before, actual) {
		return "", "", 0, fmt.Errorf("Profile 包文件在读取前变化：%s", relative)
	}
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(file, fileops.MaxZipFileBytes+1))
	if err != nil {
		return "", "", 0, err
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) || size != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return "", "", 0, fmt.Errorf("Profile 包文件在读取期间变化：%s", relative)
	}
	current, err := fileops.FileIdentity(path)
	if err != nil || current != id {
		return "", "", 0, fmt.Errorf("Profile 包文件对象已变化：%s", relative)
	}
	return id, hex.EncodeToString(hash.Sum(nil)), size, nil
}

// 职责：核对一个已记录移动所指文件的对象与内容。使用：计划提交、终态判断、回滚。边界：旧证据无 ID 时只验证摘要，逆向移动仍需已有 ID。
func verifyEvidence(root, path string, move fileMove) error {
	id, hash, _, err := captureEvidence(root, path)
	if err != nil {
		return err
	}
	if hash != move.Hash || (move.ID != "" && id != move.ID) {
		return fmt.Errorf("Profile 文件对象或内容已变化：%s", path)
	}
	return nil
}

// 职责：生成持久化临时文件。使用：排他写入与原子清单替换。边界：不改变目标，失败和提交结束后由清理函数回收。
func stageWrite(target string, content []byte, mode os.FileMode) (string, func(), error) {
	file, err := os.CreateTemp(filepath.Dir(target), ".dsbox-write-*")
	if err != nil {
		return "", nil, err
	}
	name := file.Name()
	cleanup := func() { _ = os.Remove(name) }
	err = file.Chmod(mode)
	if err == nil {
		_, err = file.Write(content)
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return name, cleanup, nil
}

// 职责：持久写入一个原本空缺的备份或日志。使用：提交前记录证据。边界：最终发布使用排他移动。
func writeNew(path string, data []byte, mode os.FileMode) error {
	name, cleanup, err := stageWrite(path, data, mode)
	if err != nil {
		return err
	}
	defer cleanup()
	return fileops.MoveNew(name, path)
}
