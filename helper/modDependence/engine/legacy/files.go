package legacy

// 文件职责：从旧会话文件证据生成并应用可重复的回滚计划。
// 使用：数据库事务内完成所有文件预检后执行；边界：只写当前 BepInEx，保留备份、外部文件和用户改过的配置。

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/stage"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"DysonSphereBox/helper/modDependence/modownership"
	installed "DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// targetEvidence 职责：按顺序归并同一目标的写入证据；使用：预检当前落点；边界：原始版本必须能独立核验。
type targetEvidence struct {
	path    string
	before  string
	backup  string
	steps   []fileEvidence
	removed bool
	config  bool
}

// undoFile 职责：保存已验证的一次磁盘逆操作；使用：执行前再次检查；边界：不授权改变对象身份或覆盖出现的新文件。
type undoFile struct {
	path    string
	current string
	id      string
	before  string
	backup  string
}

// recoveryPlan 职责：把同一包的目标和物理操作绑定到当前根；使用：文件与登记恢复；边界：事务失败由旧清单继续提供重试证据。
type recoveryPlan struct {
	root    string
	targets map[string]*targetEvidence
	writes  []undoFile
}

// validHash 职责：核对 SHA-256 指纹格式；使用：文件、备份与冲突的旧证据；边界：空串由调用者按操作语义判定。
func validHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// checkedTarget 职责：核实写入目标与现有根及相对路径一致；使用：实际写入证据的预检和回滚；边界：拒绝不安全的目录链及目录对象。
func checkedTarget(root, target, recorded string) (string, error) {
	if !filepath.IsAbs(target) || filepath.Clean(target) != target {
		return "", fmt.Errorf("旧模组目标路径无效：%q", target)
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(relative) || relative == "." {
		return "", fmt.Errorf("旧模组目标不在当前游戏根：%s", target)
	}
	rel, err := modownership.Relative(root, target)
	if err != nil {
		return "", err
	}
	if recorded != "" && !paths.Equal(rel, recorded) && !paths.Equal("BepInEx/"+rel, recorded) {
		return "", fmt.Errorf("旧模组绝对路径与相对路径不符：%q", target)
	}
	return rel, nil
}

// checkPhysicalRoot 职责：确认当前根及父目录未通过链接指向另一处；使用：恢复写入前；边界：允许配置正确且尚未创建的 BepInEx 目录。
func checkPhysicalRoot(root string) error {
	if err := modownership.CheckRoot(root); err != nil {
		return err
	}
	parent := filepath.Dir(root)
	physical, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return err
	}
	if !paths.Equal(physical, parent) {
		return errors.New("游戏根经过链接，已保留旧版恢复证据")
	}
	return modownership.CheckGameNotRunning(root)
}

// versionPair 职责：识别同一 Thunderstore 包的版本替换；使用：旧文件恢复和继续升级；边界：仅接受完整且不同的同作者同名 key。
func versionPair(pair replacement) bool {
	if domain.Identity(pair.OldComponentKey) == "" || domain.Identity(pair.NewComponentKey) == "" || pair.OldComponentKey == pair.NewComponentKey {
		return false
	}
	old, next := strings.Split(pair.OldComponentKey, ":"), strings.Split(pair.NewComponentKey, ":")
	return strings.EqualFold(old[1], next[1]) && strings.EqualFold(old[2], next[2])
}

// sessionComponent 职责：限定旧记录只能操作本次关联的组件；使用：冲突和快照交叉校验；边界：空组件 key 不能授权恢复。
func sessionComponent(key string, m manifest, component string) bool {
	return component != "" && (component == key || slices.Contains(m.InstalledComponents, component) || slices.Contains(m.ReusedComponents, component) || slices.ContainsFunc(m.PlannedComponents, func(plan struct{ ComponentKey string }) bool { return plan.ComponentKey == component }))
}

// planRecovery 职责：预检一整个包的旧目标、备份和磁盘状态；使用：登记变更之前；边界：任何被占用、越界或无证明状态都不写。
func planRecovery(tx *gorm.DB, row installed.ModInstalledPackage, m manifest) (recoveryPlan, error) {
	plan := recoveryPlan{targets: map[string]*targetEvidence{}}
	if len(m.InstalledFiles)+len(m.UntrackedFiles)+len(m.RemovedVersionFiles) == 0 {
		return plan, nil
	}
	root, err := modownership.CurrentRoot()
	if err != nil {
		return plan, err
	}
	if err := checkPhysicalRoot(root); err != nil {
		return plan, err
	}
	plan.root = root
	seen := make([]*targetEvidence, 0, len(m.InstalledFiles)+len(m.UntrackedFiles)+len(m.RemovedVersionFiles))
	group := func(file fileEvidence, config bool) (*targetEvidence, error) {
		rel, err := checkedTarget(root, file.TargetPath, file.RelativePath)
		if err != nil {
			return nil, err
		}
		if modownership.IsConfig(rel) != config {
			return nil, fmt.Errorf("配置登记类型不符：%s", rel)
		}
		key := paths.NormalizeForCompare(file.TargetPath)
		if old := plan.targets[key]; old != nil {
			return old, nil
		}
		item := &targetEvidence{path: file.TargetPath, before: strings.ToLower(file.BeforeSHA256), backup: file.BackupPath, config: config}
		plan.targets[key] = item
		seen = append(seen, item)
		return item, nil
	}
	for _, file := range m.RemovedVersionFiles {
		item, err := group(file, false)
		if err != nil {
			return plan, err
		}
		if item.removed || !file.TargetExisted || !validHash(file.BeforeSHA256) || file.BackupPath == "" {
			return plan, fmt.Errorf("旧版本备份证据不完整：%s", file.TargetPath)
		}
		if err := checkRemovedVersion(tx, row, m, root, file); err != nil {
			return plan, err
		}
		item.removed = true
	}
	for _, files := range []struct {
		items  []fileEvidence
		config bool
	}{{m.InstalledFiles, false}, {m.UntrackedFiles, true}} {
		for _, file := range files.items {
			if file.PackageKey != row.PackageKey || !sessionComponent(row.PackageKey, m, file.ComponentKey) || !validHash(file.Sha256) {
				return plan, fmt.Errorf("旧写入归属或新文件摘要无效：%s", file.TargetPath)
			}
			if file.TargetExisted && file.BeforeSHA256 == "" && !files.config {
				for _, old := range file.PreviousRecords {
					if !validHash(old.Sha256) {
						continue
					}
					if file.BeforeSHA256 != "" && !strings.EqualFold(file.BeforeSHA256, old.Sha256) {
						return plan, fmt.Errorf("旧备份指纹不一致：%s", file.TargetPath)
					}
					file.BeforeSHA256 = old.Sha256
				}
			}
			if !files.config && (file.TargetExisted != (file.BackupPath != "") || (file.TargetExisted && !validHash(file.BeforeSHA256)) ||
				(!file.TargetExisted && file.BeforeSHA256 != "")) {
				return plan, fmt.Errorf("旧写入前的证据无效：%s", file.TargetPath)
			}
			item, err := group(file, files.config)
			if err != nil {
				return plan, err
			}
			if n := len(item.steps); n != 0 && !strings.EqualFold(file.BeforeSHA256, item.steps[n-1].Sha256) ||
				n == 0 && item.removed && file.TargetExisted {
				return plan, fmt.Errorf("同一目标的旧写入前后状态不连续：%s", file.TargetPath)
			}
			item.steps = append(item.steps, file)
		}
	}
	for index := len(seen) - 1; index >= 0; index-- {
		item := seen[index]
		change, err := preflightFile(item)
		if err != nil {
			return plan, err
		}
		if change.path != "" {
			plan.writes = append(plan.writes, change)
		}
	}
	return plan, nil
}

// checkRemovedVersion 职责：验证移出的旧文件仍有独立稳定登记；使用：恢复前；边界：不允许仅凭会话 JSON 向空目标发布文件。
func checkRemovedVersion(tx *gorm.DB, row installed.ModInstalledPackage, m manifest, root string, file fileEvidence) error {
	allowed := false
	for _, pair := range m.VersionReplacements {
		if pair.OldComponentKey == file.ComponentKey && versionPair(pair) && sessionComponent(row.PackageKey, m, pair.NewComponentKey) {
			allowed = true
			break
		}
	}
	if !allowed || file.PackageKey == "" {
		return fmt.Errorf("旧版本移除记录缺少组件替换关系：%s", file.TargetPath)
	}
	var rows []installed.ModInstalledFile
	if err := tx.Where("lower(target_path) IN ?", paths.ValuesForQuery(file.TargetPath)).Find(&rows).Error; err != nil {
		return err
	}
	found := false
	for _, registered := range rows {
		if _, err := checkedTarget(root, registered.TargetPath, registered.RelativePath); err != nil {
			return err
		}
		if registered.ComponentKey == file.ComponentKey && strings.EqualFold(registered.Sha256, file.BeforeSHA256) {
			found = found || registered.PackageKey == file.PackageKey
			continue
		}
		if registered.PackageKey == row.PackageKey && slices.ContainsFunc(m.InstalledFiles, func(current fileEvidence) bool {
			return paths.Equal(current.TargetPath, registered.TargetPath) && current.ComponentKey == registered.ComponentKey &&
				strings.EqualFold(current.Sha256, registered.Sha256)
		}) {
			continue
		}
		return fmt.Errorf("已移出文件的路径存在无关登记：%s", file.TargetPath)
	}
	if !found {
		return fmt.Errorf("旧版本文件缺少指纹一致的登记：%s", file.TargetPath)
	}
	return nil
}

// preflightFile 职责：区分无改动、已恢复和确实由旧会话写入的文件；使用：还原包前逐目标调用；边界：同内容且不同身份的外部对象不删除。
func preflightFile(item *targetEvidence) (undoFile, error) {
	var none undoFile
	current, err := modownership.Digest(item.path)
	if err != nil {
		return none, err
	}
	if strings.EqualFold(current, item.before) {
		return none, nil
	}
	if item.config && (item.before != "" || item.backup != "") {
		return none, nil
	}
	change := undoFile{path: item.path, current: current, before: item.before, backup: item.backup}
	if current != "" {
		id, err := fileops.FileIdentity(item.path)
		if err != nil {
			return none, err
		}
		verified := false
		for _, step := range slices.Backward(item.steps) {
			if strings.EqualFold(current, step.Sha256) && (step.WrittenID != "" && step.WrittenID == id ||
				step.PendingWrite && modownership.SamePublication(step.WrittenID, id)) {
				verified = true
				break
			}
		}
		if !verified {
			if item.config {
				return none, nil
			}
			return none, fmt.Errorf("旧写入对象或摘要不符，已保留现场：%s", item.path)
		}
		change.id = id
	} else if !item.removed {
		return none, fmt.Errorf("覆盖目标已缺失，无法验证旧会话写入：%s", item.path)
	}
	if item.before != "" {
		if err := checkBackup(item.backup, item.path, item.before); err != nil {
			return none, err
		}
	}
	return change, nil
}

// checkBackup 职责：核实旧备份位置、文件种类及原内容；使用：预检和临写前调用；边界：不从备份自身推导预期指纹。
func checkBackup(backup, target, want string) error {
	buffer, err := stage.Dir()
	if err != nil {
		return err
	}
	prefix, suffix, valid := strings.Cut(filepath.Base(backup), "-")
	timestamp, parseErr := strconv.ParseInt(prefix, 10, 64)
	if !filepath.IsAbs(backup) || filepath.Clean(backup) != backup || !paths.Equal(filepath.Dir(backup), filepath.Join(buffer, "rollback")) ||
		!valid || parseErr != nil || timestamp <= 0 || suffix != shared.SanitizePathSegment(filepath.Base(target), "file") {
		return fmt.Errorf("旧备份不属于受控回滚目录：%s", backup)
	}
	if err := modownership.CheckLibraryFile(filepath.Dir(filepath.Dir(buffer)), backup); err != nil {
		return err
	}
	if _, err := fileops.FileIdentity(backup); err != nil {
		return err
	}
	return modownership.CheckDigest(backup, want)
}

// applyRecovery 职责：执行已预检的逆操作；使用：登记变更在同事务排队后；边界：操作失败保留旧清单与备份，各文件可重复恢复。
func applyRecovery(plan recoveryPlan) error {
	for _, change := range plan.writes {
		if err := checkPhysicalRoot(plan.root); err != nil {
			return err
		}
		if _, err := checkedTarget(plan.root, change.path, ""); err != nil {
			return err
		}
		if change.id != "" {
			id, err := fileops.FileIdentity(change.path)
			if err != nil || id != change.id {
				return fmt.Errorf("旧文件恢复前对象发生变化：%s", change.path)
			}
		}
		if change.before == "" {
			if err := modownership.RemoveVerified(plan.root, change.path, change.current); err != nil {
				return err
			}
			continue
		}
		if err := checkBackup(change.backup, change.path, change.before); err != nil {
			return err
		}
		if err := modownership.Publish(context.Background(), plan.root, change.path, change.backup, change.current, change.before); err != nil {
			return err
		}
	}
	return nil
}
