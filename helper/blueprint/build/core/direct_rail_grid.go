package build

// 文件职责：给双面大厂选择同纬直线可达的机排、跨栏坡道和厂界相位。
// 使用：各排实物全数建好后，在普通单区或用户授权的密铺原生球面窗口内排列。边界：候选无法固定落位时不剪切机排，不挤占其他边界。

import (
	"context"
	"math"
)

// directRailWestMargin 职责：预留共同厂界的地面和上坡空间。使用：外框与实际交接列共用。
// 边界：普通错排的取放点与接头共用一格，其余布局仍留出一格端头及七格上坡。坡度、净空和静态盒按实物复核。
func directRailWestMargin(ctx context.Context) float64 {
	if plan := directRailPlanFrom(ctx); plan != nil && plan.pair.stagger > 0 {
		return 7
	}
	return 8
}

// directRailGrid 职责：记录一个装箱初值。使用：同一候选的机排和原生坐标初始化。边界：高度含跨栏错位及中心落位余量。
type directRailGrid struct {
	rows, cols, height int
	pitch              float64
}

// directRailHeight 职责：计算含整列错位和上下两端补电余量的纬向预算。使用：步距选择与装箱共用。边界：不截去未占满的尾栏。
func directRailHeight(rows, cols int, step float64) int {
	return int(math.Ceil(float64(rows)*step)) + cols + 3
}

// chooseDirectRailGrid 职责：按工厂实际宽度、纬度收缩及形状目标选择栏数。
// 使用：每栏错开一格，原料与交付轨再相差半格。边界：栏数不得超过同一重复周期的独占通道数，不扩大已授权窗口。
func (b *builder) chooseDirectRailGrid(count, available int, width, step, clearance float64) directRailGrid {
	// 跨栏传送带从第五层落地，预留机排末端至下一栏的下降净空。
	pitch := math.Ceil(width) + clearance
	var result directRailGrid
	best := math.Inf(1)
	first := 2
	if b.policy.density == densityStandard {
		// 普通独立带可以全部排在同一列，此时不需要跨栏。
		first = 1
	}
	for cols := first; cols <= count && float64(cols) <= step; cols++ {
		rows := (count + cols - 1) / cols
		height := directRailHeight(rows, cols, step)
		if height > available {
			continue
		}
		y := float64(height)
		w := pitch*float64(cols-1) + width
		if b.policy.density == densityDense {
			w /= math.Cos(y * math.Pi / 1000)
		}
		w += directRailWestMargin(b.generationCtx)
		aspect := max(w/y, y/w)
		if aspect > b.policy.shape.MaxAspect {
			continue
		}
		score := layoutShapeCost(b.policy.shape.PreferredAspect, w*y, aspect)
		if score < best {
			result = directRailGrid{rows: rows, cols: cols, height: height, pitch: pitch}
			best = score
		}
	}
	return result
}

// gridDirectRailUnits 职责：按独占相位给每个双面排确定刚体坐标。使用：普通及密铺同轴候选。
// 边界：跨纬带按最窄实际经向格缩放，重采纯带后用固定装箱复核，不在碰撞后单独挪动接头。
// 逻辑流：1. 读取授权窗口 => 2. 选择相位和形状 => 3. 同一行共享栏基准，单排保留各自比例 => 4. 核实实物占位。
func (b *builder) gridDirectRailUnits(ctx context.Context, units []denseSpatialUnit, layout *SurfaceLayout, plan *directRailPlan) error {
	if b.policy.density == densityStandard {
		return b.gridStandardRails(ctx, units, plan)
	}
	step := plan.step
	zone := layout.LatitudeZone
	band, _, err := densityContextBand(ctx, zone, defaultSurfaceGridSegment)
	if err != nil {
		return err
	}
	choice, _ := densityLatitudeSelectionFor(zone)
	expand, _ := ctx.Value(denseAdjacentLatitudeKey{}).(bool)
	bands := denseLatitudeAllowedBands(choice, expand, denseAdjacentContextDepth(ctx))
	root, _ := ctx.Value(densityPolarRootKey{}).(bool)
	if !root || len(bands) == 0 {
		return directRailFailure("缺少原生窗口")
	}
	lo, hi := bounds(b.all)
	grid := b.chooseDirectRailGrid(len(units), band.high-band.low+1, hi.x-lo.x, step, 5)
	if grid.rows == 0 {
		return directRailFailure("当前纬度预算不足")
	}
	frame, err := newDensePolarLayoutFrame(choice, bands, grid.height, expand, false, true, denseOffsetContext(ctx))
	if err != nil {
		return err
	}
	frame.position = choice.position
	b.polarFrame = frame
	b.denseLatitudeSpan = float64(grid.height)
	b.nativeLatitudeScaled, b.nativeLongitudeScale = true, 1
	for i, u := range units {
		if err = ctx.Err(); err != nil {
			return err
		}
		col, row := i/grid.rows, i%grid.rows
		base := math.Ceil(-lo.y) + .5 + float64(row)*step
		shift(u.entities, 0, base+float64(col), 0)
		a, c := bounds(u.entities)
		scale := frame.unitScale(u, a, c)
		// 同行各栏的经度起点共用中间相位，避免靠近赤道一侧的缩放累计压缩跨栏净距。
		mid := base + float64(grid.cols-1)/2
		common := frame.unitScale(u, vector{y: mid + lo.y}, vector{y: mid + hi.y})
		x := float64(col) * grid.pitch * common
		for _, e := range u.entities {
			e.a.x = (e.a.x-lo.x)*scale + x
			e.b.x = (e.b.x-lo.x)*scale + x
			e.densityCargo.relative.x *= scale
			e.nativeUnitScale = scale
		}
	}
	if err = b.resamplePolarLocalBelts(ctx, units); err != nil {
		return err
	}
	_, err = b.packPolarUnitGeometry(ctx, units, true, true)
	return err
}

// planDirectRailBoundary 职责：按实际接头纬线分配一对输入和交付接口。使用：已选同轴装箱的真实边界。
// 边界：只接受独占交付组、厂内原料端和授权区内的纬线；不把四分之一格相位取整为斜线。
func (b *builder) planDirectRailBoundary(ctx context.Context, groups []*mode1DeliveryGroup, plan *denseBoundaryLayout, positions []vector, productionLeft, bottom, top float64) ([]vector, error) {
	if (b.polarFrame == nil && (b.policy == nil || b.policy.density != densityStandard)) || len(groups) != len(positions) {
		return nil, directRailFailure("进出料接口数量不匹配")
	}
	for _, group := range groups {
		if len(group.members) != 1 {
			return nil, directRailFailure("交付口需要合流")
		}
		route := group.members[0]
		if route.start == nil || route.start.a.y < bottom || route.start.a.y > top {
			return nil, directRailFailure("交付接口越界")
		}
		plan.outputs[route] = vector{plan.minimumX, route.start.a.y, 0}
	}
	index := 0
	for _, route := range b.transportRoutes {
		if route.from != nil {
			continue
		}
		if index >= len(positions) || route.end == nil || route.end.a.y < bottom || route.end.a.y > top {
			return nil, directRailFailure("原料接口越界")
		}
		positions[index] = vector{plan.minimumX, route.end.a.y, 2}
		index++
	}
	if index != len(positions) {
		return nil, directRailFailure("缺少原料接口")
	}
	plan.parallelRails = true
	plan.parallelPower = b.setting.NeedPower == nil || *b.setting.NeedPower
	return b.bindDenseBoundary(ctx, plan, positions, productionLeft)
}
