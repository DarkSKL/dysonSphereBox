package modownership

// 文件职责：归并环境同步清单、安装器文件和组件引用，区分当前与暂停的来源。
// 使用：两个入口持锁读取一次，确认后重新读取，提交前核验真实目标。
// 边界：不从文件名推断所有权，不修改两套清单，跨目录目标仅在显式退出时可释放登记。

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	installstate "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	em "DysonSphereBox/model/environment"
	im "DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// Status 职责：提供来源切换的只读视图。使用：列表标记、对账和写入保护。边界：不能用列表缓存授权写入。
type Status struct {
	journals []*journal
	// unfinished 职责：保存待撤销或损坏的日志；使用：判定写入范围；边界：不当作已提交来源。
	unfinished []*journal
}

// errRecoveryRequired 职责：标识归属日志拦截了计划；使用：持锁的写计划决定是否原地恢复；边界：普通读取不触发恢复。
var errRecoveryRequired = errors.New("模组文件需要恢复")

// ReadStatus 职责：读取可显示的来源状态及写入保护证据；使用：列表可单独查询，写入前按根或库项核对；边界：损坏的日志保留作写入保护，查询不修改文件。
func ReadStatus(db *gorm.DB) (Status, error) {
	if db == nil {
		return Status{}, nil
	}
	js, err := readJournals(db, preparing, pending, held)
	if err != nil {
		return Status{}, err
	}
	return collectStatus(js, 0, true), nil
}

// collectStatus 职责：分别建立显示和写入保护证据；使用：列表和计划；边界：计划只把已持有的备份当作可操作来源。
func collectStatus(js []*journal, ownLog uint, readOnly bool) Status {
	var status Status
	for _, j := range js {
		if j.problem == nil && j.id == ownLog && j.isBatch() && j.status == pending {
			continue
		}
		if j.status != held || j.problem != nil {
			status.unfinished = append(status.unfinished, j)
		}
		if j.problem == nil && (readOnly || j.status == held) {
			status.journals = append(status.journals, j)
		}
	}
	return status
}

// CheckReady 职责：识别准备中或待还原的文件记录；使用：会修改模组文件或归属证据的入口；边界：已持有的来源备份允许正常使用。
func (s Status) CheckReady() error {
	return s.CheckReadyForRoot("")
}

// CheckReadyForRoot 职责：检查指定游戏目录的写入前提；使用：有明确根的调用方仍须核对自身归属；边界：根未知或日志范围不明时使用全局保护。
func (s Status) CheckReadyForRoot(root string) error {
	var failures []error
	for _, j := range s.unfinished {
		if !filepath.IsAbs(root) || j.Root == "" || overlapPath(root, j.Root) ||
			j.Mirror != nil && overlapPath(root, filepath.Join(j.Mirror.Root, j.Mirror.Entry)) {
			failures = append(failures, j.blocked())
		}
	}
	return errors.Join(failures...)
}

// CheckLocalEvidence 职责：核对跨目录的在途记录是否保护该库项；使用：库项更新、解绑、删除等提前保护；边界：纯读取，范围未知时拦截。
func (s Status) CheckLocalEvidence(db *gorm.DB, id string) error {
	if len(s.unfinished) == 0 {
		return nil
	}
	if db == nil || id == "" {
		return fmt.Errorf("无法核对本机模组的恢复范围")
	}
	var rows []em.EnvSyncedFile
	if err := db.Select("target_path", "source_path").Where("kind = ? AND item_id = ?", "mod", id).Find(&rows).Error; err != nil {
		return err
	}
	return s.checkPendingLocal(id, rows)
}

// HasPackage 职责：识别当前日志记录的市场包或组件；使用：迁移保护与归属预检；边界：双向切换均按完整键匹配。
func (s Status) HasPackage(key string) bool {
	if key == "" {
		return false
	}
	for _, j := range s.unfinished {
		if j.Root == "" || j.matchesPackage(key) {
			return true
		}
	}
	for _, j := range s.journals {
		if j.PackageKey == key || j.ComponentKey == key {
			return true
		}
		for _, owner := range j.Switches {
			if owner.PackageKey == key || owner.ComponentKey == key {
				return true
			}
		}
	}
	return false
}

// LocalState 职责：标记本机条目为暂停或正在替代市场版。使用：资源列表和对账。边界：进行中的切换也要保护旧记录。
func (s Status) LocalState(id string) (paused, active bool) {
	for _, j := range s.journals {
		if j.LocalID == id && id != "" {
			paused = paused || j.Active == remote
			active = active || j.Active == local
		}
		for _, owner := range j.Switches {
			if owner.LocalID == id && id != "" {
				paused = paused || owner.Active == remote
				active = active || owner.Active == local
			}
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
		for _, owner := range j.Switches {
			if owner.Active == local && (owner.PackageKey == key || owner.ComponentKey == key) {
				return true
			}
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
		for _, owner := range j.Switches {
			if owner.Active == local {
				keys = append(keys, owner.PackageKey, owner.ComponentKey)
			}
		}
	}
	return keys
}

// Identity 职责：从完整 Thunderstore key 提取无版本身份。使用：版本更新和跨目录识别。边界：只接受有作者和名称的标识。
func Identity(key string) string {
	return domain.Identity(key)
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
	localNames  map[string]localIdentity
	// localNamesLoaded 职责：记录已扫描的身份快照；使用：提交前复核；边界：没有命中也要复核。
	localNamesLoaded bool
	refs             map[string]map[string]bool
	// packageRoots 按稳定根包键保存存在性与已知游戏根；历史无根记录仍由文件索引判定。
	packageRoots map[string]rootReceipt
	// reusedUntracked 保存本轮复用的未接管坐标，只用于提交前复核存在性。
	reusedUntracked map[string][]string
	localPaths      map[string][]em.EnvSyncedFile
	marketPaths     map[string][]im.ModInstalledFile
	// uninstallDuplicatePaths 职责：记录需共同退役的历史目标；使用：卸载预检及提交复核；边界：每个目标必须在事务内释放全部市场登记。
	uninstallDuplicatePaths map[string]string
}

// rootReceipt 职责：保留单个稳定包的根证据或校验失败；使用：按归属预检；边界：单个包的问题不扩大到其无关模组。
type rootReceipt struct {
	root string
	err  error
}

// Load 职责：读取两套归属并按真实目标索引。使用：写操作进入受保护区后调用。边界：同包跨根的历史记录保留供校验，不按展示名接管。
func Load(db *gorm.DB, root string) (*Inventory, error) {
	if db == nil {
		return nil, fmt.Errorf("数据库未初始化")
	}
	if err := CheckRoot(root); err != nil {
		return nil, err
	}
	return loadInventory(db, root, 0)
}

// loadInventory 职责：汇总事务内可见的数据库归属。使用：初次预检及提交复核。边界：只允许显式忽略本轮操作自己的待恢复记录。
func loadInventory(db *gorm.DB, root string, ownLog uint) (*Inventory, error) {
	js, err := readJournals(db, preparing, pending, held)
	if err != nil {
		return nil, err
	}
	status := collectStatus(js, ownLog, false)
	if err := status.CheckReadyForRoot(root); err != nil {
		return nil, errors.Join(errRecoveryRequired, err)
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
	v := &Inventory{Root: root, Status: status, db: db, localFiles: map[string][]em.EnvSyncedFile{}, marketFiles: map[string][]im.ModInstalledFile{}, localNames: map[string]localIdentity{}, refs: map[string]map[string]bool{}, localPaths: map[string][]em.EnvSyncedFile{}, marketPaths: map[string][]im.ModInstalledFile{}}
	for _, r := range locals {
		v.localFiles[r.ItemID] = append(v.localFiles[r.ItemID], r)
		key := paths.NormalizeForCompare(r.TargetPath)
		v.localPaths[key] = append(v.localPaths[key], r)
	}
	for _, r := range files {
		component := marketComponent(r)
		v.marketFiles[component] = append(v.marketFiles[component], r)
		key := paths.NormalizeForCompare(r.TargetPath)
		v.marketPaths[key] = append(v.marketPaths[key], r)
	}
	for _, ref := range refs {
		if v.refs[ref.ComponentKey] == nil {
			v.refs[ref.ComponentKey] = map[string]bool{}
		}
		v.refs[ref.ComponentKey][ref.PackageKey] = true
	}
	var packages []im.ModInstalledPackage
	if err := db.Select("package_key", "install_manifest").
		Where("install_state = ? OR install_state = '' OR install_state IS NULL", installstate.StateInstalled).
		Find(&packages).Error; err != nil {
		return nil, err
	}
	v.packageRoots = make(map[string]rootReceipt)
	for _, pkg := range packages {
		root, err := domain.InstalledRoot(pkg.InstallManifest)
		v.packageRoots[pkg.PackageKey] = rootReceipt{root: root, err: err}
	}

	return v, nil
}

// loadNames 职责：只为有同步文件的本机条目解析可信身份。使用：安装器需要识别不同目录的同一模组时调用。边界：缺失库源仍可按同步记录的目标识别。
func (v *Inventory) loadNames() error {
	if len(v.localFiles) == 0 || v.localNamesLoaded {
		return nil
	}
	root, err := ownershipDataRoot()
	if err != nil {
		return err
	}
	items, err := environment.ScanMods(filepath.Join(root, "plugins"))
	if err != nil {
		return err
	}
	for _, m := range items {
		if len(v.localFiles[m.ID]) > 0 {
			v.localNames[m.ID] = identifyResource(m)
		}
	}
	v.localNamesLoaded = true
	return nil
}
