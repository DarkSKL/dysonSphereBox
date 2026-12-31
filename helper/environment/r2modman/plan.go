package r2modman

// 文件职责：生成完整变更清单并重核用户确认范围。
// 使用：持有 Profile 排他锁后、执行任何移动前。
// 边界：只计划可确认文件，移除备份路径不包含共享配置。

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"time"

	"DysonSphereBox/helper/modDependence/fileops"
	"gopkg.in/yaml.v3"
)

// profileStateDir 职责：限定盒子状态的 Profile 内子目录。使用：日志及备份计划。边界：与 R2 的安装状态隔离。
const profileStateDir = "_state/dyson-sphere-box"

// backupPrefix 职责：限定可恢复的移除备份根。使用：计划及日志验证。边界：只包含盒子自身备份。
const backupPrefix = profileStateDir + "/backups/"

// journalRelativePath 职责：指定待执行事务日志。使用：变更和恢复。边界：同一 Profile 同时最多一份。
const journalRelativePath = profileStateDir + "/pending.json"

// fileMove 职责：保存单个排他移动及文件身份和内容。使用：执行、回滚及终态核对。边界：路径相对 Profile，旧日志可能没有对象 ID。
type fileMove struct {
	From string `json:"from"`
	To   string `json:"to"`
	Hash string `json:"hash"`
	ID   string `json:"id,omitempty"`
}

// changeJournal 职责：承载中断恢复的根身份、清单快照和移动证据。使用：提交前排他落盘。边界：旧日志缺少对象 ID 时不能推定对象仍是原文件。
type changeJournal struct {
	RootID   string     `json:"rootId,omitempty"`
	BeforeID string     `json:"beforeId,omitempty"`
	Before   []byte     `json:"before"`
	After    []byte     `json:"after"`
	Moves    []fileMove `json:"moves"`
}

// changePlan 职责：传递实施计划及本次备份目录。使用：计划到执行。边界：不包含任何外部可传入的绝对文件路径。
type changePlan struct {
	journal changeJournal
	backup  string
}

// 职责：解析当前作用范围、复核确认并收集全部源证据。使用：启用、禁用或移除。边界：变更为零时不写日志或清单。
func planProfileChange(doc *manifestDocument, name string, enabled, remove bool, confirmed []string) (*changePlan, error) {
	g := buildModGraph(doc.mods)
	target, ok := g.byName[modKey(name)]
	if !ok || target < 0 {
		return nil, fmt.Errorf("Profile 中未找到唯一模组：%s", name)
	}
	var indices []int
	switch {
	case remove:
		if err := g.removable(target); err != nil {
			return nil, err
		}
		indices = []int{target}
	case enabled:
		var err error
		indices, err = g.enable(target, func(mod Mod) error { return verifyEnabledPackage(doc.path, mod) })
		if err != nil {
			return nil, err
		}
	default:
		indices = g.disable(target)
		if err := confirmDisable(doc.mods, target, indices, confirmed); err != nil {
			return nil, err
		}
	}
	if len(indices) == 0 {
		return nil, nil
	}
	if !remove {
		if err := doc.checkEnabledAliases(indices); err != nil {
			return nil, err
		}
	}
	if err := checkRootIdentity(doc.path, doc.rootID); err != nil {
		return nil, err
	}
	backup := backupPrefix + strconv.FormatInt(time.Now().UnixNano(), 10)
	journal := changeJournal{RootID: doc.rootID, BeforeID: doc.id, Before: doc.raw}
	var total int64
	seen := make(map[string]bool)
	objects := make(map[string]bool)
	for _, index := range indices {
		mod := doc.mods[index]
		files, err := packageFiles(doc.path, mod)
		if err != nil {
			return nil, fmt.Errorf("%s：%w", mod.DisplayName, err)
		}
		for _, from := range files {
			if len(journal.Moves) >= fileops.MaxZipEntries {
				return nil, fmt.Errorf("Profile 操作涉及文件过多")
			}
			to := from + ".old"
			if enabled {
				to = withoutDisabledSuffix(from)
			}
			if remove {
				to = backup + "/" + from
			}
			if seen[modKey(from)] || seen[modKey(to)] || modKey(from) == modKey(to) {
				return nil, fmt.Errorf("Profile 操作路径冲突：%s", from)
			}
			seen[modKey(from)], seen[modKey(to)] = true, true
			dest, err := safeProfilePath(doc.path, to)
			if err != nil {
				return nil, err
			}
			if _, err := os.Lstat(dest); !os.IsNotExist(err) {
				return nil, fmt.Errorf("目标已存在或不可访问：%s", to)
			}
			id, hash, size, err := captureEvidence(doc.path, from)
			if err != nil {
				return nil, err
			}
			if objects[id] || size > fileops.MaxZipTotalBytes-total {
				return nil, fmt.Errorf("Profile 操作涉及同一文件对象的别名或累计大小超限：%s", from)
			}
			objects[id] = true
			total += size
			journal.Moves = append(journal.Moves, fileMove{From: from, To: to, ID: id, Hash: hash})
		}
		if !remove {
			doc.enabledNodes[index].Value = strconv.FormatBool(enabled)
		}
	}
	if remove {
		doc.removeRecord(target)
	}
	after, err := yaml.Marshal(&doc.node)
	if err != nil {
		return nil, err
	}
	if int64(len(after)) > maxManifestBytes {
		return nil, fmt.Errorf("变更后 mods.yml 大小超限")
	}
	journal.After = after
	return &changePlan{journal: journal, backup: filepath.ToSlash(backup)}, nil
}

// 职责：核实前端确认与新鲜依赖图中应修改的包完全一致。使用：禁用操作前。边界：单独禁用可省略确认，同名别写及过期范围均不能扩大授权。
func confirmDisable(mods []Mod, target int, indices []int, confirmed []string) error {
	if len(indices) == 0 || len(indices) == 1 && indices[0] == target && len(confirmed) == 0 {
		return nil
	}
	if len(confirmed) != len(indices) {
		return fmt.Errorf("请确认完整的联动禁用范围；依赖关系已变化时请先同步")
	}
	expected := make(map[string]bool, len(indices))
	for _, index := range indices {
		expected[mods[index].Name] = true
	}
	for _, name := range confirmed {
		if !expected[name] {
			return fmt.Errorf("联动禁用范围已变化，请先同步后重新确认")
		}
		delete(expected, name)
	}
	return nil
}
