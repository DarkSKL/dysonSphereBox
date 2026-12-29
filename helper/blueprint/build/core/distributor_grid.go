package build

// 文件职责：为超大配送交付单元提供同向交错的球面首选落点。
// 使用：在厂区装配和供电预置之间统一单元朝向，在原生装箱时先试整列种子。
// 边界：不改箱口、货流、工序、机组成员、已有搜索窗口和任何终态验收规则。

import (
	"context"
	"math"
)

// distributorGridEligible 职责：识别允许整列排布的大型配送候选。
// 使用：装箱前核对负载、配送形态和机组身份。边界：原料先落位及其它策略沿用原布局。
func (b *builder) distributorGridEligible(ctx context.Context) bool {
	machines, _ := ctx.Value(generationWorkloadKey{}).(int)
	if machines < denseCapacityGridMachines || b.denseFlyBlackbox == nil || !b.denseFlyBlackbox.localSupplyCells || b.denseFlyBlackbox.placedSupplyCells {
		return false
	}
	field, ok := largeDistributorAssembly(ctx)
	return ok && field.GroupID == distributorDeliveryGroup && field.Topology == DistributorDenseBlackbox
}

// distributorMachineSpan 职责：提取生产设备中心的纬向跨度。
// 使用：计算可交错排布的行距。边界：忽略箱体、电塔和分拣器，无生产设备时返回失败。
func distributorMachineSpan(unit denseSpatialUnit) (float64, bool) {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, p := range unit.entities {
		if p.record.RecipeID > 0 {
			lo = min(lo, p.a.y)
			hi = max(hi, p.a.y)
		}
	}
	return hi - lo, lo <= hi
}

// alignDistributorGrid 职责：把少数反向单元整体转半圈，保持端点、槽位及货物相对量。
// 使用：统一形态相近的横排朝向。边界：含非生产单元、纵排或高度不合适时整批保留原姿态。
func (b *builder) alignDistributorGrid(units []denseSpatialUnit) {
	var east, west int
	tallest, pitch := 0., 0.
	for _, u := range units {
		rows := u.transportRows()
		span, ok := distributorMachineSpan(u)
		if !ok || len(rows) == 0 {
			return
		}
		lo, hi := bounds(u.entities)
		if hi.y-lo.y > hi.x-lo.x {
			return
		}
		tallest = max(tallest, hi.y-lo.y)
		pitch = max(pitch, span)
		switch rows[0].quarterTurns {
		case 0:
			east++
		case 2:
			west++
		default:
			return
		}
	}
	if pitch <= 0 || tallest > pitch*2 {
		return
	}
	target := 0
	if west > east {
		target = 2
	}
	for _, u := range units {
		rows := u.transportRows()
		if rows[0].quarterTurns == target {
			continue
		}
		lo, hi := bounds(u.entities)
		rotatePlacedQuarter(u.entities, 2)
		shift(u.entities, lo.x+hi.x, lo.y+hi.y, 0)
		for _, r := range rows {
			r.quarterTurns = (r.quarterTurns + 2) % 4
		}
	}
}

// distributorGridOrigins 职责：根据生产设备跨度估计行距并按列均分负载。
// 使用：按整组外包和真实纬宽换算每列首选位置。边界：仅改变尝试次序，仍须通过球面碰撞检查。
func (b *builder) distributorGridOrigins(parts []polarUnitOccupancy) []vector {
	f := b.polarFrame
	widest, tallest, pitch := 0., 0., 0.
	heading := -1
	for _, p := range parts {
		span, ok := distributorMachineSpan(p.unit)
		rows := p.unit.transportRows()
		if !ok || len(rows) == 0 {
			return nil
		}
		if heading < 0 {
			heading = rows[0].quarterTurns
		}
		if heading != rows[0].quarterTurns || heading != 0 && heading != 2 {
			return nil
		}
		w := (p.high.x - p.low.x) / f.unitScale(p.unit, p.low, p.high)
		h := p.high.y - p.low.y
		if h > w {
			return nil
		}
		tallest = max(tallest, h)
		widest = max(widest, w)
		pitch = max(pitch, span)
	}
	if pitch <= 0 || tallest > pitch*2 {
		return nil
	}
	free := float64(f.height-1) - tallest
	count := 1 + int(math.Floor(free/pitch))
	if count <= 1 || count >= len(parts) {
		return nil
	}
	columns := (len(parts) + count - 1) / count
	rows := (len(parts) + columns - 1) / columns
	// 纬向留千分之一格容纳浮点往返误差。各列之间留半格作为局部避让的起点。
	step := (free - .001) / float64(rows-1)
	out := make([]vector, len(parts))
	for i, p := range parts {
		y := float64(i%rows) * step
		scale := f.unitScale(p.unit, vector{y: y}, vector{y: y + tallest})
		out[i] = vector{x: float64(i/rows) * (widest*scale + .5), y: y}
	}
	return out
}
