package build

// 文件职责：向整星工区选址提供与终检相同的球面几何。
// 使用：跨工区带路避让。边界：独立工区之间没有共用接头，模块内仍须按槽位核对。

import "DysonSphereBox/helper/blueprint/build/placement"

// CrossGroupSurfaceBox 用整星终检的球面坐标规则投影已经落位的原型盒。
func CrossGroupSurfaceBox(origin placement.Vector, yaw float32, collider placement.Collider) (placement.Box, error) {
	return surfaceColliderBox(vector{origin[0], origin[1], origin[2]}, yaw, collider)
}

// CrossGroupBeltHits 使用终检同一节点球与缩短胶囊。不同制造组不共用连接和附加通道。
func CrossGroupBeltHits(point, before, after placement.Vector, through bool, box placement.Box) bool {
	var encoding surfaceEncoding
	return encoding.beltNodeProbe(point, before, after, through).overlapsBox(box)
}

// CrossGroupSplitterBeltHits 职责：按分流器额外净空检查完整带段。使用：不同工区间的真实输出边。边界：两端分别径向抬升，不套用原生建造盒的缩短胶囊。
func CrossGroupSplitterBeltHits(first, second placement.Vector, selection placement.Box) bool {
	first = first.Add(surfaceUnit(first).Scale(.2))
	second = second.Add(surfaceUnit(second).Scale(.2))
	return selection.SegmentDistanceSquared(first, second) < surfaceBeltNodeRadius*surfaceBeltNodeRadius-1e-6
}
