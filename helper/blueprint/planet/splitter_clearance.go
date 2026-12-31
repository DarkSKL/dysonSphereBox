package planet

// 文件职责：将分流器的额外选择体积投影到整星选址坐标系。
// 使用：为后放的独立设施保留与成图复查一致的净空。
// 边界：只排除真实交叠的候选，不扩大原型占地半径，不处理模块内部短接头。

import (
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// splitterSelectionBox 职责：按实际型号和球面朝向构造选择盒。使用：分流器落位后登记障碍。边界：未知模型或投影失败向调用方返回原错误。
func splitterSelectionBox(object Object, catalog *placement.Catalog) (placement.Box, error) {
	b := object.Building
	profile, err := catalog.SplitterProfile(b.ItemID, b.ModelIndex)
	if err != nil {
		return placement.Box{}, err
	}
	p, err := world(object.First)
	if err != nil {
		return placement.Box{}, err
	}
	origin := placement.Vector{float64(p.X), float64(p.Y), float64(p.Z)}
	return buildcore.CrossGroupSurfaceBox(origin, b.Yaw, profile.Selection)
}

// staticConflict 职责：检查候选模型盒与已登记的定向盒。使用：独立设施选址。边界：体素仅缩小查询范围，不能用包围球拒绝贴边空位。
func (boxes obstacleBoxes) staticConflict(p geometry.WorldPoint, yaw float32, shapes []placement.Collider) bool {
	if len(boxes) == 0 {
		return false
	}
	origin := placement.Vector{float64(p.X), float64(p.Y), float64(p.Z)}
	for _, shape := range shapes {
		candidate, err := buildcore.CrossGroupSurfaceBox(origin, yaw, shape)
		if err != nil {
			return true
		}
		low, high := candidate.Bounds()
		if visitBeltBuildingCells(beltBuildingBounds{low: low, high: high}, func(cell [3]int) bool {
			for _, other := range boxes[cell] {
				if placement.BoxesOverlap(&candidate, other) {
					return true
				}
			}
			return false
		}) {
			return true
		}
	}
	return false
}
