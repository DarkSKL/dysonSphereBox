package build

// 文件职责：把只有外部进出料的普通双面排沿同一接驳边叠放或错位分栏。
// 使用：Mode 1 的独立紧凑共轨候选；边界：保留每行满载供需和实际交付分组，内部联网及原生窗口保持原有装箱。

import (
	"context"
	"math"
)

// placeStandardCompactPairColumn 职责：试排同朝向且共享厂界一侧的独立双面排；使用：普通直连生产单元落位；边界：实体轮廓碰撞或实际纬带容纳不足时交给原装箱。
// 逻辑流：1. 检查同向独立行 => 2. 以实体轮廓试摆单列 => 3. 单列过长时试摆分栏 => 4. 仅提交可用布局。
func (b *builder) placeStandardCompactPairColumn(ctx context.Context, units []denseSpatialUnit, heightHint float64, layout *SurfaceLayout) (bool, error) {
	polar, _ := ctx.Value(densityPolarRootKey{}).(bool)
	if b.policy == nil || b.policy.mode != 1 || b.policy.density != densityStandard || polar || b.polarFrame != nil || len(units) < 2 {
		return false, nil
	}
	for _, route := range b.transportRoutes {
		if route.from != nil && route.to != nil {
			return false, nil
		}
	}
	for _, unit := range units {
		if unit.row == nil || unit.row.line == nil || !unit.row.line.standardCompactPaired || unit.row.quarterTurns != 0 ||
			unit.buffer != nil || unit.bent || len(unit.rows) != 0 || len(unit.entities) == 0 || len(unit.row.inputs) != 1 {
			return false, nil
		}
	}
	limit := denseLatitudeHeightLimit(ctx, math.Inf(1))
	if b.denseLatitudeSpan > 0 {
		limit = min(limit, b.denseLatitudeSpan)
	}
	packing := packingIndex{}
	trials := make([]standardPairTrial, len(units))
	next := 0.
	for i, unit := range units {
		if err := b.checkGeneration("普通双面排共同边界落位"); err != nil {
			return false, err
		}
		contour, err := b.connectedBlockShape(ctx, unit.row, unit.entities)
		if err != nil {
			return false, err
		}
		low, high := bounds(unit.entities)
		feed := unit.row.inputs[unit.row.recipe.Items[0]]
		if feed == nil {
			return false, nil
		}
		dx := -feed.a.x
		// 先测试最靠近前一排的整数位；每个平移都用实际带段及实体轮廓。
		chosen := false
		for y := next; y <= next+3; y++ {
			dy := y - math.Floor(low.y)
			if math.Ceil(high.y+dy)+1 > limit {
				break
			}
			if packing.fits(ctx, contour, dx, dy) {
				trials[i] = standardPairTrial{delta: vector{x: dx, y: dy}, low: low, high: high, contour: contour}
				packing.register(contour, dx, dy)
				next = math.Ceil(high.y+dy) - 1
				chosen = true
				break
			}
		}
		if !chosen {
			if err := b.checkGeneration("普通双面排共同边界试排"); err != nil {
				return false, err
			}
			return false, nil
		}
	}
	// 先完成整列真实试摆，保留相邻机排可以交错的净距。只对过长单列比较多栏。
	if placed, err := b.placeStandardPairColumns(ctx, units, trials, min(heightHint, limit), layout); err != nil || placed {
		return placed, err
	}
	for i, unit := range units {
		delta := trials[i].delta
		shift(unit.entities, delta.x, delta.y, 0)
	}
	if b.logistics != nil {
		appendUniqueRuleChecks(b, LogisticsCheck{RuleID: "standard-pair-aligned-boundary", Status: "passed", Message: "只含外部供需的普通双面排朝同一接驳边对齐，落位使用严格物理轮廓"})
	}
	return true, nil
}
