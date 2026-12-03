package build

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
