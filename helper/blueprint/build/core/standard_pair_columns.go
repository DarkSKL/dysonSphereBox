package build

// 文件职责：沿真实进出口列组织独立相向排，使相邻列的出货带投影错开。
// 使用：普通直连中整列超出长条形比例时，先在当前装箱高度内寻找分栏方案。
// 边界：每排只有一条输入和一条生产输出，交付仍按真实容量合流，整行实体只能平移。内部供料、混带、缓存及原生窗口不参与。

import (
	"context"
	"math"
)

// standardPairTrial 职责：保存原单列试排结果。使用：复用行轮廓和真实净距。边界：试摆期间不移动实体，不能跨候选保存。
type standardPairTrial struct {
	// delta 职责：记录单列实测位移。使用：单列高度与回退。边界：不提前写回生产排。
	delta vector
	// low、high 职责：保存原始局部范围。使用：对齐真实进出口。边界：不包含试摆平移。
	low, high vector
	// contour 职责：保存静态建造盒和皮带轮廓。使用：按不同平移重查冲突。边界：完整验收仍检查最终接驳。
	contour packingContour
}

// standardPairGrid 职责：保存单个实物行阵的步距和每列行数。使用：比较外框和端口距离后统一落位。边界：不足一列的尾行不补实体。
type standardPairGrid struct {
	// columns、rows 职责：描述已启用的列和每列最多放置的独立机排数。使用：按原序定位。边界：不跨列借用带头。
	columns, rows int
	// pitch、step、spread 职责：保存相邻原料接头列距、同列交付接头行距和错位范围。使用：整行平移。边界：均为原生整数格距。
	pitch, step, spread int
}

// offset 职责：按列均分一个步距内的整数出货槽。使用：计算每排基准位置。边界：同列行距不变，列数不能超过可用槽数。
func (grid standardPairGrid) offset(i int) (int, int) {
	col, row := i/grid.rows, i%grid.rows
	return col * grid.pitch, row*grid.step + col*grid.spread/grid.columns
}

// standardPairStrip 职责：汇总全列真实试摆的尺寸。使用：先保护可接受的单列，再按机排间有效步距分栏。边界：包络高度不是交错后的行距。
type standardPairStrip struct {
	// n、step、block 职责：保存实物行数、相邻行接头的最大步距及独立行的最大高度。使用：分栏高度试算。边界：不拆分余排。
	n, step, block int
	// width、height 职责：记录原有连续单列的完整物理格范围。使用：试判长宽比。边界：不直接参与最终形状验收。
	width, height float64
	// capacity 职责：保存单区域球面补电可用的最长纬带。使用：初步判定连续单列能否装入。边界：零值不另加限高。
	capacity int
}

// layout 职责：从相向行的实际包络和厂界接入空间推导分栏规格。使用：同一批完整容量组共用步距。
// 边界：已经满足连续长条比例和单区要求的单列不重排。纬向预算、交付地面槽或长宽比不够时交回原装箱。
// 逻辑流：1. 保留可用单列 => 2. 仅试有独立交付槽的列数 => 3. 用外框与两条西向带的接入长度择优。
func (strip standardPairStrip) layout(limit float64, policy *LayoutShapePolicy) (standardPairGrid, bool) {
	// 原单列预留三格地面交接。分栏保留七格多层厂界，列间留三格给独立带头和缓坡过渡。
	const ground, layered, gap = 3, 7, 3
	if policy == nil || strip.n < 2 || !(strip.width >= 1) || !(strip.height > 0) || strip.block < 2 || strip.step < 2 || !(limit > 0) {
		return standardPairGrid{}, false
	}
	if math.IsInf(strip.width, 0) || math.IsInf(strip.height, 0) || !validLayoutAspectLimit(policy.MaxAspect) {
		return standardPairGrid{}, false
	}
	fits := strip.capacity == 0 || math.Ceil(strip.height) <= float64(strip.capacity)
	if fits && strip.height <= (strip.width+ground)*max(policy.MaxAspect, policy.UniformStripAspect) {
		return standardPairGrid{}, false
	}
	if strip.capacity > 0 {
		limit = min(limit, float64(strip.capacity))
	}
	n, pitch := strip.n, int(math.Ceil(strip.width))+gap
	score := math.Inf(1)
	var best standardPairGrid
	for cols := 2; cols <= min(n, strip.step); cols++ {
		rows := (n + cols - 1) / cols
		if (n-1)/rows+1 != cols {
			continue
		}
		grid := standardPairGrid{columns: cols, rows: rows, pitch: pitch, step: strip.step, spread: strip.step}
		last := (n/rows)*rows - 1
		_, top := grid.offset(last)
		// 若均分行距刚好超出本轮装箱高度，仅收紧不同列之间的错位，不缩短同列行距。
		for float64(top+strip.block) > limit && grid.spread > cols {
			grid.spread--
			_, top = grid.offset(last)
		}
		w, h := cols*pitch+layered-gap, top+strip.block
		if float64(h) > limit || h < n {
			continue
		}
		aspect := float64(max(w, h)) / float64(min(w, h))
		if aspect > policy.MaxAspect {
			continue
		}
		// 每个完整西向接头贡献一条原料带和一条成品带。末列只统计真实行数。
		wire := 2 * pitch * (rows*(cols-1)*(cols-2)/2 + (cols-1)*(n-rows*(cols-1)))
		cost := layoutShapeCost(policy.PreferredAspect, float64(w*h), aspect) + float64(wire)*policy.PackingWireWeight
		if cost < score {
			score, best = cost, grid
		}
	}
	return best, best.columns > 0
}

// placeStandardPairColumns 职责：将标准双面独立行原样移入整齐且相互错开的进出料列。使用：已排除内部供需的普通双面候选。
// 边界：只处理同一工序的完整独立进出口。任何轮廓冲突或取消都不留下部分位移。
// 逻辑流：1. 核对单行供需身份并测量真实带头相对范围 => 2. 比选列距和高度 => 3. 独立试摆所有实体，全部通过后提交。
func (b *builder) placeStandardPairColumns(ctx context.Context, units []denseSpatialUnit, single []standardPairTrial, limit float64, layout *SurfaceLayout) (bool, error) {
	if len(units) < 2 || len(units) != len(single) || b.logistics == nil || b.policy == nil || b.policy.mode != 1 || b.policy.density != densityStandard || b.policy.separateBelts || b.directBoundaryUnits != nil ||
		b.setting.UseMixed || b.setting.EnableIntermediateBuffer || b.setting.EnableFlowMonitor || b.polarFrame != nil ||
		len(b.transportRoutes) != 2*len(units) || !productionPackingOptions(ctx).StandardPairedRows {
		return false, nil
	}
	if zone, _ := ctx.Value(densityLatitudeKey{}).(string); zone != "" || layout == nil || layout.Mode != "autoTropic" || layout.GridSegment != defaultSurfaceGridSegment {
		return false, nil
	}
	ports := make(map[*transportRow][2]*placed, len(units))
	for _, route := range b.transportRoutes {
		if route == nil || route.cascade != nil || route.priorityInput != nil || route.localCofeed || len(route.directArms) > 0 {
			return false, nil
		}
		switch {
		case route.from == nil && route.to != nil && route.edge.FlowKind == "external-input":
			r := route.to
			v := ports[r]
			if v[0] != nil || r.inputs[route.edge.ItemID] == nil {
				return false, nil
			}
			v[0] = r.inputs[route.edge.ItemID]
			ports[r] = v
		case route.from != nil && route.to == nil && route.edge.FlowKind == "target-output":
			r := route.from
			v := ports[r]
			if v[1] != nil || route.start == nil {
				return false, nil
			}
			v[1] = route.start
			ports[r] = v
		default:
			return false, nil
		}
	}
	var west, east, south, north, prior float64
	strip := standardPairStrip{n: len(units)}
	low, high := math.Inf(1), math.Inf(-1)
	for i, unit := range units {
		v := ports[unit.row]
		if unit.row == nil || unit.row.owner != units[0].row.owner || v[0] == nil || v[1] == nil || v[0].a.z != 0 || v[1].a.z != 0 {
			return false, nil
		}
		lo, hi := single[i].low, single[i].high
		west = max(west, v[0].a.x-lo.x)
		east = max(east, hi.x-v[0].a.x)
		south = max(south, v[1].a.y-lo.y)
		north = max(north, hi.y-v[1].a.y)
		low, high = min(low, lo.y+single[i].delta.y), max(high, hi.y+single[i].delta.y)
		y := v[1].a.y + single[i].delta.y
		if i > 0 {
			strip.step = max(strip.step, int(math.Ceil(y-prior-1e-6)))
		}
		prior = y
	}
	strip.width, strip.height = west+east+1, high-low+1
	strip.block = int(math.Ceil(south+north)) + 1
	if b.connectedGlobalPower {
		for _, band := range surfaceLatitudeBands(layout.GridSegment) {
			strip.capacity = max(strip.capacity, band.high-band.low+1)
		}
	}
	grid, ok := strip.withPowerMargin(limit, b.policy.shape)
	if !ok {
		return false, nil
	}
	// 原交付规划以每行毛能力和净流量同时检查单带上限。这里只使用它的成员身份，不能按物料名猜测合流。
	groups, err := b.planMode1DeliveryGroups(ctx)
	if err != nil {
		return false, err
	}
	// 独立交付时，邻列的整排接头只错开一个槽。跨栏时末端的缓坡便能落入上一列的带廊，
	// 不会为了均分剩余空槽而进入相邻机器的建造盒。保留已选列数、行距与合流组的原有错位。
	if len(groups) == len(units) {
		grid.spread = grid.columns
	}
	positions := grid.byDeliveryOrder(groups, len(units))
	packing := packingIndex{}
	shifts := make([]vector, len(units))
	for i, unit := range units {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		contour := single[i].contour
		j := i
		if positions != nil {
			j = positions[unit.row]
		}
		x, y := grid.offset(j)
		v := ports[unit.row]
		dx, dy := math.Ceil(west)+float64(x)-v[0].a.x, math.Ceil(south)+float64(y)-v[1].a.y
		if !packing.fits(ctx, contour, dx, dy) {
			return false, ctx.Err()
		}
		packing.register(contour, dx, dy)
		shifts[i] = vector{x: dx, y: dy}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	for i, unit := range units {
		shift(unit.entities, shifts[i].x, shifts[i].y, 0)
	}
	b.standardPairColumns = true
	appendUniqueRuleChecks(b, LogisticsCheck{RuleID: "standard-pair-parallel-columns", Status: "passed", Message: "普通双面机排按供料和交付分组分栏，整行轮廓已逐一复核"})
	return true, nil
}

// byDeliveryOrder 职责：将真实共用一个交付带的生产排安排在连续的物理出货槽中。使用：按规范容量分组后的独立机排。边界：不改变成员、容量、交付次序或机器朝向。
func (grid standardPairGrid) byDeliveryOrder(groups []*mode1DeliveryGroup, n int) map[*transportRow]int {
	if len(groups) >= n {
		return nil
	}
	// 先按行再按列展开已选槽。跳过末列没有机排的空位，防止合流成员从一列末端绕回下一列首端。
	slots := make([]int, 0, n)
	for row := 0; row < grid.rows; row++ {
		for col := 0; col < grid.columns; col++ {
			i := col*grid.rows + row
			if i < n {
				slots = append(slots, i)
			}
		}
	}
	result := make(map[*transportRow]int, n)
	for _, group := range groups {
		for _, route := range group.members {
			result[route.from] = slots[len(result)]
		}
	}
	return result
}
