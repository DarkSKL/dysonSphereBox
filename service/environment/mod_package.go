package environment

// 文件职责：提供模组包预览和依赖检查的 Wails 入口。
// 使用：创作台与环境页通过生成绑定调用只读检查。
// 边界：只读取包、资源库、游戏目录和安装记录，不执行启用、安装或删除。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/environment"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	v2Query "DysonSphereBox/helper/modDependence/installer/v2/query"
)

// ModDependencyItem 描述单条依赖的本机状态。
type ModDependencyItem struct {
	Raw           string `json:"raw"`
	Owner         string `json:"owner"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	Status        string `json:"status"`
	Source        string `json:"source"`
	LibraryItemID string `json:"libraryItemId"`
}

// ModDependencyReport 汇总 BepInEx 状态和模组依赖状态。
type ModDependencyReport struct {
	BepInExInstalled bool                `json:"bepinexInstalled"`
	BepInExVersion   string              `json:"bepinexVersion"`
	BepInExRequired  string              `json:"bepinexRequired"`
	Items            []ModDependencyItem `json:"items"`
	MissingCount     int                 `json:"missingCount"`
	DisabledCount    int                 `json:"disabledCount"`
}

// InspectModPackage 读取模组包结构，供创作台实时预览。
func (service *EnvironmentManagerService) InspectModPackage(path string) (environment.ModPackageInspection, error) {
	return environment.InspectModSource(path)
}

// CheckModDependencies 比对安装器、客户端库和游戏侧真实文件，返回依赖状态报告。
func (service *EnvironmentManagerService) CheckModDependencies(required string, dependencies []string) (ModDependencyReport, error) {
	root := environment.Resolver{}.ResolveModRoot()
	gameDir := ""
	if root.Path != "" {
		gameDir = filepath.Dir(filepath.Dir(root.Path))
	}
	status := bepinexStatus.CheckBepInExStatus(gameDir)
	report := ModDependencyReport{BepInExInstalled: status.Installed, BepInExVersion: status.InstalledVersion, BepInExRequired: required, Items: []ModDependencyItem{}}
	installed, err := v2Query.ListInstalledPackageKeys()
	if err != nil {
		return report, err
	}
	installedSet := map[string]struct{}{}
	for _, key := range installed {
		for _, normalized := range dependencyKeys(key) {
			installedSet[normalized] = struct{}{}
		}
	}
	mods, err := service.ListMods("")
	if err != nil {
		return report, err
	}
	byName := map[string]EnvironmentModItem{}
	libraryRoot, _ := (environment.Resolver{}).LibraryRoot("plugins")
	for _, mod := range mods {
		for _, key := range []string{mod.Name, mod.Author + "-" + mod.Name, filepath.Base(filepath.FromSlash(mod.LibraryPath))} {
			if strings.Trim(key, "-") != "" {
				byName[strings.ToLower(key)] = mod
			}
		}
		indexLibraryManifestNames(byName, mod, filepath.Join(filepath.Dir(libraryRoot), filepath.FromSlash(mod.LibraryPath)))
	}
	for _, raw := range dependencies {
		item := dependencyItem(raw)
		if dependencySetContains(installedSet, raw) {
			item.Status, item.Source = "installed", "thunderstore"
		} else if mod, ok := lookupDependencyMod(byName, raw, item); ok {
			item.LibraryItemID = mod.ID
			item.Status = "installed"
			item.Source = "library"
			if mod.State != environment.EnvironmentStateEnabled {
				item.Status = "disabled"
				report.DisabledCount++
			}
		} else if dependencyExistsInGame(root.Path, item.Name) {
			item.Status, item.Source = "installed", "game"
		} else {
			item.Status, item.Source = "missing", "unknown"
			report.MissingCount++
		}
		report.Items = append(report.Items, item)
	}
	return report, nil
}

func indexLibraryManifestNames(index map[string]EnvironmentModItem, item EnvironmentModItem, root string) {
	if root == "" {
		return
	}
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.EqualFold(entry.Name(), "manifest.json") {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		var manifest map[string]interface{}
		if json.Unmarshal(raw, &manifest) != nil {
			return nil
		}
		name, _ := manifest["name"].(string)
		author, _ := manifest["author"].(string)
		for _, key := range []string{name, author + "-" + name} {
			if strings.Trim(key, "-") != "" {
				index[strings.ToLower(key)] = item
			}
		}
		return nil
	})
}

func dependencyItem(raw string) ModDependencyItem {
	item := ModDependencyItem{Raw: raw, Status: "missing"}
	if value := strings.TrimPrefix(strings.ToLower(raw), "thunderstore:"); strings.Contains(value, ":") {
		parts := strings.Split(value, ":")
		if len(parts) >= 2 {
			item.Owner, item.Name = parts[0], parts[1]
			return item
		}
	}
	parts := strings.Split(raw, "-")
	if len(parts) >= 2 {
		item.Owner, item.Name = parts[0], parts[1]
		if len(parts) > 2 {
			item.Version = strings.Join(parts[2:], "-")
		}
	} else {
		item.Name = raw
	}
	return item
}
func dependencyExistsInGame(root, name string) bool {
	if root == "" || name == "" {
		return false
	}
	found := false
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if strings.EqualFold(entry.Name(), "manifest.json") {
			if raw, readErr := os.ReadFile(path); readErr == nil {
				var manifest map[string]interface{}
				if json.Unmarshal(raw, &manifest) == nil {
					if value, ok := manifest["name"].(string); ok && strings.EqualFold(value, name) {
						found = true
					}
				}
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".dll") && strings.EqualFold(strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name())), name) {
			found = true
		}
		return nil
	})
	return found
}

func dependencyKeys(raw string) []string {
	value := strings.ToLower(strings.TrimSpace(raw))
	keys := []string{value}
	value = strings.TrimPrefix(value, "thunderstore:")
	if parts := strings.Split(value, ":"); len(parts) >= 2 {
		keys = append(keys, parts[0]+"-"+parts[1], parts[1], "thunderstore:"+parts[0]+":"+parts[1])
		return keys
	}
	parts := strings.Split(value, "-")
	if len(parts) >= 2 {
		keys = append(keys, parts[0]+"-"+parts[1], parts[1], "thunderstore:"+parts[0]+":"+parts[1])
	}
	return keys
}
func dependencySetContains(set map[string]struct{}, raw string) bool {
	for _, key := range dependencyKeys(raw) {
		if _, ok := set[key]; ok {
			return true
		}
	}
	return false
}
func lookupDependencyMod(byName map[string]EnvironmentModItem, raw string, item ModDependencyItem) (EnvironmentModItem, bool) {
	for _, key := range []string{raw, item.Owner + "-" + item.Name, item.Name} {
		if mod, ok := byName[strings.ToLower(key)]; ok {
			return mod, true
		}
	}
	return EnvironmentModItem{}, false
}
