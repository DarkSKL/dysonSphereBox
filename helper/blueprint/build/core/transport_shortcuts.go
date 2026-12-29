package build

// 文件职责：提供带段净距、接点朝向和共享端保护的共用判据。
// 使用：行内重采样、货路与专用工厂通道。边界：不再对完成的线路做跨弯裁剪。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// transportShortcutNodeWorld 复用实际节点的世界坐标，未登记的终态节点按当前框架投影。
func transportShortcutNodeWorld(index *denseRoutePortIndex, node *placed) placement.Vector {
	if cached, known := index.nodeWorld[node]; known && cached.point == node.a {
		return cached.world
	}
	return index.world(node.a)
}

// transportShortcutProtected 收集边界、共享尾链、附件和本地路线的原始节点，保持这些接线及其证据。
func (b *builder) transportShortcutProtected(ctx context.Context, routes []*transportRoute) map[*placed]bool {
	protected := map[*placed]bool{}
	seen := map[*placed]bool{}
	localEvidence := map[*[]*placed]bool{}
	for _, route := range routes {
		if ctx.Err() != nil {
			return nil
		}
		localEvidence[&route.path], localEvidence[&route.sharedPath] = true, true
		for _, endpoint := range []*placed{route.start, route.end, route.boundary, route.priorityInput, route.routingEntry} {
			protected[endpoint] = true
		}
		for _, node := range route.sharedPath {
			protected[node] = true
		}
		for _, node := range route.path {
			if seen[node] {
				protected[node] = true
			}
			seen[node] = true
		}
	}
	for _, path := range b.transportPathEvidence() {
		if !localEvidence[path] {
			for _, node := range *path {
				protected[node] = true
			}
		}
	}
	for _, link := range b.stationLinks {
		protected[link.head], protected[link.belt] = true, true
		for _, node := range link.path {
			protected[node] = true
		}
	}
	for _, node := range b.all {
		if ctx.Err() != nil {
			return nil
		}
		if !surfaceIsBelt(node.record.ItemID) {
			protected[node.input], protected[node.output], protected[node.flowMonitorHost] = true, true, true
		}
		if len(node.record.Parameters) != 0 || node.splitterPortLink != nil || node.productionRate != nil {
			protected[node] = true
		}
		for _, belt := range node.densityCargo.track {
			protected[belt] = true
		}
	}
	if preserveFlowMonitorHosts(b.all, protected) != nil {
		return nil
	}
	return protected
}

// transportShortcutCenter 使用当前路由坐标系去掉仅用于碰撞的 0.2 米抬升，获得实体中心。
func transportShortcutCenter(index *denseRoutePortIndex, point vector) placement.Vector {
	world := index.world(point)
	if index.polarFrame == nil {
		return world.Sub(placement.Vector{0, .2, 0})
	}
	return world.Sub(surfaceUnit(world).Scale(.2))
}

// transportShortcutLength 按与最终带长相同的实体中心弦计量。
func transportShortcutLength(first, second placement.Vector) float64 {
	delta := first.Sub(second)
	return math.Sqrt(delta.Dot(delta))
}

// transportShortcutForward 拒绝改接后在保留端点处折返，同层直角仍有效。
func transportShortcutForward(first, middle, last vector) bool {
	return (middle.x-first.x)*(last.x-middle.x)+(middle.y-first.y)*(last.y-middle.y) >= -1e-9
}
