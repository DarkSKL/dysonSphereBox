package environment

// 文件职责：读取客户端模组资源库、生成列表与详情并登记库项。
// 使用：模组列表、单项查询和导入索引。
// 边界：展示元数据和归属证据由各自来源提供。

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/environment/desktop"
	marketHelper "DysonSphereBox/helper/market"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/helper/system/account"
	environmentModel "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// ListMods 返回客户端 Mod 资源库列表。
// 职责：扫描 AppData/plugins 一级资源，按补齐后的展示名排序和过滤。
// 使用：环境页模组标签初始化、搜索和刷新时调用。
// 边界：市场导入事务内也会调用，只读市场索引，启用状态与归属仍按资源 ID 和库目录匹配。
// @MCP:tool
// @MCP:name list_environment_mods
// @MCP:group mod
// @MCP:description 查询本地资源库 Mod 条目及其 itemId 与启用状态
// @MCP:displayName 查询本地模组列表
// @MCP:prompt 适用场景：当用户需要「查询本地模组列表」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolListEnvironmentMods
// @MCP:param query {"default":"","maxLength":100,"type":"string"}
func (service *EnvironmentManagerService) ListMods(query string) ([]EnvironmentModItem, error) {
	resources, err := service.scanLibraryMods()
	if err != nil {
		return nil, err
	}
	missing, err := service.missingModMirrors(resources)
	if err != nil {
		return nil, err
	}
	resources = slices.DeleteFunc(resources, func(resource environmentHelper.ModResource) bool {
		_, unavailable := missing[resource.ID]
		return unavailable
	})
	for _, resource := range missing {
		resources = append(resources, resource)
	}
	sort.SliceStable(resources, func(i, j int) bool {
		left, right := strings.ToLower(resources[i].Name), strings.ToLower(resources[j].Name)
		if left == right {
			return resources[i].ID < resources[j].ID
		}
		return left < right
	})
	states, err := service.loadItemStates("mod")
	if err != nil {
		return nil, err
	}
	plugins := (environmentHelper.Resolver{}).ResolveModRoot().Path
	managedDirs, err := service.installerManagedModDirs(plugins)
	if err != nil {
		return nil, err
	}

	query = strings.ToLower(strings.TrimSpace(query))
	ownership, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return nil, err
	}
	items := make([]EnvironmentModItem, 0, len(resources))
	for _, resource := range resources {
		if query != "" && !strings.Contains(strings.ToLower(resource.Name), query) {
			continue
		}
		if _, mirrorMissing := missing[resource.ID]; !mirrorMissing && states[resource.ID] != "" {
			resource.State = states[resource.ID]
		}
		item := modProjection(resource).listItem()
		item.InstallerManaged = modownership.LibraryManaged(managedDirs, resource)
		if paused, active := ownership.LocalState(resource.ID); paused {
			item.State = environmentHelper.EnvironmentStateDisabled
			item.InstallerManaged = true
			item.BackedUp = true
			item.Warning = "本机版本已备份，卸载对应市场模组后自动恢复"
		} else if active {
			item.InstallerManaged = false
		}
		items = append(items, item)
	}
	return items, nil
}

// GetModDetail 返回客户端 Mod 资源库详情。
// 职责：按 Mod ID 读取当前资源库扫描结果，并返回 manifest 依赖、官网和原始 JSON。
// 使用：环境页 Mod 右键“查看详情”弹窗调用。
// 边界：仅从本地导入记录补齐无根清单合集的展示信息，不读取远端市场，不修改数据库或文件状态。
// @MCP:tool
// @MCP:name get_mod_detail
// @MCP:group mod
// @MCP:description 查询本地资源库指定 Mod 的详情，包括版本、作者、依赖、支持状态与说明摘要
// @MCP:displayName 查询模组详情
// @MCP:prompt 适用场景：当用户需要「查询模组详情」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGetModDetail
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:required itemId
func (service *EnvironmentManagerService) GetModDetail(itemId string) (EnvironmentModDetail, error) {
	resources, err := service.scanLibraryMods()
	if err != nil {
		return EnvironmentModDetail{}, err
	}
	for _, resource := range resources {
		if resource.ID == itemId {
			return modProjection(resource).detail()
		}
	}
	missing, err := service.missingModMirrors(resources)
	if err != nil {
		return EnvironmentModDetail{}, err
	}
	if resource, ok := missing[itemId]; ok {
		return modProjection(resource).detail()
	}
	return EnvironmentModDetail{}, fmt.Errorf("未找到 Mod 资源")
}

// missingModMirrors 职责：让镜像或其中的同步文件丢失时仍有修复入口；使用：列表及详情；边界：只检查原位置明确的一级库项。
func (service *EnvironmentManagerService) missingModMirrors(resources []environmentHelper.ModResource) (map[string]environmentHelper.ModResource, error) {
	missing := make(map[string]environmentHelper.ModResource)
	db := core.GLOBAL.DB
	if db == nil {
		return missing, nil
	}
	var registered []environmentModel.EnvItem
	files := db.Model(&environmentModel.EnvSyncedFile{}).Select("item_id").Where("kind = ?", "mod")
	if err := db.Where("kind = ? AND id IN (?)", "mod", files).Find(&registered).Error; err != nil {
		return nil, err
	}
	if len(registered) == 0 {
		return missing, nil
	}
	var synced []environmentModel.EnvSyncedFile
	if err := db.Select("item_id", "source_path").Where("kind = ?", "mod").Find(&synced).Error; err != nil {
		return nil, err
	}
	sources := make(map[string][]string)
	for _, file := range synced {
		sources[file.ItemID] = append(sources[file.ItemID], file.SourcePath)
	}
	resolver := environmentHelper.Resolver{}
	root, err := resolver.LibraryRoot("plugins")
	if err != nil {
		return nil, err
	}
	present := make(map[string]environmentHelper.ModResource, len(resources))
	for _, resource := range resources {
		present[resource.ID] = resource
	}
	for _, item := range registered {
		library, err := resolver.ResolveLibraryPath("mod", item.LibraryPath)
		if err != nil || !paths.Equal(filepath.Dir(library), root) || environmentHelper.ModLibraryItemID(filepath.Base(library)) != item.ID {
			continue
		}
		resource, exists := present[item.ID]
		if exists {
			for _, source := range sources[item.ID] {
				if !filepath.IsAbs(source) || !fileops.IsSubPath(library, source) {
					continue
				}
				if _, err := os.Lstat(source); os.IsNotExist(err) {
					resource.State = environmentHelper.EnvironmentStateMissing
					resource.Warning = "客户端模组镜像文件缺失，可从原游戏目录恢复"
					missing[item.ID] = resource
					break
				}
			}
			continue
		}
		if _, err := os.Lstat(library); !os.IsNotExist(err) {
			continue
		}
		missing[item.ID] = environmentHelper.ModResource{
			ID: item.ID, Name: item.Name, LibraryPath: item.LibraryPath, SizeBytes: item.SizeBytes, UpdatedAt: item.UpdatedAt,
			State: environmentHelper.EnvironmentStateMissing, Warning: "客户端模组镜像已丢失，可从原游戏目录恢复",
		}
	}
	return missing, nil
}

// scanLibraryMods 职责：扫描当前库并补齐已导入社区合集的展示信息；使用：列表与详情共用；边界：不从市场索引推断模组归属。
func (service *EnvironmentManagerService) scanLibraryMods() ([]environmentHelper.ModResource, error) {
	libraryRoot, err := (environmentHelper.Resolver{}).LibraryRoot("plugins")
	if err != nil {
		return nil, err
	}
	resources, err := environmentHelper.ScanMods(libraryRoot)
	if err != nil {
		return nil, err
	}
	marketHelper.ApplyModImportDisplayMeta(resources, account.CurrentServerBaseURL())
	return resources, nil
}

// OpenModLibraryDir 打开客户端 Mod 资源库目录。
// 职责：在系统文件管理器中打开 AppData/plugins。
// 使用：环境页模组工具栏“打开目录”调用。
// 边界：只打开目录；目录不存在时创建空目录以便用户导入资源。
func (service *EnvironmentManagerService) OpenModLibraryDir() error {
	return desktop.OpenLibraryDirectory("plugins")
}

// OpenModRealDir 打开游戏真实 Mod 目录。
// 职责：在系统文件管理器中打开当前游戏目录下的 BepInEx/plugins。
// 使用：环境页模组右键“打开真实资源目录”调用，用于查看实际被游戏加载的 Mod 文件。
// 边界：目录不存在时返回错误，不创建 BepInEx 或 plugins 目录，避免误导用户已安装前置框架。
func (service *EnvironmentManagerService) OpenModRealDir() error {
	resolver := environmentHelper.Resolver{}
	modRoot := resolver.ResolveModRoot()
	if modRoot.Path == "" || !modRoot.Exists {
		return fmt.Errorf("未找到真实 Mod 目录")
	}
	return desktop.OpenExistingDirectory(modRoot.Path)
}

// upsertScannedModItems 职责：从本次扫描结果中仅登记已成功提交或复用的包。
// 使用：批量导入的索引回调；边界：复用现有包时保留来源，重新创建库目录时按新导入包登记来源。
func (service *EnvironmentManagerService) upsertScannedModItems(mods []EnvironmentModItem, imported []environmentHelper.ImportedModDirectory) error {
	return service.upsertScannedModItemsWithPublish(mods, imported, nil)
}

// upsertScannedModItemsWithPublish 职责：更新本批模组索引及市场记录；使用：本机和市场导入；边界：发布回调只能写文件，失败会回滚索引。
func (service *EnvironmentManagerService) upsertScannedModItemsWithPublish(mods []EnvironmentModItem, imported []environmentHelper.ImportedModDirectory, publish func() error) error {
	if core.GLOBAL.DB == nil {
		return fmt.Errorf("database is not initialized")
	}
	byName := make(map[string]EnvironmentModItem, len(mods))
	for _, mod := range mods {
		byName[strings.ToLower(environmentHelper.ModLibraryDirName(mod.LibraryPath))] = mod
	}
	now := time.Now()
	return service.writeEnvironmentIndex(core.GLOBAL.DB, func(tx *gorm.DB) error {
		for _, dir := range imported {
			mod, ok := byName[strings.ToLower(dir.Name)]
			if !ok || !mod.Supported {
				return fmt.Errorf("无法确认导入的模组，已停止写入索引: %s", dir.Name)
			}
			item := environmentModel.EnvItem{
				ID: mod.ID, Kind: "mod", Name: mod.Name, State: environmentHelper.EnvironmentStateDefault,
				SourceType: "import_dir", LibraryPath: mod.LibraryPath, SizeBytes: mod.SizeBytes,
			}
			existing := environmentModel.EnvItem{}
			err := tx.Where("id = ? AND kind = ?", item.ID, item.Kind).First(&existing).Error
			if err == nil {
				if !dir.Created {
					continue
				}
				updates := map[string]interface{}{
					"name":         item.Name,
					"library_path": item.LibraryPath,
					"size_bytes":   item.SizeBytes,
					"updated_at":   now,
				}
				if publish == nil {
					// 此时同名库目录是新导入包，旧的首次纳管布局不能用于它。
					updates["source_type"] = item.SourceType
				}
				if err := tx.Model(&existing).Updates(updates).Error; err != nil {
					return err
				}
				continue
			}
			if err != nil && err != gorm.ErrRecordNotFound {
				return err
			}
			item.CreatedAt = now
			item.UpdatedAt = now
			if err := tx.Create(&item).Error; err != nil {
				return err
			}
		}
		return nil
	}, publish)
}
