package r2modman

// 文件职责：核验旧版 Profile 待处理日志和独立备份，为可信现场补记本机对象身份。
// 使用：持有 Profile 锁、完成日志路径及摘要初检后，用于跨版本恢复。
// 边界：对象身份只固定已被旧证据证明的现场，不以新身份替代旧归属。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/fileops"
	"gopkg.in/yaml.v3"
)

// 职责：核对旧版三字段日志并补记可重启核验的身份。使用：已核对前后清单和文件基本状态的持锁恢复。
// 边界：回滚前原子更新待处理日志；已提交或未移动的旧日志只需完成现场核验。
func sealLegacyJournal(root, path, journalID string, data []byte, journal *changeJournal, moved []int, committed bool) ([]byte, string, error) {
	if err := verifyLegacyAfter(root, *journal); err != nil {
		return nil, "", err
	}
	for i, index := range moved {
		if index != i {
			return nil, "", fmt.Errorf("旧版移动顺序与日志不一致：%s", journal.Moves[index].To)
		}
	}
	rootID, err := fileops.FileIdentity(root)
	if err != nil {
		return nil, "", err
	}
	manifest, err := readManifest(root)
	if err != nil {
		return nil, "", err
	}
	wantManifest := journal.Before
	if committed {
		wantManifest = journal.After
	}
	if !bytes.Equal(manifest.raw, wantManifest) {
		return nil, "", fmt.Errorf("恢复期间 %s 改变，请关闭占用清单的程序", filepath.Join(root, "mods.yml"))
	}
	pending, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	backup, backupID, err := locateLegacyBackup(root, journalID, manifest.id, pending.ModTime(), *journal)
	if err != nil {
		return nil, "", err
	}
	if err := captureLegacyMoves(root, backup, journal, moved, pending.ModTime(), map[string]bool{backupID: true, manifest.id: true, journalID: true}); err != nil {
		return nil, "", err
	}
	journal.RootID = rootID
	if !committed {
		journal.BeforeID = manifest.id
	}
	if err := checkRootIdentity(root, rootID); err != nil {
		return nil, "", err
	}
	if err := checkManifestSnapshot(root, wantManifest, manifest.id); err != nil {
		return nil, "", err
	}
	if err := checkRecoverySnapshot(root, backup+"/mods.yml", backupID, journal.Before, maxManifestBytes); err != nil {
		return nil, "", fmt.Errorf("旧版独立备份已变化：%w", err)
	}
	if committed || len(moved) == 0 {
		return data, journalID, nil
	}
	return persistLegacyIdentities(root, path, journalID, data, *journal)
}

// 职责：按旧版 YAML 写入行为重建预期提交清单。使用：绑定旧日志的两份快照。边界：只允许原有启停节点变化或单包删除，未知字段仍须逐字节匹配。
func verifyLegacyAfter(root string, journal changeJournal) error {
	before, err := decodeManifest(root, journal.Before)
	if err != nil {
		return err
	}
	after, err := decodeManifest(root, journal.After)
	if err != nil {
		return err
	}
	changes, err := manifestChanges(before.mods, after.mods)
	if err != nil {
		return err
	}
	for index, mod := range before.mods {
		change, ok := changes[mod.Name]
		if !ok {
			continue
		}
		if change.remove {
			before.removeRecord(index)
			break
		}
		node := before.enabledNodes[index]
		node.SetString(strconv.FormatBool(!mod.Enabled))
		node.Tag = "!!bool"
	}
	expected, err := yaml.Marshal(&before.node)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, journal.After) {
		return fmt.Errorf("旧日志中的操作后 mods.yml 与按旧版规则重建的结果不符")
	}
	return nil
}

// 职责：定位旧版独立清单备份并验证其身份与内容。使用：吸收任何旧对象身份之前。
// 边界：移除使用其移动记录绑定的目录；启停只核对最新数字备份，旧的同内容备份不能替代最新记录。
func locateLegacyBackup(root, journalID, manifestID string, pendingTime time.Time, journal changeJournal) (string, string, error) {
	first := journal.Moves[0]
	directory := strings.TrimSuffix(backupPrefix, "/")
	if relative, removing := strings.CutPrefix(first.To, backupPrefix); removing {
		token, _, _ := strings.Cut(relative, "/")
		directory += "/" + token
	} else {
		latest, err := latestLegacyBackup(root, directory)
		if err != nil {
			return "", "", err
		}
		directory += "/" + latest
	}
	relative := directory + "/mods.yml"
	path, err := safeProfilePath(root, relative)
	if err != nil {
		return "", "", err
	}
	id, err := fileops.FileIdentity(path)
	if err != nil {
		return "", "", fmt.Errorf("旧版独立清单备份不可用：%s：%w", path, err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", "", err
	}
	if id == manifestID || id == journalID || info.ModTime().After(pendingTime) {
		return "", "", fmt.Errorf("备份不是在待处理日志之前独立写入的清单：%s", path)
	}
	if err := checkRecoverySnapshot(root, relative, id, journal.Before, maxManifestBytes); err != nil {
		return "", "", fmt.Errorf("独立备份与旧版操作前清单不一致：%w", err)
	}
	return directory, id, nil
}

// 职责：读取旧版按 UnixNano 编号的最新备份。使用：未记录备份编号的启停日志。边界：不猜测非标准条目或枚举过大的目录。
func latestLegacyBackup(root, relative string) (string, error) {
	path, err := safeProfilePath(root, relative)
	if err != nil {
		return "", err
	}
	if err := validateObjectType(path, true); err != nil {
		return "", fmt.Errorf("旧版启停缺少可核验的独立备份目录：%s：%w", path, err)
	}
	dir, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(fileops.MaxZipEntries + 1)
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("读取旧版独立备份：%s：%w", path, err)
	}
	if len(entries) > fileops.MaxZipEntries {
		return "", fmt.Errorf("旧版备份目录条目过多：%s", path)
	}
	var latest int64
	for _, entry := range entries {
		value, err := strconv.ParseInt(entry.Name(), 10, 64)
		if err == nil && value > latest && strconv.FormatInt(value, 10) == entry.Name() {
			latest = value
		}
	}
	if latest == 0 {
		return "", fmt.Errorf("旧版启停缺少数字编号的独立备份：%s", path)
	}
	return strconv.FormatInt(latest, 10), nil
}

// 职责：清点整包和独立备份，再固定逐文件身份。使用：旧日志升级。边界：任何日志外文件、缺失对象、重复身份或摘要不符都中止。
func captureLegacyMoves(root, backup string, journal *changeJournal, moved []int, pendingTime time.Time, objects map[string]bool) error {
	directories := []string{backup}
	packages := make(map[string]bool)
	expected := map[string]bool{modKey(backup + "/mods.yml"): true}
	positions := make([]string, len(journal.Moves))
	for i, move := range journal.Moves {
		pkg := strings.SplitN(move.From, "/", 4)[2]
		if !packages[pkg] {
			packages[pkg] = true
			directories = append(directories, packageDirectories(pkg)...)
		}
		active := move.From
		if i < len(moved) {
			active = move.To
		}
		positions[i] = active
		expected[modKey(active)] = true
	}
	// 旧版为每个变更包记录全部 SUBDIR 文件；未登记的新文件说明现场已不再是旧日志的操作范围。
	if err := walkProfileFiles(root, directories, func(relative string) error {
		key := modKey(relative)
		if !expected[key] {
			return fmt.Errorf("发现不在旧日志中的文件：%s", filepath.Join(root, filepath.FromSlash(relative)))
		}
		delete(expected, key)
		return nil
	}); err != nil {
		return err
	}
	var total int64
	for i, relative := range positions {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if expected[modKey(relative)] {
			return fmt.Errorf("缺少旧日志登记的文件：%s", path)
		}
		// 旧版只重命名现有文件。日志之后产生的写入即使字节相同，也不能再被认作原位对象。
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.ModTime().After(pendingTime) {
			return fmt.Errorf("文件最后写入时间晚于旧版待处理日志：%s", path)
		}
		id, hash, size, err := captureEvidence(root, relative)
		if err != nil {
			return fmt.Errorf("核验旧日志文件 %s：%w", path, err)
		}
		if hash != journal.Moves[i].Hash || objects[id] || size > fileops.MaxZipTotalBytes-total {
			return fmt.Errorf("旧日志文件摘要不符、文件对象重复或累计大小超限：%s", path)
		}
		total += size
		objects[id] = true
		journal.Moves[i].ID = id
	}
	return nil
}

// 职责：在第一项逆向移动前持久化已核验的对象身份。使用：仅有未提交且已移动的旧日志。
// 边界：持锁核对原日志、根和清单；下次重启以已持久身份复核，不能重新采纳同摘要的替代对象。
func persistLegacyIdentities(root, path, journalID string, data []byte, journal changeJournal) ([]byte, string, error) {
	content, err := json.Marshal(journal)
	if err != nil {
		return nil, "", err
	}
	if int64(len(content)) > maxJournalBytes {
		return nil, "", fmt.Errorf("补录后的恢复日志超限：%s", path)
	}
	temp, cleanup, err := stageWrite(path, content, 0o600)
	if err != nil {
		return nil, "", err
	}
	defer cleanup()
	id, err := fileops.FileIdentity(temp)
	if err != nil {
		return nil, "", err
	}
	if err := checkRootIdentity(root, journal.RootID); err != nil {
		return nil, "", err
	}
	if err := checkManifestSnapshot(root, journal.Before, journal.BeforeID); err != nil {
		return nil, "", err
	}
	if err := checkRecoverySnapshot(root, journalRelativePath, journalID, data, maxJournalBytes); err != nil {
		return nil, "", err
	}
	if err := os.Rename(temp, path); err != nil {
		return nil, "", fmt.Errorf("保存旧日志补录的身份：%w", err)
	}
	if err := checkRecoverySnapshot(root, journalRelativePath, id, content, maxJournalBytes); err != nil {
		return nil, "", err
	}
	return content, id, nil
}
