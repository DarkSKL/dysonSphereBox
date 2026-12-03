package industryplan

// 职责：以互斥候选组计算风力和地热的纯格网设备上界；使用：自动电源比较。
// 边界：不计地形和已有建筑，不代表已放置的设备数或任何必然可施工容量。

import (
	"math"
	"sync"

	"DysonSphereBox/helper/blueprint/build/geometry"
)

// PowerGridLatitudeLimit 是能源固定选址纬圈允许的最大纬格绝对值。
const PowerGridLatitudeLimit = 210

// PowerGridLatitudeStride 是相邻能源选址纬圈之间的纬格距离。
const PowerGridLatitudeStride = 10

// PowerGridLongitudeStride 是每个能源选址纬圈内的经格步进。
const PowerGridLongitudeStride = 5

// WindTurbineSpacing 是同类风力涡轮发电机在世界坐标中的原版最小间距。
const WindTurbineSpacing = 10.5

// GeothermalPlantSpacing 是同类地热发电站在世界坐标中的原版最小间距。
const GeothermalPlantSpacing = 12.0

// powerGridUpperBounds 在第一次需要时按真实网格计算，之后为常量级查询。
var powerGridUpperBounds = sync.OnceValue(buildPowerGridUpperBounds)

// PowerGridCapacityUpperBound 返回支持该固定选址网格的设备数量的严格上界。
func PowerGridCapacityUpperBound(facility int) (int, bool) {
	if facility != 2203 && facility != 2213 {
		return 0, false
	}
	bounds := powerGridUpperBounds()
	if facility == 2203 {
		return bounds[0], bounds[0] > 0
	}
	return bounds[1], bounds[1] > 0
}

// buildPowerGridUpperBounds 用与落位相同的 float32 网格和世界坐标枚举各纬圈。
func buildPowerGridUpperBounds() [2]int {
	var bounds [2]int
	pitch, err := geometry.LatitudeStep32(geometry.Vanilla200)
	if err != nil {
		return [2]int{}
	}
	for row := -PowerGridLatitudeLimit; row <= PowerGridLatitudeLimit; row += PowerGridLatitudeStride {
		latitude := geometry.Radians(float64(float32(row) * float32(pitch)))
		step, err := geometry.PasteLongitudeStep32(latitude, geometry.Vanilla200)
		if err != nil {
			return [2]int{}
		}
		width := int(math.Round(2 * math.Pi / float64(step)))
		points := make([]geometry.WorldPoint, 0, (width+PowerGridLongitudeStride-1)/PowerGridLongitudeStride)
		for col := 0; col < width; col += PowerGridLongitudeStride {
			p, err := geometry.SurfaceToWorld32(geometry.SurfacePosition{
				Frame: geometry.PlanetWorldFrame(), Latitude: latitude, Longitude: geometry.Radians(float64(col) * float64(step)),
			})
			if err != nil {
				return [2]int{}
			}
			points = append(points, p)
		}
		bounds[0] += powerGridRingUpperBound(points, WindTurbineSpacing)
		bounds[1] += powerGridRingUpperBound(points, GeothermalPlantSpacing)
	}
	return bounds
}

// powerGridRingUpperBound 分割为不相交的单格、互斥对或三元组；每组任意两点严格小于间距，最多建一台。
func powerGridRingUpperBound(row []geometry.WorldPoint, minimum float64) int {
	groups := 0
	for len(row) > 0 {
		members := 1
		for members < min(3, len(row)) {
			next := row[members]
			allConflict := true
			for _, prior := range row[:members] {
				x, y, z := float64(prior.X)-float64(next.X), float64(prior.Y)-float64(next.Y), float64(prior.Z)-float64(next.Z)
				if !(math.Hypot(math.Hypot(x, y), z) < minimum) {
					allConflict = false
					break
				}
			}
			if !allConflict {
				break
			}
			members++
		}
		groups++
		row = row[members:]
	}
	return groups
}
