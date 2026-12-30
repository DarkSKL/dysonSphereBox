package build

// 文件职责：按真实塔距、单元尺寸和可用纬向高度编排独立的平行生产排。
// 使用：大批量、单一物料进出、已逐塔闭合的产线。边界：只给出候选位置，不代替最终球面验证。

import (
	"context"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/contract"
)

// singleBandStationField 职责：限制整塔装箱的扩展范围。使用：单塔选择和候选装配共用。
// 边界：普通模式仅试自动选区，密铺仅试明确指定的赤道主区。扩带和紧凑塔内接线仍保留原搜索。
func singleBandStationField(input *PreparedInput) bool {
	if input == nil || input.geometry.Strategy != "strict" {
		return false
	}
	r := input.request
	l := r.SurfaceLayout
	if (r.Mode != 3 && r.Mode != 4) || l == nil || l.polarRoot || l.GridSegment != defaultSurfaceGridSegment || r.search == nil || r.search.LargeLayoutThreshold < 1 || len(r.productions) != 1 {
		return false
	}
	p := r.productions[0]
	if p.MachineType != 1 || p.MachineCount < 1 {
		return false
	}
	// 一对相向机排可共用成品带。以实际机排规模切换，避免对小厂多建分散的物流塔。
	scale := p.MachineCount / r.search.LargeLayoutThreshold
	switch r.Density {
	case densityDense:
		return scale >= 4 && l.Mode == "explicitTropic" && l.LatitudeZone == "equator"
	case densityStandard:
		return scale >= 2 && l.Mode == "autoTropic" && l.LatitudeZone == ""
	}
	return false
}

// staggeredStationRows 职责：为错位较小的排优先分配多出的一列。使用：给定总数、行数和塔距周期。边界：任意两排行长最多相差一座塔。
func staggeredStationRows(count, rows, period int) []int {
	counts := make([]int, rows)
	remainder := count % rows
	for phase := 0; phase < period; phase++ {
		for r := phase; r < rows; r += period {
			counts[r] = count / rows
			if remainder > 0 {
				counts[r]++
				remainder--
			}
		}
	}
	return counts
}

// planStationField 职责：将等长四排的整塔外框转换为固定半宽，沿用同一错位求解器。使用：不调整实际行长的备用布局。边界：预排位置仍由最终几何复核。
func planStationField(ctx context.Context, count int, width, height float64, station int16, shape LayoutShapePolicy) ([]vector, bool) {
	p := stationFieldProfile{reach: []float64{width / 2}, height: height}
	tiles := p.fitStationField(ctx, count, 0, station, shape, 2)
	if len(tiles) == 0 {
		return nil, false
	}
	centers := make([]vector, len(tiles))
	for i, cell := range tiles {
		centers[i] = cell.center
	}
	return centers, true
}

// assembleFittedBanks 职责：在装配前确定各塔两面的机器数，减少错位排在矩形两侧留下的空地。
// 使用：闭合的单工序塔组。边界：精确份额、出口满负荷、供电及塔间净距逐一复核。不适用时保留等长整塔。
// 逻辑流：1. 用同一满载上限计算每排可放台数 => 2. 由真实轨道轮廓确定分列和朝向 => 3. 留出供电候选并按物料边落位。
func (b *builder) assembleFittedBanks(ctx context.Context, input *PreparedInput, config contract.StationConfig, towers int) error {
	p := input.request.productions[0]
	facts, err := loadAssemblyFacts()
	if err != nil {
		return err
	}
	conf := facts.geometry[p.MachineType]
	rail, err := b.stationRailGeometry(p.MachineType, conf, true)
	if err != nil {
		return err
	}
	recipe, err := datasetRecipeForProduction(input.dataset, p)
	if err != nil {
		return err
	}
	limit := stationRowCapacity(p.MachineCount, b.setting.productionRowLimit(p.MachineType), p.facts.ConfiguredGrossInputs[recipe.Items[0]], p.facts.ConfiguredGrossOutputs[recipe.Results[0]], b.logistics.beltCapacity)
	if limit < 2 {
		return &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: "单排满负荷毛流不满足整塔分组"}
	}
	spare := 4*towers*limit - p.MachineCount
	tiles := rail.profile(conf, limit).fitStationField(ctx, towers, spare, int16(config.StationID), *b.policy.shape, 1)
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(tiles) != towers {
		return &blueprint.Error{Code: "GEN_I_DENSITY_EQUIVALENT", Message: "本带无法按两侧余量错位缩排，保留等长整塔候选"}
	}
	// 各塔的可用电位受相邻机排和物流口共同限制，由约束求解器统一安排。
	b.connectedGlobalPower = true
	units := make([]denseSpatialUnit, 0, towers)
	for _, tile := range tiles {
		if err := ctx.Err(); err != nil {
			return err
		}
		begin := len(b.all)
		rows, err := b.planStationBankTransport(input, tile.rows)
		if err != nil {
			return err
		}
		block, err := b.directBoundaryUnits(ctx, rows)
		if err != nil {
			return err
		}
		shift(block[0].entities, tile.center.x, tile.center.y, 0)
		units = append(units, block[0])
		b.surfaceBlocks = append(b.surfaceBlocks, surfaceBlockRange{begin: begin, end: len(b.all)})
	}
	return b.placePolarUnitFrames(ctx, units)
}
