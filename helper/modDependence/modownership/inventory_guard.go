package modownership

// 文件职责：复核安装清单与目录证据，处理当前和待处理的安装来源。使用：提交前与恢复流程复核。边界：沿用持锁快照，不跳过路径或文件归属校验。

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/artifactlayout"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// recheck 职责：用户确认后重读游戏根和两套数据库清单。使用：第一次移出旧文件之前调用。边界：等待期间来源或引用关系变化时必须重新确认。
func (p *Plan) recheck() error {
	if err := CheckRoot(p.Root); err != nil {
		return err
	}
	return p.recheckInventory(p.db, 0)
}

// recheckInventory 职责：确认规划前后的归属和备份一致。使用：业务事务开始前与事务内复核。边界：只跳过本轮的待恢复记录。
func (p *Plan) recheckInventory(db *gorm.DB, ownLog uint) error {
	v := p.Inventory
	next, err := loadInventory(db, v.Root, ownLog)
	if err != nil {
		return err
	}
	if v.localNamesLoaded {
		if err := next.loadNames(); err != nil {
			return err
		}
	}
	if !reflect.DeepEqual(v.localFiles, next.localFiles) || !reflect.DeepEqual(v.marketFiles, next.marketFiles) || !reflect.DeepEqual(v.refs, next.refs) ||
		!reflect.DeepEqual(v.localNames, next.localNames) || !reflect.DeepEqual(v.packageRoots, next.packageRoots) || !reflect.DeepEqual(v.Status, next.Status) {
		return fmt.Errorf("确认期间模组归属发生变化，请重新操作")
	}
	return p.recheckUntrackedReuse()
}

// localRelative 职责：验证同步目标、登记根和相对证据一致。使用：暂停、禁用及恢复。边界：兼容仅登记 plugins 根、相对路径省略一级目录的历史记录。
func (v *Inventory) localRelative(r em.EnvSyncedFile) (string, error) {
	rel, err := Relative(v.Root, r.TargetPath)
	if err != nil {
		return "", err
	}
	path := filepath.FromSlash(r.RelativePath)
	legacy := paths.Equal(r.TargetRootPath, filepath.Join(v.Root, "plugins"))
	if filepath.IsLocal(path) && path != "." && (legacy || paths.Equal(r.TargetRootPath, v.Root)) {
		if paths.Equal(filepath.Join(r.TargetRootPath, path), r.TargetPath) {
			return rel, nil
		}
		parts := strings.SplitN(rel, "/", 3)
		if legacy && len(parts) == 3 && strings.EqualFold(parts[0], "plugins") && paths.Equal(path, parts[2]) {
			return rel, nil
		}
	}
	return "", fmt.Errorf("同步记录与当前游戏根或目标不一致：%s", r.TargetPath)
}

// MarketRelative 职责：交叉核验安装清单的绝对与相对目标。使用：安装更新、卸载与备份。边界：只兼容以游戏根或 BepInEx 为基准的记录。
func MarketRelative(root string, r im.ModInstalledFile) (string, error) {
	rel, err := Relative(root, r.TargetPath)
	if err != nil {
		return "", err
	}
	path := filepath.FromSlash(r.RelativePath)
	if !filepath.IsLocal(path) || (!paths.Equal(path, rel) && !paths.Equal(path, filepath.Join("BepInEx", rel))) {
		return "", fmt.Errorf("安装清单目标与当前游戏根不一致：%s", r.TargetPath)
	}
	return rel, nil
}

// GuardRemote 职责：阻止暂停的组件被重装、复用或升级。使用：同版本跳过前以及各个依赖解析完成后调用。边界：不移除其它游戏的旧记录。
func (v *Inventory) GuardRemote(key string) error {
	return v.guardRemote(key, false)
}

// OldGameTarget 职责：仅按绝对路径识别旧游戏目录的记录。使用：显式卸载或禁用时只释放登记。
// 边界：不读取旧盘，空路径和相对路径仍交给正常路径校验拒绝。
func (v *Inventory) OldGameTarget(path string) bool {
	return filepath.IsAbs(path) && !fileops.IsSubPath(v.Root, path)
}

// guardRemote 职责：按操作意图核对来源和安装根。使用：安装严格核对，卸载允许移交或释放旧根登记。
// 边界：暂停的市场版本始终拦截，卸载时由最后一个引用负责核对备份恢复目录。
func (v *Inventory) guardRemote(key string, uninstall bool) error {
	if err := v.guardPendingRemote(key); err != nil {
		return err
	}
	for _, j := range v.journals {
		if j.Active == local && (sameMarketIdentity(j.PackageKey, key) || sameMarketIdentity(j.ComponentKey, key)) {
			if !paths.Equal(j.Root, v.Root) {
				return fmt.Errorf("该市场模组已备份，请切回原游戏目录并先禁用本机版本")
			}
			return fmt.Errorf("该市场模组已备份，当前使用本机资源，请先禁用本机版本")
		}
		if !uninstall && j.Active == remote && sameMarketIdentity(j.ComponentKey, key) && !paths.Equal(j.Root, v.Root) {
			return fmt.Errorf("来源备份属于其他游戏目录，请切回原目录")
		}
	}
	if !uninstall {
		// 收集与根包及其组件共享引用的安装入口，只遍历一次引用图。
		packages := make(map[string]bool)
		for component, owners := range v.refs {
			if !owners[key] && !sameMarketIdentity(component, key) {
				continue
			}
			for owner := range owners {
				packages[owner] = true
			}
		}
		for pkg, receipt := range v.packageRoots {
			if !packages[pkg] && !sameMarketIdentity(pkg, key) {
				continue
			}
			if receipt.err != nil {
				return fmt.Errorf("模组 %s 的安装根证据无效，请先核对该包的安装清单：%w", pkg, receipt.err)
			}
			if receipt.root != "" && !paths.Equal(receipt.root, v.Root) {
				return fmt.Errorf("安装记录属于其他游戏目录，请切回原目录或先卸载旧登记：%s", receipt.root)
			}
		}
	}
	for component, rows := range v.marketFiles {
		for _, r := range rows {
			if r.PackageKey == key || sameMarketIdentity(component, key) || v.refs[component][key] {
				if v.OldGameTarget(r.TargetPath) {
					if uninstall {
						continue
					}
					return fmt.Errorf("安装记录属于其他游戏目录，请切回原目录或先卸载对应模组以清理旧游戏目录记录：%s", r.TargetPath)
				}
				if _, err := MarketRelative(v.Root, r); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// GuardLocal 职责：阻止旧来源在暂停期间被改动。使用：本机启停、删除、修复和市场更新。边界：不允许跨根使用备份。
func (v *Inventory) GuardLocal(id string) error {
	if err := v.guardPendingLocal(id); err != nil {
		return err
	}
	for _, j := range v.journals {
		if j.LocalID != id {
			continue
		}
		if !paths.Equal(j.Root, v.Root) {
			return fmt.Errorf("来源备份属于其他游戏目录，请切回原目录：%s", filepath.Dir(j.Root))
		}
		if j.Active == remote {
			return fmt.Errorf("该本机模组已备份，请先卸载当前使用的 %s 以恢复本机版本", reuseName(j.PackageKey))
		}
	}
	return nil
}

// guardPendingLocal 职责：在跨根操作前核对未完成记录的本机归属；使用：库项写入及备份规划；边界：已有登记覆盖同一物理目标时也要拦截。
func (v *Inventory) guardPendingLocal(id string) error {
	return v.checkPendingLocal(id, v.localFiles[id])
}

// checkPendingLocal 职责：逐条比较未完成日志的本机证据；使用：提前保护与计划复核；边界：目录范围未知时无法排除交叉。
func (s Status) checkPendingLocal(id string, rows []em.EnvSyncedFile) error {
	for _, j := range s.unfinished {
		if j.Root == "" || !validJournalOwners(j) || j.matchesLocal(id) {
			return j.blocked()
		}
		for _, r := range rows {
			target := r.TargetPath
			if j.Mirror != nil {
				target = r.SourcePath
			}
			if !filepath.IsAbs(target) || j.ownsPath(target) {
				return j.blocked()
			}
		}
	}
	return nil
}

// guardPendingRemote 职责：保护其它根的未完成市场归属；使用：安装、退役、卸载和本机接管；边界：按包、组件、引用和已登记目标查交叉。
func (v *Inventory) guardPendingRemote(key string) error {
	for _, j := range v.unfinished {
		if !validJournalOwners(j) || j.matchesPackage(key) {
			return j.blocked()
		}
		for component, rows := range v.marketFiles {
			for _, r := range rows {
				if (r.PackageKey == key || sameMarketIdentity(component, key) || v.refs[component][key]) && j.ownsPath(r.TargetPath) {
					return j.blocked()
				}
			}
		}
	}
	return nil
}

// hasCurrentRoot 职责：仅把当前游戏根内的文件用于身份匹配。使用：避免异地同名包触发切换。边界：实际写入另行严格验证。
func (v *Inventory) hasCurrentRoot(path string) bool {
	return filepath.IsAbs(path) && fileops.IsSubPath(v.Root, path)
}

// marketComponent 职责：取得文件实际所属组件。使用：归属核验和共享引用。边界：仅旧记录缺组件 key 时回退至主包 key。
func marketComponent(file im.ModInstalledFile) string {
	if file.ComponentKey != "" {
		return file.ComponentKey
	}
	return file.PackageKey
}

// ownershipDataRoot 职责：统一定位归属日志与备份库。使用：规划和恢复共用。边界：沿用可执行文件目录，不创建或改动文件。
func ownershipDataRoot() (string, error) { return (environment.Resolver{}).AppDataRoot() }

// localIdentity 职责：保留本机清单可证明的名称字段。使用：与市场组件比较。边界：只有目录证据时禁止拆分含多段连字符的身份。
type localIdentity struct {
	author, name, dir string
	// libraryPath 标识可在资源页区分的具体副本，身份比较只使用独立字段。
	libraryPath string
}

// identifyResource 职责：提取本机源实际声明的名称和作者。使用：跨目录来源检测。边界：整合包元数据不用于单组件匹配。
func identifyResource(m environment.ModResource) localIdentity {
	result := localIdentity{dir: resourceIdentity(m), libraryPath: m.LibraryPath}
	if m.ModPackage == nil || !m.ModPackage.IsMultiMod {
		result.author, _ = m.Manifest["author"].(string)
		result.name, _ = m.Manifest["name"].(string)
		result.author = strings.TrimSpace(result.author)
		result.name = strings.TrimSpace(result.name)
	}
	return result
}

// sameManifest 职责：确认两个库项声明相同的作者和组件。使用：防止本机同一模组并存。边界：不从目录或单独的短名推断身份。
func (l localIdentity) sameManifest(other localIdentity) bool {
	return l.author != "" && l.name != "" && strings.EqualFold(l.author, other.author) && strings.EqualFold(l.name, other.name)
}

// hasLocalTargetsHere 职责：判断库项是否仍登记当前游戏的受管文件。使用：确认启用副本。边界：不把其他游戏、配置或无效坐标视为启用证据。
func (v *Inventory) hasLocalTargetsHere(id string) bool {
	for _, row := range v.localFiles[id] {
		if rel, err := relativePath(v.Root, row.TargetPath); err == nil && !IsConfig(rel) {
			return true
		}
	}
	return false
}

// matches 职责：将市场作者和包名与本机证据逐段对比。使用：同一模组写在不同目录时识别旧来源。边界：仅目录回退时拒绝有歧义的拼接。
func (l localIdentity) matches(key string) bool {
	owner, name, ok := artifactlayout.SplitThunderstoreKey(key)
	if !ok || domain.Identity(key) == "" {
		return false
	}
	if l.author != "" && !strings.EqualFold(l.author, owner) || l.name != "" && !strings.EqualFold(l.name, name) {
		return false
	}
	if l.author != "" && l.name != "" {
		return true
	}
	if l.author == "" && l.name == "" && (strings.Contains(owner, "-") || strings.Contains(name, "-")) {
		return false
	}
	return strings.EqualFold(l.dir, owner+"-"+name)
}

// sameMarketRecord 职责：核对准备退出的文件仍有原始归属证据。使用：版本退役和卸载。边界：要求原数据库主键、归属、路径及摘要对应。
func sameMarketRecord(a, b im.ModInstalledFile) bool {
	return a.ID == b.ID && a.PackageKey == b.PackageKey && a.ComponentKey == b.ComponentKey &&
		paths.Equal(a.TargetPath, b.TargetPath) && paths.Equal(a.RelativePath, b.RelativePath) && strings.EqualFold(a.Sha256, b.Sha256)
}
