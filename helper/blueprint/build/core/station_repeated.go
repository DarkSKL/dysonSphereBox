package build

// 文件职责：按每塔四排的实际出口容量，把单工序大厂拆成独立闭合的塔块。
// 使用：单塔无法覆盖的整行候选。边界：不改变配方、档位、供需和纬带，沿用公共物流及球面验证。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint/build/contract"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// repeatedStationCount 职责：为单塔之外的大厂求整塔数量。使用：单进单出、独立外供和成品边。边界：窄纬、叠层与混带继续用原有布局。
// 逻辑流：1. 限定请求和规范边 => 2. 单行独立进料，同侧两行共用一条满毛流出料带 => 3. 向上取整至完整塔组。
func repeatedStationCount(input *PreparedInput, recipe quant.Recipe, rows int) (int, bool) {
	req := input.request
	// 一条普通独立行有进出两个需全场接线的端点。两项都达到大厂阈值才值得以额外塔数换取局部装配。
	s := req.Setting
	p := req.productions[0]
	if req.Mode != 3 && req.Mode != 4 || s.StationInputPilerLevel > 1 || s.RequestStationWarpers ||
		req.search == nil || req.search.LargeLayoutThreshold < 1 || p.facts == nil || !stationGroundModuleZone(input) {
		return 0, false
	}
	ordinary := req.Density == densityStandard && min(p.MachineCount, 2*rows) >= req.search.LargeLayoutThreshold
	if !ordinary && !singleBandStationField(input) {
		return 0, false
	}
	if _, _, ok := stationBankStackEdges(input, recipe); !ok {
		return 0, false
	}
	capacity, err := transport.BeltCapacityRat(s.BeltLv)
	if err != nil {
		return 0, false
	}
	in, out := p.facts.ConfiguredGrossInputs[recipe.Items[0]], p.facts.ConfiguredGrossOutputs[recipe.Results[0]]
	return stationCountForGross(p.MachineCount, s.productionRowLimit(p.MachineType), in, out, capacity)
}

// stationCountForGross 职责：按整机配置毛流保留单带安全余量。使用：计算最少完整塔数。边界：每塔两面，单面两行，不生成空排或突破用户行长。
func stationCountForGross(machines, limit int, in, out, capacity materialRate) (int, bool) {
	size := stationRowCapacity(machines, limit, in, out, capacity)
	if size < 2 {
		return 0, false
	}
	n := (machines-1)/size/4 + 1
	return n, n > 1 && n <= machines/4
}

// stationRowCapacity 职责：求一排同时满足独立入料和双排共用出料的台数。使用：塔数量和现场排布共享。边界：满毛流留足余量。
func stationRowCapacity(machines, limit int, in, out, capacity materialRate) int {
	if machines < 1 || !exact.IsPositive(in) || !exact.IsPositive(out) || !exact.IsPositive(capacity) {
		return 0
	}
	allowed := exact.Mul(directReserveCapacity(capacity), exact.Int(int64(machines)))
	return min(limit, rateFloorCount(exact.MustQuo(allowed, in)), rateFloorCount(exact.MustQuo(allowed, out))/2)
}

// stationBlockRows 职责：将全部机器均分到已证实容量的各整塔。使用：按零基序号取一塔四排。边界：长短排仅差一台，不舍弃尾数。
func stationBlockRows(machines, towers, index int) (counts [4]int) {
	rows := towers * len(counts)
	for i := range counts {
		counts[i] = machines / rows
		if index*len(counts)+i < machines%rows {
			counts[i]++
		}
	}
	return counts
}

// assembleRepeatedStation 职责：复用已有单塔端口、机器行和路线证明。使用：大厂局部闭合候选。边界：每座塔只读取本组的规范运输份额。
// 逻辑流：1. 均分整数行 => 2. 按单塔切片建立独立塔块 => 3. 登记真实跨带分区并整体移位。
func (b *builder) assembleRepeatedStation(ctx context.Context, input *PreparedInput, config contract.StationConfig, towers int) error {
	machines := input.request.productions[0].MachineCount
	compact := singleBandStationField(input)
	units := make([]denseSpatialUnit, 0, towers)
	width, height := 0., 0.
	for i := 0; i < towers; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		begin := len(b.all)
		rows, err := b.planStationBankTransport(input, stationBlockRows(machines, towers, i))
		if err != nil {
			return err
		}
		block, err := b.directBoundaryUnits(ctx, rows)
		if err != nil {
			return err
		}
		lo, hi := bounds(block[0].entities)
		if compact {
			width = max(width, math.Ceil(hi.x-lo.x+1))
			height = max(height, math.Ceil(hi.y-lo.y+1))
		} else {
			width = math.Max(width, math.Ceil(hi.x)-math.Floor(lo.x)+2)
			height = math.Max(height, math.Ceil(hi.y)-math.Floor(lo.y)+2)
		}
		units = append(units, block[0])
		b.surfaceBlocks = append(b.surfaceBlocks, surfaceBlockRange{begin: begin, end: len(b.all)})
	}
	if compact {
		// 普通机排没有密铺预留的列间电塔位，左右端各多留一格供电净空。
		if input.request.Density == densityStandard {
			width += 2
		}
		if grid, ok := planStationField(ctx, towers, width, height, int16(config.StationID), *b.policy.shape); ok {
			for i, u := range units {
				shift(u.entities, grid[i].x, grid[i].y, 0)
			}
			return b.placePolarUnitFrames(ctx, units)
		}
		// 无合适的单带紧凑网格时，仍给普通整列和原生装箱保留网格间隙。
		width += 2
		height += 2
	}
	cols, width, step, offset := stationBlockGrid(ctx, towers, width, height, int16(config.StationID), *b.policy.shape)
	for i, u := range units {
		x, y := i%cols, i/cols
		shift(u.entities, width*(float64(x)+.5)+float64(y%2)*offset, step*(float64(y)+.5), 0)
	}
	return b.placePolarUnitFrames(ctx, units)
}

// stationBlockGrid 职责：比较不跨纬带的整列装箱与多区底稿。使用：长边水平相邻，奇偶行塔位交错。边界：预留净距只用于排位，实际距离以最终球面检测为准。
// 逻辑流：1. 同列隔行塔距决定最小行距 => 2. 两塔各留一格平面误差，按勾股关系求错位 => 3. 单带能放下时按公共形状策略选列数。
func stationBlockGrid(ctx context.Context, count int, width, height float64, station int16, shape LayoutShapePolicy) (int, float64, float64, float64) {
	clearance := math.Sqrt(float64(surfaceStationDistanceLimit(station, station)))
	step := max(height, math.Ceil(clearance/(2*planarGridLength)))
	pitch := math.Ceil(clearance/planarGridLength) + 2
	offset := math.Ceil(math.Sqrt(max(0, pitch*pitch-step*step)))
	// 短排的相邻两列同样保留斜向塔距，避免下行挤到上一行下一列塔的正下方。
	width = max(width, 2*offset, math.Ceil(clearance/stationFieldGridMetres(ctx)))
	limit := 0.
	for _, band := range surfaceLatitudeBands(defaultSurfaceGridSegment) {
		if band.low <= 0 && band.high >= 0 {
			limit = denseLatitudeHeightLimit(ctx, float64(band.high-band.low+1))
			break
		}
	}
	best := max(1, int(math.Round(math.Sqrt(float64(count)*step/width))))
	score := math.Inf(1)
	for cols := 1; cols <= count; cols++ {
		w, h := float64(cols)*width+offset, float64((count-1)/cols+1)*step
		if w > h*shape.MaxAspect {
			break
		}
		if h > limit || h > w*shape.MaxAspect {
			continue
		}
		cost := layoutShapeCost(shape.PreferredAspect, w*h, max(w, h)/min(w, h))
		if cost < score {
			best, score = cols, cost
		}
	}
	return best, width, step, offset
}
