package build

// 文件职责：按目标纬度的实际横向格距迁移前三档布局，同时保留机器正交朝向。
// 使用：单Area最终坐标与cargo目标采用相同变换；边界：不放宽碰撞、分拣器角度、运输能力或供电要求。

import (
	"math"

	"DysonSphereBox/helper/blueprint"
)

// mapOrthogonalPoint 职责：保持纬向行与朝向，沿每条纬线补偿横向物理长度；使用：前三档纬带；边界：不是刚体变换，输出必须完整复验，不对单个端口单独拉伸。
func (move *denseSurfaceRelocation) mapOrthogonalPoint(point blueprint.Point, yaw float32) (blueprint.Point, float32) {
	step := float64(float32(2*float32(math.Pi)) / 1000)
	x, y := float64(point.X), float64(point.Y)
	oldLatitude := (float64(move.sourceAnchor) + y) * step
	if move.halfTurn {
		x, y = 2*move.centerX-x, move.height-1-y
		yaw = float32(math.Mod(float64(yaw)+180, 360))
	}
	newLatitude := (float64(move.targetAnchor) + y) * step
	// 横向物理格长正比于cos(纬度)/经度段数。共用比例时整条经线保持同一横坐标。
	scale := move.parallelScale
	if scale == 0 {
		scale = math.Cos(oldLatitude) / math.Cos(newLatitude) * float64(move.targetSegments) / float64(move.sourceSegments)
	}
	x = move.centerX + (x-move.centerX)*scale - move.shiftX
	return blueprint.Point{X: float32(x), Y: float32(y - move.shiftY), Z: point.Z}, yaw
}

// parallelLongitudeScale 职责：选择同一厂区全部建筑、带节和取货目标共用的经度比例。
// 使用：球面单区重定位，含南北半周旋转。边界：不改变任何端口的相对朝向，所选比例仍须逐个起点验证。
// 两个纬度随行号等速变化或反向变化，余弦比的导数在同一非极区内不变号。
// 两端所需比例的平均值使最大绝对比例误差最小，避免仅按最窄处补偿而拉大整厂。
func (move *denseSurfaceRelocation) parallelLongitudeScale() float64 {
	step := float64(float32(2*float32(math.Pi)) / 1000)
	last := move.height - 1
	scale := func(y float64) float64 {
		old := y
		if move.halfTurn {
			old = last - y
		}
		before := math.Cos((float64(move.sourceAnchor) + old) * step)
		after := math.Cos((float64(move.targetAnchor) + y) * step)
		return before / after * float64(move.targetSegments) / float64(move.sourceSegments)
	}
	return (scale(0) + scale(last)) / 2
}

// shearsMeridian 职责：判断逐行补偿是否会把真实经向带段推离正交容差。
// 使用：每一对纬度和朝向都按未平移的实际端点预检，超限时整块切换统一经度比例。
// 边界：只检查同区已连接的南北带，不给辅助点、东西带或竖直传送引入额外要求。
func (move *denseSurfaceRelocation) shearsMeridian(source *surfaceEncoding, records []blueprint.Building) bool {
	links := source.recordLinks(records)
	for i := range records {
		a := &records[i]
		if !surfaceIsBelt(a.ItemID) || a.OutputObjIdx < 0 {
			continue
		}
		j, ok := links.Lookup(a.OutputObjIdx)
		if !ok || !surfaceIsBelt(records[j].ItemID) || a.AreaIndex != records[j].AreaIndex {
			continue
		}
		p, q := a.LocalOffset, records[j].LocalOffset
		dx, dy := math.Abs(float64(q.X)-float64(p.X)), math.Abs(float64(q.Y)-float64(p.Y))
		if dy <= conveyorMotionEpsilon || dx > conveyorAxisTolerance*dy {
			continue
		}

		u, _ := move.mapOrthogonalPoint(p, 0)
		v, _ := move.mapOrthogonalPoint(q, 0)
		if math.Abs(float64(u.X)-float64(v.X)) > conveyorAxisTolerance*dy {
			return true
		}
	}
	return false
}
