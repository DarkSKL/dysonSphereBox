package registry

// 文件职责：将根包引用变化转换为组件和关联登记差异。
// 使用：安装和卸载共用引用计算。
// 边界：仅处理本操作影响的引用，不扫描磁盘或全局清理孤儿。

import (
	"maps"
	"slices"
	"time"

	"DysonSphereBox/model/modDependence/installed"
)

// graphDelta 职责：附带变化后的归属索引与旧组件回收集合；使用：文件计划；边界：不持久化。
type graphDelta struct {
	// owners 保存变化后每个组件仍有效的根包引用。
	owners map[string][]string
	// dropped 保存失去最后引用的组件键及其确定顺序。
	dropped []string
	// affected 保存引用受到本操作影响的组件键。
	affected map[string]bool
}

// changeReferences 职责：只计算编辑根包的关联差异，并找出失去最后引用的组件；使用：写计划；边界：全局历史孤儿不纳入回收。
func (g *inventory) changeReferences(c *changes, edits map[string]referenceSet, replacements map[string]string, now time.Time) graphDelta {
	delta := graphDelta{owners: referenceOwners(g.nextRoots(edits)), affected: make(map[string]bool)}
	for key := range replacements {
		delta.affected[key] = true
	}
	for _, root := range slices.Sorted(maps.Keys(edits)) {
		desired := edits[root]
		for key := range g.roots[root] {
			delta.affected[key] = true
		}
		linked := make(map[string]bool)
		for _, row := range g.links[root] {
			delta.affected[row.ComponentKey] = true
			if _, keep := desired[row.ComponentKey]; !keep || linked[row.ComponentKey] {
				c.removeLinks = append(c.removeLinks, row.ID)
				continue
			}
			linked[row.ComponentKey] = true
		}
		for _, key := range slices.Sorted(maps.Keys(desired)) {
			delta.affected[key] = true
			if linked[key] {
				continue
			}
			createdAt := desired[key]
			if createdAt.IsZero() {
				createdAt = now
			}
			c.links = append(c.links, installed.ModInstalledPackageComponent{PackageKey: root, ComponentKey: key, CreatedAt: createdAt})
		}
	}
	// 显式退出的旧承载包可能只剩文件行。最后一次归属释放时一并处理对应组件。
	for _, row := range g.files {
		if desired, edited := edits[row.PackageKey]; edited && desired == nil {
			delta.affected[fileComponent(row)] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(delta.affected)) {
		if len(delta.owners[key]) == 0 {
			delta.dropped = append(delta.dropped, key)
		}
	}
	for root, rows := range g.links {
		if _, edited := edits[root]; edited || g.roots[root] != nil {
			continue
		}
		for _, row := range rows {
			if delta.affected[row.ComponentKey] {
				c.removeLinks = append(c.removeLinks, row.ID)
			}
		}
	}
	c.removeComponents = append(c.removeComponents, delta.dropped...)
	return delta
}
