package main

// 文件职责：用解码区域和原生纬带核对建造位置。使用：平面或球面蓝图发布后验收。边界：只检查请求授权的建造区域和编码坐标。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/geometry"
)

// verifySurface 职责：把球面建议落点与解码的原生 Area 对齐。使用：按规范化请求检查坐标和选区。边界：建筑归属按编码计数，原生根区可包含跨纬带建筑及空过渡区。
func verifySurface(document blueprint.Document, result build.Result, layout *build.SurfaceLayout) error {
	plan := result.SurfacePlan
	if layout == nil {
		if plan != nil || len(document.Areas) != 1 || document.PrimaryAreaIndex != 0 ||
			document.Areas[0].ParentIndex != -1 || document.Areas[0].AreaSegments != 200 {
			return fmt.Errorf("平面请求的区域记录或球面计划异常")
		}
		for _, building := range document.Buildings {
			if building.AreaIndex != 0 {
				return fmt.Errorf("平面建筑 %d 引用了不存在的区域", building.Index)
			}
		}
		return nil
	}
	if plan == nil || plan.Mode != layout.Mode || plan.GridSegment != layout.GridSegment ||
		plan.LatitudeZone != layout.LatitudeZone || len(plan.Bands) != len(document.Areas) ||
		!plan.BeltConnectionsChecked || !plan.StaticCollidersChecked ||
		plan.ColliderGameVersion != result.RuleAudit.Profile.GameVersion || plan.PlacementStatus != "partial" {
		return fmt.Errorf("球面计划缺失、与请求纬区不匹配或缺少几何核验")
	}
	primary := plan.PrimaryAreaIndex
	if primary < 0 || primary >= len(document.Areas) || int(document.PrimaryAreaIndex) != primary ||
		document.Areas[primary].ParentIndex != -1 || plan.LayoutWidth <= 0 || plan.LayoutHeight <= 0 {
		return fmt.Errorf("球面主区域或布局尺寸异常")
	}
	anchor := plan.AnchorLatitudeGrid
	segments, err := geometry.LongitudeSegmentsAtGrid(anchor, geometry.Vanilla200)
	degrees := float64(anchor) * 360 / float64(layout.GridSegment*5)
	if err != nil || anchor != plan.SelectedLatitudeGrid || anchor != plan.Bands[primary].MinLatitudeGrid ||
		plan.ShiftedGridRows != anchor-plan.PreferredLatitudeGrid || plan.LongitudeSegments != segments ||
		plan.RingGridCells != segments*5 || !(math.Abs(plan.LatitudeDegrees-degrees) < 1e-7) {
		return fmt.Errorf("球面主区域锚点或环向容量不一致")
	}
	if low, high := plan.SafeLatitudeMinDegrees, plan.SafeLatitudeMaxDegrees; low != nil || high != nil {
		if low == nil || high == nil || !(*low >= -90 && *low <= degrees+1e-7 && *high >= degrees-1e-7 && *high <= 90 && *low <= *high) {
			return fmt.Errorf("球面安全纬度范围无效或未包含最终锚点")
		}
	}
	buildingsPerArea := make([]int, len(document.Areas))
	for _, building := range document.Buildings {
		area := int(building.AreaIndex)
		if area < 0 || area >= len(document.Areas) {
			return fmt.Errorf("建筑 %d 引用了不存在的球面区域 %d", building.Index, area)
		}
		buildingsPerArea[area]++
	}
	limit := layout.GridSegment * 5 / 4
	for i, band := range plan.Bands {
		area := document.Areas[i]
		if band.AreaIndex != i || band.BuildingCount != buildingsPerArea[i] ||
			band.LongitudeSegments != int(area.AreaSegments) || int(area.Width) > band.LongitudeSegments*5 ||
			band.MinLatitudeGrid < -limit || band.MaxLatitudeGrid > limit ||
			band.MaxLatitudeGrid-band.MinLatitudeGrid+1 != int(area.Height) {
			return fmt.Errorf("球面区域 %d 的纬带、尺寸或建筑归属不符", i)
		}
		if i != primary {
			parent := int(area.ParentIndex)
			if parent < 0 || parent >= len(plan.Bands) || (i < primary && (parent <= i || parent > primary)) ||
				(i > primary && (parent >= i || parent < primary)) ||
				band.MinLatitudeGrid != plan.Bands[parent].MinLatitudeGrid+int(area.AnchorLocalOffsetY) {
				return fmt.Errorf("球面区域 %d 与其父区域的纬度偏移不符", i)
			}
		}
		for grid := band.MinLatitudeGrid; grid <= band.MaxLatitudeGrid; grid++ {
			actual, err := geometry.LongitudeSegmentsAtGrid(grid, geometry.Vanilla200)
			if err != nil || actual != band.LongitudeSegments {
				return fmt.Errorf("球面区域 %d 在纬度格 %d 超出原生经度段", i, grid)
			}
		}
	}
	if layout.LatitudeZone != "" {
		return verifyLatitudeZone(layout, plan)
	}
	if plan.PreferredLatitudeGrid != layout.LatitudeGridIndex ||
		(layout.Mode == "explicitTropic" && !layout.ExpandAdjacent && (anchor != layout.LatitudeGridIndex || len(plan.Bands) != 1)) {
		return fmt.Errorf("球面推荐纬度与无命名选区的锚点请求不符")
	}
	return nil
}

// verifyLatitudeZone 职责：核对命名纬区的原生范围与授权扩展。使用：球面 Area 已核实后。边界：允许极区原生子环作首选锚点，实际窗口与静态建造盒由生成器逐项证明。
func verifyLatitudeZone(layout *build.SurfaceLayout, plan *build.SurfacePlan) error {
	key := layout.LatitudeZone
	// 公开选项沿用部分旧键；规范化入口也接受对应的档位键。
	switch key {
	case "ring1-center":
		key = "equator"
	case "ring1-north":
		key = "equator-north"
	case "ring1-south":
		key = "equator-south"
	case "ring2-north-north":
		key = "north-mid"
	case "ring2-south-south":
		key = "south-mid"
	case "ring3-north-north":
		key = "north-high"
	case "ring3-south-south":
		key = "south-high"
	}
	for _, option := range build.DensityLatitudeOptions() {
		if option.Value != key {
			continue
		}
		step := 360 / float64(layout.GridSegment*5)
		south := int(math.Round(option.LatitudeLow/step + .5))
		north := int(math.Round(option.LatitudeHigh/step - .5))
		preferred := plan.PreferredLatitudeGrid
		if plan.LatitudeZoneLabel == "" || plan.PlacementHint == "" ||
			preferred < south || preferred > north || (option.Tier != 5 && preferred != layout.LatitudeGridIndex) {
			return fmt.Errorf("球面首选纬度或放置提示与纬区 %s 不符", layout.LatitudeZone)
		}
		low, high := south, north
		if layout.ExpandAdjacent {
			// 已发布计划不含候选扩展深度。核对最宽公开工作流许可，具体深度仍以候选终检为准。
			switch option.Position {
			case "south":
				high = max(north, south+111, adjacentLatitudeLimit(north, 1))
			case "north":
				low = min(south, north-111, adjacentLatitudeLimit(south, -1))
			default:
				center := (south + north) / 2
				low = min(south, center-56, adjacentLatitudeLimit(south, -1))
				high = max(north, center+55, adjacentLatitudeLimit(north, 1))
			}
			poleMargin := layout.GridSegment*5/4 - 3
			low, high = min(south, max(-poleMargin, low)), max(north, min(poleMargin, high))
		}
		first, last := plan.Bands[0].MinLatitudeGrid, plan.Bands[0].MaxLatitudeGrid
		for _, band := range plan.Bands {
			if band.MinLatitudeGrid < low || band.MaxLatitudeGrid > high {
				return fmt.Errorf("区域 %d 超出纬区 %s 及其扩展许可", band.AreaIndex, layout.LatitudeZone)
			}
			first, last = min(first, band.MinLatitudeGrid), max(last, band.MaxLatitudeGrid)
		}
		if first > north || last < south {
			return fmt.Errorf("实际布局完全离开了所选纬区 %s", layout.LatitudeZone)
		}
		return nil
	}
	return fmt.Errorf("缺少纬区 %s 的公开范围", layout.LatitudeZone)
}

// adjacentLatitudeLimit 职责：从选区边缘走过最多三条相邻原生纬带。使用：回归复核扩展范围的外界。边界：调用者传入原生边界与向北或向南的单位步长。
func adjacentLatitudeLimit(edge, direction int) int {
	segments, _ := geometry.LongitudeSegmentsAtGrid(edge, geometry.Vanilla200)
	bands := 0
	for next := edge + direction; next > -250 && next < 250; next += direction {
		current, _ := geometry.LongitudeSegmentsAtGrid(next, geometry.Vanilla200)
		if current != segments {
			bands++
			if bands > 3 {
				break
			}
			segments = current
		}
		edge = next
	}
	return edge
}
