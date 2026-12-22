package modownership

// 文件职责：归并环境同步清单、安装器文件和组件引用，区分当前与暂停的来源。
// 使用：两个入口持锁读取一次，确认后重新读取，提交前核验真实目标。
// 边界：不从文件名推断所有权，不修改两套清单，跨目录目标仅在显式退出时可释放登记。

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/artifactlayout"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// Status 职责：提供来源切换的只读视图。使用：列表标记、对账和写入保护。边界：不能用列表缓存授权写入。
type Status struct{ journals []*journal }

// ReadStatus 职责：加载尚未完成或仍需保留的备份。使用：不依赖游戏正在运行。边界：数据库不可用时仅列表可用。
func ReadStatus(db *gorm.DB) (Status, error) {
	if db == nil {
		return Status{}, nil
	}
	js, err := readJournals(db, preparing, pending, held)
	return Status{journals: js}, err
}

// LocalState 职责：标记本机条目为暂停或正在替代市场版。使用：资源列表和对账。边界：进行中的切换也要保护旧记录。
func (s Status) LocalState(id string) (paused, active bool) {
	for _, j := range s.journals {
		if j.LocalID == id && id != "" {
			paused = paused || j.Active == remote
			active = active || j.Active == local
		}
	}
	return
}

// PausedPackage 职责：识别由本机资源临时接管的安装器包。使用：已安装列表、卸载和更新。边界：组件和父包均不可当作独立活动来源。
func (s Status) PausedPackage(key string) bool {
	for _, j := range s.journals {
		if j.Active == local && (j.PackageKey == key || j.ComponentKey == key) {
			return true
		}
	}
	return false
}

// PausedKeys 职责：为已安装组件查询提供暂停范围。使用：排除没有活动引用的依赖。边界：仍被其他包引用的独立组件可以继续复用。
func (s Status) PausedKeys() []string {
	var keys []string
	for _, j := range s.journals {
		if j.Active == local {
			keys = append(keys, j.PackageKey, j.ComponentKey)
		}
	}
	return keys
}

// Identity 职责：从完整 Thunderstore key 提取无版本身份。使用：版本更新和跨目录识别。边界：只接受有作者和名称的标识。
func Identity(key string) string {
	owner, name, ok := artifactlayout.SplitThunderstoreKey(key)
	if !ok {
		return ""
	}
	return strings.ToLower(owner + "-" + name)
}

// resourceIdentity 职责：优先采信同一份清单中的作者及包名。使用：识别改名后入库的副本。边界：无完整清单时只比较完整的 Owner-Name 目录名。
func resourceIdentity(m environment.ModResource) string {
	name, _ := m.Manifest["name"].(string)
	author, _ := m.Manifest["author"].(string)
	if strings.TrimSpace(name) != "" && strings.TrimSpace(author) != "" && (m.ModPackage == nil || !m.ModPackage.IsMultiMod) {
		return strings.ToLower(strings.TrimSpace(author) + "-" + strings.TrimSpace(name))
	}
	dir := strings.ToLower(environment.ModLibraryDirName(m.LibraryPath))
	version, _ := m.Manifest["version_number"].(string)
	if version == "" {
		version, _ = m.Manifest["version"].(string)
	}
	if name != "" && author == "" && version != "" && (m.ModPackage == nil || !m.ModPackage.IsMultiMod) {
		// 缺作者时必须同时核对清单名称、版本和完整目录，不能只取末段短名。
		base, matched := strings.CutSuffix(dir, "-"+strings.ToLower(strings.TrimSpace(version)))
		owner, hasName := strings.CutSuffix(base, "-"+strings.ToLower(strings.TrimSpace(name)))
		if matched && hasName && owner != "" {
			return base
		}
	}
	return dir
}

// Inventory 职责：保存当前两套记录和引用关系。使用：生成单次文件变更计划。边界：旧目录记录只能在显式退出时释放，不允许访问旧目录文件。
type Inventory struct {
	Root string
	Status
	db          *gorm.DB
	localFiles  map[string][]em.EnvSyncedFile
	marketFiles map[string][]im.ModInstalledFile
	localNames  map[string]string
	refs        map[string]map[string]bool
	localPaths  map[string][]em.EnvSyncedFile
	marketPaths map[string][]im.ModInstalledFile
}

// Load 职责：读取两套归属并按真实目标索引。使用：写操作进入受保护区后调用。边界：同包跨根的历史记录保留供校验，不按展示名接管。
func Load(db *gorm.DB, root string) (*Inventory, error) {
	if db == nil {
		return nil, fmt.Errorf("数据库未初始化")
	}
	if err := CheckRoot(root); err != nil {
		return nil, err
	}
	status, err := ReadStatus(db)
	if err != nil {
		return nil, err
	}
	for _, j := range status.journals {
		if j.status != held {
			return nil, fmt.Errorf("有未完成的模组文件恢复，请先重启客户端完成恢复")
		}
	}
	var locals []em.EnvSyncedFile
	var files []im.ModInstalledFile
	var refs []im.ModInstalledPackageComponent
	if err := db.Where("kind = ?", "mod").Order("id").Find(&locals).Error; err != nil {
		return nil, err
	}
	if err := db.Order("id").Find(&files).Error; err != nil {
		return nil, err
	}
	if err := db.Order("id").Find(&refs).Error; err != nil {
		return nil, err
	}
	v := &Inventory{Root: root, Status: status, db: db, localFiles: map[string][]em.EnvSyncedFile{}, marketFiles: map[string][]im.ModInstalledFile{}, localNames: map[string]string{}, refs: map[string]map[string]bool{}, localPaths: map[string][]em.EnvSyncedFile{}, marketPaths: map[string][]im.ModInstalledFile{}}
	for _, r := range locals {
		v.localFiles[r.ItemID] = append(v.localFiles[r.ItemID], r)
		key := installpath.NormalizeForCompare(r.TargetPath)
		v.localPaths[key] = append(v.localPaths[key], r)
	}
	for _, r := range files {
		v.marketFiles[r.ComponentKey] = append(v.marketFiles[r.ComponentKey], r)
		key := installpath.NormalizeForCompare(r.TargetPath)
		v.marketPaths[key] = append(v.marketPaths[key], r)
	}
	for _, ref := range refs {
		if v.refs[ref.ComponentKey] == nil {
			v.refs[ref.ComponentKey] = map[string]bool{}
		}
		v.refs[ref.ComponentKey][ref.PackageKey] = true
	}
	return v, nil
}

// loadNames 职责：只为有同步文件的本机条目解析可信身份。使用：安装器需要识别不同目录的同一模组时调用。边界：缺失库源仍可按同步记录的目标识别。
func (v *Inventory) loadNames() error {
	if len(v.localFiles) == 0 || len(v.localNames) > 0 {
		return nil
	}
	root, err := (environment.Resolver{}).LibraryRoot("plugins")
	if err != nil {
		return err
	}
	items, err := environment.ScanMods(root)
	if err != nil {
		return err
	}
	for _, m := range items {
		if len(v.localFiles[m.ID]) > 0 {
			v.localNames[m.ID] = resourceIdentity(m)
		}
	}
	return nil
}

// recheck 职责：用户确认后重读游戏根和两套数据库清单。使用：第一次移出旧文件之前调用。边界：等待期间来源或引用关系变化时必须重新确认。
func (v *Inventory) recheck() error {
	next, err := Load(v.db, v.Root)
	if err != nil {
		return err
	}
	if len(v.localNames) > 0 {
		if err := next.loadNames(); err != nil {
			return err
		}
	}
	if !reflect.DeepEqual(v.localFiles, next.localFiles) || !reflect.DeepEqual(v.marketFiles, next.marketFiles) || !reflect.DeepEqual(v.refs, next.refs) || !reflect.DeepEqual(v.localNames, next.localNames) || !reflect.DeepEqual(v.Status, next.Status) {
		return fmt.Errorf("确认期间模组归属发生变化，请重新操作")
	}
	return nil
}

// localRelative 职责：验证同步目标、登记根和相对证据一致。使用：暂停、禁用及恢复。边界：兼容仅登记 plugins 根、相对路径省略一级目录的历史记录。
func (v *Inventory) localRelative(r em.EnvSyncedFile) (string, error) {
	rel, err := Relative(v.Root, r.TargetPath)
	if err != nil {
		return "", err
	}
	path := filepath.FromSlash(r.RelativePath)
	legacy := installpath.Equal(r.TargetRootPath, filepath.Join(v.Root, "plugins"))
	if filepath.IsLocal(path) && path != "." && (legacy || installpath.Equal(r.TargetRootPath, v.Root)) {
		if installpath.Equal(filepath.Join(r.TargetRootPath, path), r.TargetPath) {
			return rel, nil
		}
		parts := strings.SplitN(rel, "/", 3)
		if legacy && len(parts) == 3 && strings.EqualFold(parts[0], "plugins") && installpath.Equal(path, parts[2]) {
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
	if !filepath.IsLocal(path) || (!installpath.Equal(path, rel) && !installpath.Equal(path, filepath.Join("BepInEx", rel))) {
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
	id := Identity(key)
	for _, j := range v.journals {
		if j.Active == local && (j.PackageKey == key || j.ComponentKey == key || id != "" && (Identity(j.PackageKey) == id || Identity(j.ComponentKey) == id)) {
			if !installpath.Equal(j.Root, v.Root) {
				return fmt.Errorf("该市场模组已备份，请切回原游戏目录并先禁用本机版本")
			}
			return fmt.Errorf("该市场模组已备份，当前使用本机资源，请先禁用本机版本")
		}
		if !uninstall && j.Active == remote && id != "" && Identity(j.ComponentKey) == id && !installpath.Equal(j.Root, v.Root) {
			return fmt.Errorf("来源备份属于其他游戏目录，请切回原目录")
		}
	}
	for component, rows := range v.marketFiles {
		for _, r := range rows {
			if r.PackageKey == key || component == key || id != "" && Identity(component) == id || v.refs[component][key] {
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
	for _, j := range v.journals {
		if j.LocalID != id {
			continue
		}
		if j.Active == remote {
			return fmt.Errorf("该本机模组已备份，当前使用 Thunderstore，请先卸载市场版本")
		}
		if !installpath.Equal(j.Root, v.Root) {
			return fmt.Errorf("来源备份属于其他游戏目录，请切回原目录")
		}
	}
	return nil
}

// hasCurrentRoot 职责：仅把当前游戏根内的文件用于身份匹配。使用：避免异地同名包触发切换。边界：实际写入另行严格验证。
func (v *Inventory) hasCurrentRoot(path string) bool {
	return filepath.IsAbs(path) && fileops.IsSubPath(v.Root, path)
}
