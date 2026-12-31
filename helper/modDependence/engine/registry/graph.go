package registry

// 文件职责：批量读取已安装登记，构建包、组件引用及历史归属的内存索引。
// 使用：安装与卸载计划共用。
// 边界：不读取游戏文件，不把关联缺失的历史记录当作新写入的文件。

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	api "DysonSphereBox/apiDefinition/modDependence"
	installstate "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// referenceSet 职责：按组件键记录根包的有效引用；使用：计算引用变化；边界：时间用于保留关联创建时间。
type referenceSet map[string]time.Time

// inventory 职责：聚合计算登记变化所需的现有记录；使用：生成计划；边界：roots 含历史推定归属，links 仅含真实关联行。
type inventory struct {
	// packages 保存稳定或临时根记录，避免计划覆盖仍待迁移的旧状态。
	packages map[string]installed.ModInstalledPackage
	// components 保存现有组件行供复用和依赖图展开。
	components map[string]installed.ModInstalledComponent
	// files 按记录 ID 排序，供稳定地选择同路径记录。
	files []installed.ModInstalledFile
	// roots 按根包和组件索引有效引用，包含历史归属。
	roots map[string]referenceSet
	// links 按根包保存数据库关联行，为最小更改提供 ID。
	links map[string][]installed.ModInstalledPackageComponent
}

// loadInventory 职责：批量加载登记并兼容缺少关联的历史行；使用：写计划；边界：每种模型一次查询。
func loadInventory(db *gorm.DB) (*inventory, error) {
	if db == nil {
		return nil, fmt.Errorf("安装登记数据库未初始化")
	}
	g := &inventory{
		packages:   make(map[string]installed.ModInstalledPackage),
		components: make(map[string]installed.ModInstalledComponent),
		roots:      make(map[string]referenceSet),
		links:      make(map[string][]installed.ModInstalledPackageComponent),
	}
	var packages []installed.ModInstalledPackage
	var components []installed.ModInstalledComponent
	var relations []installed.ModInstalledPackageComponent
	if err := db.Find(&packages).Error; err != nil {
		return nil, err
	}
	if err := db.Find(&components).Error; err != nil {
		return nil, err
	}
	if err := db.Order("id ASC").Find(&relations).Error; err != nil {
		return nil, err
	}
	if err := db.Order("id ASC").Find(&g.files).Error; err != nil {
		return nil, err
	}
	for _, row := range components {
		g.components[row.ComponentKey] = row
	}
	for _, row := range packages {
		g.packages[row.PackageKey] = row
		if !staleFailure(row.InstallState, row.InstallManifest) {
			g.roots[row.PackageKey] = make(referenceSet)
		}
	}
	for _, row := range relations {
		if refs := g.roots[row.PackageKey]; refs != nil {
			refs[row.ComponentKey] = row.CreatedAt
		}
		g.links[row.PackageKey] = append(g.links[row.PackageKey], row)
	}
	// 只有缺少任何关联的历史组件才从承载文件的根包推定引用。
	owners := referenceOwners(g.roots)
	for _, row := range g.files {
		component := fileComponent(row)
		if len(owners[component]) == 0 && g.roots[row.PackageKey] != nil {
			g.roots[row.PackageKey][component] = row.CreatedAt
		}
	}
	for key, row := range g.packages {
		if _, exists := g.components[key]; exists && stable(row) {
			if _, linked := g.roots[key][key]; !linked {
				g.roots[key][key] = row.InstalledAt
			}
		}
	}
	return g, nil
}

// stable 职责：判断数据库行是否可作为已安装根包；使用：计划和迁移；边界：空状态兼容历史已安装记录。
func stable(row installed.ModInstalledPackage) bool {
	return row.InstallState == "" || row.InstallState == string(installstate.StateInstalled)
}

// fileComponent 职责：确定文件登记的逻辑组件键；使用：回收和共享判定；边界：空组件键以承载包为历史归属。
func fileComponent(row installed.ModInstalledFile) string {
	if row.ComponentKey != "" {
		return row.ComponentKey
	}
	return row.PackageKey
}

// referenceOwners 职责：反转根包引用索引并排序；使用：共享判断和确定转移承载包；边界：排序只用于结果稳定。
func referenceOwners(roots map[string]referenceSet) map[string][]string {
	owners := make(map[string][]string)
	for root, refs := range roots {
		for key := range refs {
			owners[key] = append(owners[key], root)
		}
	}
	for _, roots := range owners {
		slices.Sort(roots)
	}
	return owners
}

// inventoryComponents 职责：转换组件登记为依赖图数据；使用：迁移前后展开；边界：保留未知依赖的 nil 值。
func (g *inventory) inventoryComponents() map[string]domain.Component {
	components := make(map[string]domain.Component, len(g.components))
	for key, row := range g.components {
		components[key] = domain.FromInstalledComponent(row)
	}
	for key, pkg := range g.packages {
		component := components[key]
		if !stable(pkg) || component.Dependencies != nil || len(pkg.Raw) == 0 {
			continue
		}
		var raw struct{ Dependencies []api.RemoteModDependencyDTO }
		if json.Unmarshal(pkg.Raw, &raw) == nil && raw.Dependencies != nil {
			component.Dependencies = raw.Dependencies
			components[key] = component
		}
	}
	return components
}

// fileTargetsByRoot 职责：为安装根预检预先索引归属路径；使用：验证待变更根包；边界：包含承载包和历史共享引用，避免逐根扫描所有文件。
func (g *inventory) fileTargetsByRoot() map[string][]string {
	result := make(map[string][]string)
	owners := referenceOwners(g.roots)
	for _, file := range g.files {
		result[file.PackageKey] = append(result[file.PackageKey], file.TargetPath)
		for _, root := range owners[fileComponent(file)] {
			if root != file.PackageKey {
				result[root] = append(result[root], file.TargetPath)
			}
		}
	}
	return result
}

// nextRoots 职责：将局部根包引用变更叠加到原图；使用：计算变更后的归属；边界：nil 表示释放根包。
func (g *inventory) nextRoots(edits map[string]referenceSet) map[string]referenceSet {
	roots := maps.Clone(g.roots)
	for key, refs := range edits {
		if refs == nil {
			delete(roots, key)
		} else {
			roots[key] = refs
		}
	}
	return roots
}
