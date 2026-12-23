package modownership

// 文件职责：归并环境同步清单、安装器文件和组件引用，区分当前与暂停的来源。
// 使用：两个入口持锁读取一次，确认后重新读取，提交前核验真实目标。
// 边界：不从文件名推断所有权，不修改两套清单，跨目录目标仅在显式退出时可释放登记。

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	installstate "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/artifactlayout"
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

// ownershipDataRoot 职责：定位便携备份与库目录。使用：日志和可信本机身份扫描；隔离测试可替换。边界：只解析目录。
var ownershipDataRoot = (environment.Resolver{}).AppDataRoot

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
