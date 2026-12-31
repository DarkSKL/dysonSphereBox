package planet

// 文件职责：在避开水面、旧设施和矿点后验收实际铺地的陆脚。使用：地基掩码冻结后。
// 边界：只承认原版三级整平的核心范围，不把外圈的部分抬高当作完整支撑。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// checkFinalSupport 有铺格时先查整平下界，再核实际覆盖。没有新增格时原支撑保持不变。
func checkFinalSupport(ctx context.Context, req Request, cells reformCells, step float64) error {
	if req.groundPad == nil {
		return nil
	}
	covered := func(v galaxy.Vector) bool { return reformCoversVertex(v, cells, step) }
	check := func(p Position) bool {
		if len(cells) != 0 && req.reformedPad != nil {
			return req.reformedPad(p, covered)
		}
		return req.groundPad(p)
	}
	for i := range req.Objects {
		if i%1024 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		obj := &req.Objects[i]
		fit := nativeFactoryPadsFit(*obj, check)
		switch obj.Building.ItemID {
		case 2201:
			fit = check(obj.First)
		case 2104:
			// 星际塔与行星塔使用同样的八个陆脚，塔本身的原有地面选址判断仍须通过。
			fit = surfacePoints(obj.First, float64(obj.Building.Yaw), 0, nativeLandModels[[2]int16{2103, 49}].points, check)
		}
		if !fit {
			minePad := false
			for _, m := range req.mineCoverage {
				if m.BuildingIndex == i && m.FacilityID == int(obj.Building.ItemID) && len(m.VeinIDs) != 0 {
					minePad = true
					break
				}
			}
			return &Error{minePad: minePad, PlanetID: req.PlanetID, Item: int(obj.Building.ItemID), Module: obj.Module, Code: "PLANET_WATER", Message: fmt.Sprintf("建筑 %d 在实际地基铺设后仍缺少地面支撑，请避开保护区或调整布局", obj.Building.Index)}
		}
	}
	return nil
}

// reformCoversVertex 将顶点投回邻近地基行。近极区扩大经度搜索，按球面弦长筛查，支持赤道和日期线两侧。
func reformCoversVertex(v galaxy.Vector, cells reformCells, step float64) bool {
	if step <= 0 || len(cells) == 0 {
		return false
	}
	lat, lon := math.Atan2(v.Y, math.Hypot(v.X, v.Z)), math.Atan2(v.X, -v.Z)
	const maxDist2 = 8.
	const radius = 200.
	angle := 2 * math.Asin(math.Sqrt(maxDist2)/(2*radius))
	low, high := int(math.Floor((lat-angle)/step)), int(math.Floor((lat+angle)/step))
	for line := max(-250, low); line <= min(249, high); line++ {
		y := line
		if line < 0 {
			y = 249 - line
		}
		phi := (float64(line) + .5) * step
		band := min(49, int(math.Abs(float64(line)+.5)/5))
		segment, err := geometry.LongitudeSegmentsAtGrid(band*5+1, geometry.Vanilla200)
		if err != nil || segment < 1 {
			continue
		}
		width := segment * 5
		unit := 2 * math.Pi / float64(width)
		mid := int(math.Floor(lon / unit))
		reach := min(width/2+1, int(math.Ceil(angle/(unit*max(.0001, math.Cos(phi)))))*2+1)
		for j := mid - reach; j <= mid+reach; j++ {
			x := (j%width + width) % width
			if x >= width/2 {
				x = width/2 + (width - 1 - x)
			}
			if !cells.contains([2]int{x, y}) {
				continue
			}
			theta := (float64(j) + .5) * unit
			sin, cos := math.Sincos(phi)
			dx, dy, dz := v.X-cos*math.Sin(theta), v.Y-sin, v.Z+cos*math.Cos(theta)
			if radius*radius*(dx*dx+dy*dy+dz*dz) <= maxDist2 {
				return true
			}
		}
	}
	return false
}
