package r2modman

// 文件职责：判断 Profile 事务是否已提交，并在确有所有权证据时逆序恢复。
// 使用：选中 Profile 同步与下一次写入前，恢复期间持有盒子锁。
// 边界：外部清单与事务两端不一致时保留现场，不根据文件移动日志猜测改写意图。

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
	"gopkg.in/yaml.v3"
)

// Recover 职责：回收选中 Profile 的可验证中断事务。使用：显式同步和实际修改前。边界：没有日志时完全只读，锁被占用时不接管。
func Recover(path string) error {
	root, err := ValidateProfile(path)
	if err != nil {
		return err
	}
	journal, err := safeProfilePath(root, journalRelativePath)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(journal); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	unlock, err := acquireProfileLock(root)
	if err != nil {
		return err
	}
	defer unlock()
	return recoverLocked(root)
}

// 职责：核对清单、日志和文件终态后恢复或清理。使用：持锁入口。边界：任何冲突保留证据，已提交也必须核验每个文件。
func recoverLocked(root string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("Profile %s 恢复中止（日志 %s）：%w。请关闭游戏和 r2modman，先完整备份此 Profile。若仍无法核对，请用操作前的完整备份或导出在 r2modman 中恢复为独立 Profile，再在盒子中手动定位并同步",
				root, filepath.Join(root, filepath.FromSlash(journalRelativePath)), err)
		}
	}()
	path, err := safeProfilePath(root, journalRelativePath)
	if err != nil {
		return err
	}
	id, err := fileops.FileIdentity(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	data, err := readProfileFile(root, journalRelativePath, maxJournalBytes)
	if err != nil {
		return err
	}
	var journal changeJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		return fmt.Errorf("盒子 Profile 恢复日志损坏：%w", err)
	}
	if err := checkRootIdentity(root, journal.RootID); err != nil {
		return err
	}
	current, err := readProfileFile(root, "mods.yml", maxManifestBytes)
	if err != nil {
		return err
	}
	var committed bool
	switch {
	case bytes.Equal(current, journal.After):
		committed = true
	case bytes.Equal(current, journal.Before):
		if err := checkManifestSnapshot(root, journal.Before, journal.BeforeID); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%s 与操作前后快照均不一致，请先核对清单的外部改动", filepath.Join(root, "mods.yml"))
	}
	legacy, err := legacyJournal(journal)
	if err != nil {
		return err
	}
	moves, err := inspectMoveStates(root, journal, committed)
	if err != nil {
		return err
	}
	if legacy {
		data, id, err = sealLegacyJournal(root, path, id, data, &journal, moves, committed)
		if err != nil {
			return err
		}
	}
	if !committed {
		for i := len(moves) - 1; i >= 0; i-- {
			if err := checkRootIdentity(root, journal.RootID); err != nil {
				return err
			}
			if err := checkManifestSnapshot(root, journal.Before, journal.BeforeID); err != nil {
				return err
			}
			move := journal.Moves[moves[i]]
			if err := moveFile(root, move, move.To, move.From); err != nil {
				return fmt.Errorf("将 %s 恢复至 %s 失败，请检查文件占用和目标目录：%w", move.To, move.From, err)
			}
		}
		if len(moves) > 0 {
			if remaining, err := inspectMoveStates(root, journal, false); err != nil {
				return err
			} else if len(remaining) != 0 {
				return fmt.Errorf("Profile 回滚后文件状态已变更，保留恢复日志")
			}
		}
	}
	manifestID := journal.BeforeID
	if committed {
		manifestID = ""
	}
	if err := checkManifestSnapshot(root, current, manifestID); err != nil {
		return err
	}
	if err := checkRootIdentity(root, journal.RootID); err != nil {
		return err
	}
	if err := checkRecoverySnapshot(root, journalRelativePath, id, data, maxJournalBytes); err != nil {
		return err
	}
	return os.Remove(path)
}

// 职责：区分真正的旧格式与缺失部分证据的现行日志。使用：恢复预检。边界：日志只要已有任一新身份，就必须具备完整身份。
func legacyJournal(journal changeJournal) (bool, error) {
	legacy := journal.RootID == "" && journal.BeforeID == ""
	if !legacy && (journal.RootID == "" || journal.BeforeID == "") {
		return false, fmt.Errorf("恢复日志的 Profile 根或清单对象身份不完整")
	}
	for _, move := range journal.Moves {
		if (move.ID == "") != legacy {
			return false, fmt.Errorf("恢复日志的对象身份不完整：%s -> %s", move.From, move.To)
		}
	}
	return legacy, nil
}

// 职责：复核恢复用文件的内容和对象身份。使用：旧版独立备份及日志改写或清理前。边界：无法确认同一对象时保留现场。
func checkRecoverySnapshot(root, relative, id string, want []byte, limit int64) error {
	path, err := safeProfilePath(root, relative)
	if err != nil {
		return err
	}
	data, err := readProfileFile(root, relative, limit)
	if err != nil {
		return err
	}
	actual, err := fileops.FileIdentity(path)
	if err != nil {
		return err
	}
	if actual != id || !bytes.Equal(data, want) {
		return fmt.Errorf("内容或文件对象已经变化：%s", path)
	}
	return nil
}

// 职责：在任何恢复移动之前验证全部文件证据。使用：执行提交及中断处理。边界：提交后必须全部位于目标，提交前可混合，但每个移动只能存在一端。
func inspectMoveStates(root string, journal changeJournal, committed bool) ([]int, error) {
	if err := validateJournal(root, journal, !committed); err != nil {
		return nil, err
	}
	var moved []int
	for i, move := range journal.Moves {
		from, err := safeProfilePath(root, move.From)
		if err != nil {
			return nil, err
		}
		to, err := safeProfilePath(root, move.To)
		if err != nil {
			return nil, err
		}
		_, sourceErr := os.Lstat(from)
		_, targetErr := os.Lstat(to)
		switch {
		case os.IsNotExist(sourceErr) && targetErr == nil:
			if err := verifyEvidence(root, move.To, move); err != nil {
				return nil, fmt.Errorf("核对待恢复目标 %s：%w", to, err)
			}
			moved = append(moved, i)
		case !committed && sourceErr == nil && os.IsNotExist(targetErr):
			if err := verifyEvidence(root, move.From, move); err != nil {
				return nil, err
			}
		default:
			return nil, explainMoveState(from, to, sourceErr, targetErr, committed)
		}
	}
	return moved, nil
}

// 职责：为不能继续的移动说明双方位置和解决方式。使用：恢复和提交前核验。边界：不替玩家判定哪个冲突文件可以移开。
func explainMoveState(from, to string, sourceErr, targetErr error, committed bool) error {
	switch {
	case sourceErr != nil && !os.IsNotExist(sourceErr):
		return fmt.Errorf("无法访问原位置 %s，请解除占用或检查目录权限：%w", from, sourceErr)
	case targetErr != nil && !os.IsNotExist(targetErr):
		return fmt.Errorf("无法访问移动目标 %s，请解除占用或检查目录权限：%w", to, targetErr)
	case sourceErr == nil && targetErr == nil:
		return fmt.Errorf("原位置和移动目标都已有文件：%s 与 %s。请先备份两份，核实后只移开外部新增的文件再同步", from, to)
	case committed && sourceErr == nil:
		return fmt.Errorf("清单已提交，但文件仍在原位置 %s，预期目标 %s 缺失。请先从已核验的 Profile 备份恢复一致的清单与文件", from, to)
	default:
		return fmt.Errorf("原位置 %s 和移动目标 %s 均缺文件，请核对备份或在 r2modman 中从原 Profile 导出重建", from, to)
	}
}

// 职责：核对日志的 diff、路径边界和唯一性。使用：实际写入或恢复前。边界：无效清单只允许有完整身份的未提交移除回滚。
func validateJournal(root string, journal changeJournal, rollback bool) error {
	if len(journal.Moves) == 0 || len(journal.Moves) > fileops.MaxZipEntries || bytes.Equal(journal.Before, journal.After) {
		return fmt.Errorf("Profile 恢复日志缺少有效变更证据")
	}
	before, err := decodeManifest(root, journal.Before)
	if err != nil {
		return err
	}
	after, decodeErr := decodeManifest(root, journal.After)
	var changes map[string]manifestChange
	if decodeErr == nil {
		changes, err = manifestChanges(before.mods, after.mods)
	} else if rollback && journal.RootID != "" && journal.BeforeID != "" {
		changes = invalidRemovalChanges(before, journal)
		if changes == nil {
			return decodeErr
		}
	} else {
		return decodeErr
	}
	if err != nil {
		return err
	}
	paths := make(map[string]bool)
	objects := make(map[string]bool)
	covered := make(map[string]bool)
	backupID := ""
	for _, move := range journal.Moves {
		if err := validateRelativePath(move.From); err != nil {
			return err
		}
		if err := validateRelativePath(move.To); err != nil {
			return err
		}
		parts := strings.Split(move.From, "/")
		if len(parts) < 4 || parts[0] != "BepInEx" || !managedKind(parts[1]) {
			return fmt.Errorf("Profile 恢复日志含非法源路径")
		}
		change, ok := changes[parts[2]]
		if !ok {
			return fmt.Errorf("Profile 恢复日志涉及清单变更外的文件")
		}
		if !covered[parts[2]] {
			if err := checkPackageProtection(root, parts[2]); err != nil {
				return err
			}
			covered[parts[2]] = true
		}
		if len(move.Hash) != 64 {
			return fmt.Errorf("Profile 恢复日志含无效摘要")
		}
		if _, err := hex.DecodeString(move.Hash); err != nil {
			return fmt.Errorf("Profile 恢复日志含无效摘要")
		}
		from, to := modKey(move.From), modKey(move.To)
		if from == to || paths[from] || paths[to] || move.ID != "" && objects[move.ID] {
			return fmt.Errorf("Profile 恢复日志含重复路径或对象")
		}
		paths[from], paths[to] = true, true
		if move.ID != "" {
			objects[move.ID] = true
		}
		old := isDisabledFile(move.From)
		if old == change.before.Enabled {
			return fmt.Errorf("Profile 恢复日志源文件后缀不符：%s", move.From)
		}
		switch {
		case change.remove:
			rest, ok := strings.CutPrefix(move.To, backupPrefix)
			id, relative, split := strings.Cut(rest, "/")
			if _, err := strconv.ParseUint(id, 10, 64); !ok || !split || err != nil || relative != move.From || backupID != "" && backupID != id {
				return fmt.Errorf("Profile 恢复日志移除目录无效：%s", move.To)
			}
			backupID = id
		case change.before.Enabled:
			if move.To != move.From+".old" {
				return fmt.Errorf("Profile 禁用目标路径不符：%s", move.To)
			}
		default:
			if !old || move.To != withoutDisabledSuffix(move.From) {
				return fmt.Errorf("Profile 启用目标路径不符：%s", move.To)
			}
		}
	}
	if len(covered) != len(changes) {
		return fmt.Errorf("Profile 恢复日志缺少部分模组的文件证据")
	}
	return nil
}

// 职责：从原始清单重建曾落盘但无法解析的移除候选。使用：回滚旧计划。边界：只能认领移除后字节完全一致的一条记录，后续仍校验每个原始对象。
func invalidRemovalChanges(before *manifestDocument, journal changeJournal) map[string]manifestChange {
	move := journal.Moves[0]
	parts := strings.SplitN(move.From, "/", 4)
	if len(parts) != 4 || !strings.HasPrefix(move.To, backupPrefix) {
		return nil
	}
	for index, mod := range before.mods {
		if mod.Name != parts[2] {
			continue
		}
		before.removeRecord(index)
		expected, err := yaml.Marshal(&before.node)
		if err == nil && bytes.Equal(expected, journal.After) {
			return map[string]manifestChange{mod.Name: {before: mod, remove: true}}
		}
		break
	}
	return nil
}

// manifestChange 职责：记录清单中某包的启停变化或移除。使用：关联文件证据。边界：内容来自变更前的 Profile。
type manifestChange struct {
	before Mod
	remove bool
}

// 职责：从前后快照提取允许的清单变更。使用：恢复日志核验。边界：只允许原顺序中的单包移除，或其他属性完全一致的同方向启停。
func manifestChanges(before, after []Mod) (map[string]manifestChange, error) {
	changes := make(map[string]manifestChange)
	removed := len(before) - len(after)
	if removed < 0 || removed > 1 {
		return nil, fmt.Errorf("Profile 恢复日志改变了无关清单记录")
	}
	position := 0
	var direction *bool
	for _, original := range before {
		if (position == len(after) || original.Name != after[position].Name) && removed == 1 && len(changes) == 0 {
			changes[original.Name] = manifestChange{before: original, remove: true}
			continue
		}
		if position >= len(after) {
			return nil, fmt.Errorf("Profile 恢复日志缺少清单记录")
		}
		candidate := after[position]
		position++
		if original.Enabled != candidate.Enabled {
			if removed != 0 || direction != nil && *direction != candidate.Enabled {
				return nil, fmt.Errorf("Profile 恢复日志混合了不同的修改方向")
			}
			state := candidate.Enabled
			direction = &state
			changes[original.Name] = manifestChange{before: original}
			candidate.Enabled = original.Enabled
		}
		if !reflect.DeepEqual(original, candidate) {
			return nil, fmt.Errorf("Profile 恢复日志改变了无关模组字段")
		}
	}
	if position != len(after) || len(changes) == 0 {
		return nil, fmt.Errorf("Profile 恢复日志没有可验证的清单变更")
	}
	return changes, nil
}
