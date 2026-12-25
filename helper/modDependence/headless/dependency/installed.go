package dependency

// 文件职责：按本次启动的 BepInEx 根读取 Nebula 依赖和真实文件。
// 使用：Inspect 优先解释当前根的安装器登记，允许识别真正未登记的手动副本。
// 边界：错误来源、暂停、其他游戏根和失效记录不能提供就绪证据。

import (
	"os"
	"path/filepath"
	"strings"

	installConstant "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/model/environment"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// installedComponent 职责：保存当前根已登记依赖的版本和有效文件；使用：Inspect；边界：空文件的登记用于阻止静默退回同目录磁盘猜测。
type installedComponent struct {
	version string
	files   []string
	local   bool
}

// readInstalledComponents 职责：按当前游戏根校验远端组件、活动引用和文件；使用：开服状态查询；边界：其他根的索引不会确认或否决本根独立的磁盘副本。
func readInstalledComponents(pluginRoot string) (map[string]installedComponent, error) {
	result := map[string]installedComponent{}
	db := core.GLOBAL.DB
	if db == nil || !filepath.IsAbs(pluginRoot) {
		return result, nil
	}
	root := filepath.Dir(pluginRoot)
	var files []installed.ModInstalledFile
	var components []installed.ModInstalledComponent
	var synced []environment.EnvSyncedFile
	var active map[string]bool
	var status modownership.Status
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		status, err = modownership.ReadStatus(tx)
		if err != nil {
			return err
		}
		status = status.SourcesForRoot(root)
		if err := tx.Find(&files).Error; err != nil {
			return err
		}
		if err := tx.Find(&components).Error; err != nil {
			return err
		}
		if err := tx.Where("kind = ?", "mod").Find(&synced).Error; err != nil {
			return err
		}
		active, err = activeComponents(tx, root, files, status)
		return err
	})
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]installed.ModInstalledComponent, len(components))
	for _, component := range components {
		byKey[component.ComponentKey] = component
	}
	versionKeys := map[string]string{}
	mixedVersions := map[string]bool{}
	for _, file := range files {
		folder := dependencyFolder(root, file.TargetPath)
		if folder == "" {
			continue
		}
		item := result[folder]
		result[folder] = item
		key := file.ComponentKey
		if key == "" {
			key = file.PackageKey
		}
		component := byKey[key]
		if !active[key] || !strings.EqualFold(component.Source, "thunderstore") ||
			!strings.EqualFold(component.Namespace+"-"+component.Name, folder) || !recordedFileValid(root, file) {
			continue
		}
		previous := versionKeys[folder]
		if previous != "" && previous != key {
			mixedVersions[folder] = true
			continue
		}
		versionKeys[folder] = key
		item.version = component.Version
		item.files = append(item.files, file.TargetPath)
		result[folder] = item
	}
	for folder := range mixedVersions {
		result[folder] = installedComponent{}
	}
	addSyncedComponents(result, mixedVersions, root, synced, status)
	return result, nil
}

// addSyncedComponents 职责：识别接替市场版本后实际同步的库模组。使用：开服依赖判定。边界：每个组件只接受一个活动资源项的完整文件证据。
func addSyncedComponents(result map[string]installedComponent, mixedVersions map[string]bool, root string, synced []environment.EnvSyncedFile, status modownership.Status) {
	ready := status.CheckReadyForRoot(root) == nil
	owners, duplicates := map[string]string{}, map[string]bool{}
	for _, file := range synced {
		folder := dependencyFolder(root, file.TargetPath)
		if folder == "" || mixedVersions[folder] {
			continue
		}
		item := result[folder]
		if !item.local && len(item.files) != 0 {
			continue
		}
		result[folder] = item
		paused, _ := status.LocalState(file.ItemID)
		if !ready || paused || file.ItemID == "" || !syncedFileValid(root, file) {
			continue
		}
		if previous := owners[folder]; previous != "" && previous != file.ItemID {
			duplicates[folder] = true
			continue
		}
		owners[folder] = file.ItemID
		item.local = true
		item.files = append(item.files, file.TargetPath)
		result[folder] = item
	}
	for folder := range duplicates {
		result[folder] = installedComponent{}
	}
}

// syncedFileValid 职责：核验本机或社区同步文件的根、相对目标和摘要。使用：开服读取。边界：兼容早期直接登记 plugins 为根的文件。
func syncedFileValid(root string, file environment.EnvSyncedFile) bool {
	rel, err := modownership.Relative(root, file.TargetPath)
	if err != nil || file.SHA256 == "" {
		return false
	}
	recorded := filepath.FromSlash(file.RelativePath)
	if !filepath.IsLocal(recorded) || recorded == "." {
		return false
	}
	legacy := paths.Equal(file.TargetRootPath, filepath.Join(root, "plugins"))
	if !legacy && !paths.Equal(file.TargetRootPath, root) {
		return false
	}
	if !paths.Equal(filepath.Join(file.TargetRootPath, recorded), file.TargetPath) {
		parts := strings.SplitN(rel, "/", 3)
		if !legacy || len(parts) != 3 || !strings.EqualFold(parts[0], "plugins") || !paths.Equal(parts[2], recorded) {
			return false
		}
	}
	return modownership.CheckDigest(file.TargetPath, file.SHA256) == nil
}

// activeComponents 职责：只采信当前根仍活动的主包引用。使用：受管开服依赖检测。边界：历史凭据缺根时按承载包的绝对文件归属判断。
func activeComponents(tx *gorm.DB, root string, files []installed.ModInstalledFile, status modownership.Status) (map[string]bool, error) {
	var refs []struct {
		installed.ModInstalledPackageComponent
		InstallManifest []byte
	}
	err := tx.Model(&installed.ModInstalledPackageComponent{}).
		Select("mod_installed_package_components.package_key, component_key, p.install_manifest").
		Joins("JOIN mod_installed_packages p ON p.package_key = mod_installed_package_components.package_key").
		Where("lower(p.source) = ?", "thunderstore").
		Where("(p.install_state = ? OR p.install_state = '' OR p.install_state IS NULL)", installConstant.StateInstalled).
		Scan(&refs).Error
	if err != nil {
		return nil, err
	}
	here, elsewhere := map[string]bool{}, map[string]bool{}
	for _, file := range files {
		if !filepath.IsAbs(file.TargetPath) {
			continue
		}
		if fileops.IsSubPath(root, file.TargetPath) && !paths.Equal(root, file.TargetPath) {
			here[file.PackageKey] = true
		} else {
			elsewhere[file.PackageKey] = true
		}
	}
	active := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if status.PausedPackage(ref.PackageKey) || status.PausedPackage(ref.ComponentKey) ||
			domain.Identity(ref.PackageKey) == "" || domain.Identity(ref.ComponentKey) == "" {
			continue
		}
		installedRoot, err := domain.InstalledRoot(ref.InstallManifest)
		if err != nil {
			continue
		}
		if paths.Equal(installedRoot, root) || (installedRoot == "" && here[ref.PackageKey] && !elsewhere[ref.PackageKey]) {
			active[ref.ComponentKey] = true
		}
	}
	return active, nil
}

// dependencyFolder 职责：从当前根的 plugins 或 patchers 绝对路径提取包目录；使用：识别本机已登记的槽位；边界：跨根路径不进入结果。
func dependencyFolder(root, target string) string {
	if !filepath.IsAbs(target) {
		return ""
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(relative) {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(relative), "/")
	if len(parts) < 3 || (!strings.EqualFold(parts[0], "plugins") && !strings.EqualFold(parts[0], "patchers")) {
		return ""
	}
	return strings.ToLower(parts[1])
}

// recordedFileValid 职责：核验受管文件的路径和实际摘要；使用：统计就绪依赖；边界：已失效或缺少摘要的登记不能授权启动。
func recordedFileValid(root string, file installed.ModInstalledFile) bool {
	if file.Sha256 == "" {
		return false
	}
	if _, err := modownership.MarketRelative(root, file); err != nil {
		return false
	}
	return modownership.CheckDigest(file.TargetPath, file.Sha256) == nil
}

// localComponentFiles 职责：识别未登记且位于标准目录的手动依赖文件；使用：真正未登记槽位的兼容检测；边界：不认可链接或走出当前 BepInEx 根的文件。
func localComponentFiles(pluginRoot, folder string) []string {
	files := []string{}
	root := filepath.Dir(pluginRoot)
	for _, bucket := range []string{pluginRoot, filepath.Join(root, "patchers")} {
		dir := filepath.Join(bucket, folder)
		if _, err := fileops.FileIdentity(dir); err != nil {
			continue
		}
		_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil
			}
			if _, err := modownership.Relative(root, path); err == nil {
				files = append(files, path)
			}
			return nil
		})
	}
	return files
}

// containsExistingFile 职责：匹配必须存在的普通 DLL；使用：组件就绪检查；边界：无效文件类型不算满足。
func containsExistingFile(files []string, name string) bool {
	for _, path := range files {
		if strings.EqualFold(filepath.Base(path), name) && ordinaryFile(path) {
			return true
		}
	}
	return false
}

// containsExistingDLL 职责：校验无固定文件列表的辅助依赖具备普通 DLL；使用：开服依赖状态；边界：空目录和仅 manifest 不满足。
func containsExistingDLL(files []string) bool {
	for _, path := range files {
		if strings.EqualFold(filepath.Ext(path), ".dll") && ordinaryFile(path) {
			return true
		}
	}
	return false
}

// ordinaryFile 职责：在展示前确认该路径仍为普通文件；使用：DLL 判断；边界：拒绝链接和特殊文件。
func ordinaryFile(path string) bool {
	if _, err := fileops.FileIdentity(path); err != nil {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}
