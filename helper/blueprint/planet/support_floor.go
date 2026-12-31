package planet

// 文件职责：在需要铺地时核对陆脚可能下沉的幅度。使用：水泵选址和装配复核。
// 边界：分开的原始地面和取水口检查仍由原流程执行，不复写存档改造记录。

import (
	"DysonSphereBox/helper/saveanalysis"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// plansFoundation 仅在施工区铺地或整星铺地时启用，岸线缓存与选址共用同一个条件。
func (req Request) plansFoundation() bool {
	return req.Foundation == "planet" || req.Foundation == "construction"
}

// supportFloorAt 用真实射线方向和存档改造等级求支脚的保守下界。未冻结地基时不提前确认任何抬升。
func supportFloorAt(terrain saveanalysis.PlanetTerrain, spot Position, covered func(galaxy.Vector) bool) (float64, bool) {
	v, err := world(spot)
	if err != nil {
		return 0, false
	}
	return galaxy.TerrainSurfaceSupportFloor(galaxy.HeightGrid{Precision: terrain.HeightPrecision, Heights: terrain.HeightCentimeters},
		terrain.ModData, galaxy.Vector{X: float64(v.X), Y: float64(v.Y), Z: float64(v.Z)}, covered)
}
