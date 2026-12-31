package registry

// 文件职责：根据稳定根包和共享组件引用计算卸载登记变更。
// 使用：卸载引擎通过返回计划处理磁盘和来源备份。
// 边界：失效根只按显式指定键处理其历史证据，文件删除由调用方执行。

import (
	"slices"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// PlanUninstall 计算根包卸载的文件和登记差异。
// 职责：标记共享目标并转移仍被引用的组件文件登记；使用：卸载前；边界：只读数据库和内存。
func PlanUninstall(db *gorm.DB, key string) (*Removal, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	g, err := loadInventory(db)
	if err != nil {
		return nil, err
	}
	pkg, exists := g.packages[key]
	if exists && !stable(pkg) {
		return nil, nil
	}
	if !exists {
		hasFiles := slices.ContainsFunc(g.files, func(row installed.ModInstalledFile) bool {
			return row.PackageKey == key
		})
		if len(g.links[key]) == 0 && !hasFiles {
			return nil, nil
		}
		pkg.PackageKey = key
	}
	plan := &Removal{Package: pkg, Files: []RemovalFile{}}
	plan.changes.removePackages = []string{key}
	now := time.Now()
	delta := g.changeReferences(&plan.changes, map[string]referenceSet{key: nil}, nil, now)
	files, err := g.changeFiles(&plan.changes, delta, map[string]bool{key: true}, nil, nil, now)
	if err != nil {
		return nil, err
	}
	removed, err := files.retiredFiles()
	if err != nil {
		return nil, err
	}
	physical := make(map[string]uint, len(removed))
	for _, row := range removed {
		physical[paths.NormalizeForCompare(row.TargetPath)] = row.ID
	}
	for _, row := range g.files {
		exclusive := physical[paths.NormalizeForCompare(row.TargetPath)] == row.ID
		if _, referenced := g.roots[key][fileComponent(row)]; row.PackageKey != key && !referenced && !exclusive {
			continue
		}
		plan.Files = append(plan.Files, RemovalFile{
			Record: row, Shared: !exclusive,
		})
	}
	slices.SortStableFunc(plan.Files, func(left, right RemovalFile) int {
		return strings.Compare(paths.NormalizeForCompare(left.Record.TargetPath), paths.NormalizeForCompare(right.Record.TargetPath))
	})
	return plan, nil
}
