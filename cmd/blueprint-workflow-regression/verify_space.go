package main

// 文件职责：从发布坐标独立统计占地与矩形利用率。使用：跨模式布局回归。边界：按区域使用保守格网投影，物理包络由形状检查核验。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/quant"
)

// verifiedGridLayout 职责：记录逐区占地的可比较汇总。使用：配对分析布局。边界：面积按各区编码坐标计格，多区面积相加，不折算测地面积。
type verifiedGridLayout struct {
	// Areas 职责：列出所有编码区域和各区实际占地。使用：多区对照。边界：空过渡区实际面积为零。
	Areas []verifiedAreaRectangle `json:"areas"`
	// EnvelopeWidthGrid、EnvelopeHeightGrid 职责：记录实际占地的紧致矩形。使用：只有一个有建筑的编码区域时。边界：多个有建筑的区域时缺省。
	EnvelopeWidthGrid  int `json:"envelopeWidthGrid,omitempty"`
	EnvelopeHeightGrid int `json:"envelopeHeightGrid,omitempty"`
	// ProjectedAreaGrid2、RectangleAreaGrid2 职责：汇总占用格并集及各区紧致矩形面积。使用：计算矩形利用率。边界：叠层投影只计一次。
	ProjectedAreaGrid2 int `json:"projectedAreaGrid2"`
	RectangleAreaGrid2 int `json:"rectangleAreaGrid2"`
	// RectangleUtilization 职责：返回投影面积除以紧致矩形面积之和。使用：分析实际留白。边界：空过渡区不贡献紧致矩形。
	RectangleUtilization float64 `json:"rectangleUtilization"`
	// EncodedUtilization 职责：记录投影面积相对于声明区域面积之和的比值。使用：核对既有统计。边界：保守轮廓和根区跨纬带时此比值可大于一。
	EncodedUtilization float64 `json:"encodedUtilization"`
}

// verifiedAreaRectangle 职责：记录单 Area 声明尺寸和实际投影矩形。使用：识别空过渡区与根坐标跨纬带。边界：实际尺寸按编码坐标归属。
type verifiedAreaRectangle struct {
	// AreaIndex、EncodedWidthGrid、EncodedHeightGrid 职责：对应解码 Area。使用：追溯编码矩形。边界：主区记录可跨子环。
	AreaIndex         int `json:"areaIndex"`
	EncodedWidthGrid  int `json:"encodedWidthGrid"`
	EncodedHeightGrid int `json:"encodedHeightGrid"`
	// MinGridX、MinGridY、WidthGrid、HeightGrid 职责：保存占地矩形起点和尺寸。使用：分析留白。边界：空区尺寸均为零。
	MinGridX   int `json:"minGridX"`
	MinGridY   int `json:"minGridY"`
	WidthGrid  int `json:"widthGrid"`
	HeightGrid int `json:"heightGrid"`
	// ProjectedAreaGrid2、FixedFootprintAreaGrid2 职责：统计含运输和仅固定设施的投影并集。使用：区分带臂与建筑占地。边界：固定设施为总投影的子集。
	ProjectedAreaGrid2      int `json:"projectedAreaGrid2"`
	FixedFootprintAreaGrid2 int `json:"fixedFootprintAreaGrid2"`
}

// verifyGridLayout 职责：以实际解码坐标重算占地并校验生效的形状规则。使用：区域和纬带核对后。边界：沿用统计的保守格网轮廓，物理形状使用同一获选方案的冻结策略。
// 逻辑流：1. 校验端点范围 => 2. 按编码区域求含带臂/仅固定设施的格网并集和紧致矩形 => 3. 对照发布面积及形状达标值。
func verifyGridLayout(document blueprint.Document, result build.Result, row *caseResult) error {
	grid := verifiedGridLayout{Areas: make([]verifiedAreaRectangle, len(document.Areas))}
	occupied := make([]map[[2]int]bool, len(document.Areas))
	maxX, maxY := make([]int, len(document.Areas)), make([]int, len(document.Areas))
	for i, area := range document.Areas {
		grid.Areas[i] = verifiedAreaRectangle{AreaIndex: i, EncodedWidthGrid: int(area.Width), EncodedHeightGrid: int(area.Height)}
		occupied[i] = make(map[[2]int]bool)
	}
	// 原生根坐标将全部建筑编码在主区，随后的纬带仍有声明矩形但没有本地记录。
	// 只在这些子区连续且主区的声明宽度与整厂宽度相符时使用完整高度。
	rootHeight := 0
	if surface := result.SurfacePlan; surface != nil && len(surface.Bands) > 1 && surface.PrimaryAreaIndex == 0 &&
		surface.Bands[0].BuildingCount == len(document.Buildings) && surface.LayoutWidth == int(document.Areas[0].Width) &&
		surface.LayoutHeight == surface.Bands[len(surface.Bands)-1].MaxLatitudeGrid-surface.AnchorLatitudeGrid+1 {
		contiguous := true
		for i := 1; i < len(surface.Bands); i++ {
			contiguous = contiguous && surface.Bands[i].MinLatitudeGrid == surface.Bands[i-1].MaxLatitudeGrid+1
		}
		if contiguous {
			rootHeight = surface.LayoutHeight
		}
	}
	for _, building := range document.Buildings {
		i := int(building.AreaIndex)
		area := &grid.Areas[i]
		height := area.EncodedHeightGrid
		if i == 0 && rootHeight > 0 {
			height = rootHeight
		}
		for _, point := range [...]blueprint.Point{building.LocalOffset, building.LocalOffset2} {
			if !(point.X >= 0 && point.X <= float32(area.EncodedWidthGrid-1) && point.Y >= 0 && point.Y <= float32(height-1)) ||
				math.IsNaN(float64(point.Z)) || math.IsInf(float64(point.Z), 0) {
				return fmt.Errorf("建筑 %d 的发布坐标超出区域 %d 矩形或存在非有限值", building.Index, i)
			}
		}
		low, high := projectedFootprint(building)
		if len(occupied[i]) == 0 {
			area.MinGridX, area.MinGridY = low[0], low[1]
			maxX[i], maxY[i] = high[0], high[1]
		}
		area.MinGridX, area.MinGridY = min(area.MinGridX, low[0]), min(area.MinGridY, low[1])
		maxX[i], maxY[i] = max(maxX[i], high[0]), max(maxY[i], high[1])
		fixed := !(building.ItemID >= 2001 && building.ItemID <= 2003 || building.ItemID >= 2011 && building.ItemID <= 2014)
		for x := low[0]; x <= high[0]; x++ {
			for y := low[1]; y <= high[1]; y++ {
				cell := [2]int{x, y}
				occupied[i][cell] = occupied[i][cell] || fixed
			}
		}
	}
	activeAreas, fixedArea := 0, 0
	for i := range grid.Areas {
		area := &grid.Areas[i]
		area.ProjectedAreaGrid2 = len(occupied[i])
		if area.ProjectedAreaGrid2 == 0 {
			continue
		}
		for _, fixed := range occupied[i] {
			if fixed {
				area.FixedFootprintAreaGrid2++
			}
		}
		activeAreas++
		area.WidthGrid, area.HeightGrid = maxX[i]-area.MinGridX+1, maxY[i]-area.MinGridY+1
		grid.EnvelopeWidthGrid, grid.EnvelopeHeightGrid = area.WidthGrid, area.HeightGrid
		grid.ProjectedAreaGrid2 += area.ProjectedAreaGrid2
		grid.RectangleAreaGrid2 += area.WidthGrid * area.HeightGrid
		fixedArea += area.FixedFootprintAreaGrid2
	}
	if activeAreas != 1 {
		grid.EnvelopeWidthGrid, grid.EnvelopeHeightGrid = 0, 0
	}
	if fixedArea <= 0 || fixedArea > grid.ProjectedAreaGrid2 || grid.ProjectedAreaGrid2 > grid.RectangleAreaGrid2 ||
		float64(grid.ProjectedAreaGrid2) != row.OccupiedAreaGrid2 || float64(fixedArea) != row.BuildingFootprintAreaGrid2 {
		return fmt.Errorf("从最终坐标复算的投影面积 %d 或建筑占地 %d 与发布统计不符", grid.ProjectedAreaGrid2, fixedArea)
	}
	grid.RectangleUtilization = float64(grid.ProjectedAreaGrid2) / float64(grid.RectangleAreaGrid2)
	grid.EncodedUtilization = float64(grid.ProjectedAreaGrid2) / row.EnvelopeAreaGrid2
	row.GridLayout = &grid
	if !(math.Abs(result.Statistics.Space.Utilization-grid.EncodedUtilization) <= 1e-9) {
		return fmt.Errorf("编码矩形利用率与最终投影不一致")
	}
	metrics := result.LogisticsSummary.Metrics
	row.ShapeAspectLimit = buildcore.LayoutAspectLimit(metrics)
	accepted := buildcore.LayoutShapeAccepted(metrics)
	row.ShapeAccepted = &accepted
	if !accepted {
		return fmt.Errorf("物理包络长宽比 %.6g 未通过获选方案的形状上限 %.6g", metrics.EnvelopeAspectRatio, row.ShapeAspectLimit)
	}
	return nil
}

// projectedFootprint 职责：从编码实体独立推导统计口径的格网覆盖。使用：逐实体占地重算。边界：近似轮廓对齐生成器的统计口径，物理碰撞和旋转轮廓由终检证明。
func projectedFootprint(building blueprint.Building) (low, high [2]int) {
	var offsetLow, offsetHigh [2]float64
	switch building.ItemID {
	case 2103, 2104:
		offsetLow, offsetHigh = [2]float64{-3, -3}, [2]float64{3, 3}
	case 2101, 2020:
		offsetLow, offsetHigh = [2]float64{-2, -2}, [2]float64{2, 2}
	default:
		kind, _ := quant.MachineKind(int(building.ItemID))
		switch kind {
		case 1:
			offsetLow, offsetHigh = [2]float64{-1, -1}, [2]float64{1, 1}
		case 2, 6:
			offsetLow, offsetHigh = [2]float64{-2, -2}, [2]float64{2, 2}
		case 3:
			offsetLow, offsetHigh = [2]float64{-2, -1}, [2]float64{3, 1}
		case 4:
			offsetLow, offsetHigh = [2]float64{-3, -1}, [2]float64{3, 2}
		case 5:
			offsetLow, offsetHigh = [2]float64{-4, -2}, [2]float64{3, 2}
		}
	}
	first := [2]float64{float64(building.LocalOffset.X), float64(building.LocalOffset.Y)}
	second := [2]float64{float64(building.LocalOffset2.X), float64(building.LocalOffset2.Y)}
	for axis := range first {
		low[axis] = int(math.Floor(min(first[axis]+offsetLow[axis], second[axis])))
		high[axis] = int(math.Floor(max(first[axis]+offsetHigh[axis], second[axis])))
	}
	return low, high
}
