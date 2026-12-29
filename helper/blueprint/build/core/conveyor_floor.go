package build

// 文件职责：将同组已经终检的目标转成装箱和补电阶段的保守下界。
// 使用：单区正交迁移的直连候选，机排固定时只看不可移除的生产机，收尾后再看完整带数。
// 边界：不猜测未布线路的成功率或长度。多区、刚体迁移、极区缩放、边缘优先及保底策略保持原搜索。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
)

// connectedLimitKey 职责：区分候选私有目标。使用：装配入口注入。边界：不持有候选引用。
type connectedLimitKey struct{}

// connectedLimit 职责：区分硬面积上限与完整布局代价。使用：两者各自比较。边界：非正数表示没有可用上界。
type connectedLimit struct{ area, cost float64 }

// WithConnectedLayoutLimit 职责：带入当前比较组已经通过的上界和本轮面积预算。使用：仅在直连装配入口调用。边界：外部不能仅凭面积构造已经终检的广义代价。
func WithConnectedLayoutLimit(ctx context.Context, best LayoutCeiling, area float64) context.Context {
	if best.mode != 1 {
		best = LayoutCeiling{}
	}
	if best.cost <= 0 && area <= 0 {
		return ctx
	}
	return context.WithValue(ctx, connectedLimitKey{}, connectedLimit{area, best.cost})
}

// orthogonalAreaFloor 职责：求单区正交变换后仍需容纳的最小格数。使用：同一纬带经度段数不变时，中心两侧的最大内缩分别不超过半幅乘 (1−比例下界)。边界：向下多留一格覆盖取整与单精度误差；半周翻转、刚体映射不调用。
func orthogonalAreaFloor(x, y, scale float64) float64 {
	// 令原区域宽为 W=ceil(完整跨度)+1。任何原记录到中心至多 (W−1)/2。
	// 完整跨度严格大于 W−2，变换后的跨度大于 (W−1)×比例下界−1。
	// 目标宽至少 ceil(跨度)+1，且 W−1 不小于当前已固定见证的跨度。
	w := math.Floor(x*scale-.001) + 1
	h := math.Floor(y-.001) + 1
	return max(1, w) * max(1, h)
}

// connectedLayoutFloor 职责：在不再移动已落位生产机后执行严格支配检验。使用：布线前仅看设备，裁尾后加入实物记录。边界：任何无法证明的情形保留完整路径，所有潜在胜者仍接受正常几何校验。
func (b *builder) connectedLayoutFloor(ctx context.Context, req Request, routed bool) error {
	upper, ok := ctx.Value(connectedLimitKey{}).(connectedLimit)
	layout := req.SurfaceLayout
	if !ok || req.Mode != 1 || req.Density != densityDense || layout == nil || layout.GridSegment != 200 || layout.Mode == "planar" || layout.polarRoot || layout.nativeBand != nil || b.policy == nil || b.policy.stripCasimir || b.polarFrame != nil || b.nativeLatitudeScaled || !b.denseSpatial || !b.connectedGlobalPower || b.connectedPowerEncoding != nil || b.surfaceBusEncoding != nil || len(b.surfaceBlocks) > 0 {
		return nil
	}
	zone, ok := densityLatitudeSelectionFor(layout.LatitudeZone)
	if !ok || zone.tier != 1 || zone.position != "center" {
		return nil
	}
	low, high := vector{x: math.Inf(1), y: math.Inf(1)}, vector{x: math.Inf(-1), y: math.Inf(-1)}
	n := 0
	for i, entity := range b.all {
		if i&255 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if !routed && entity.record.RecipeID <= 0 {
			continue
		}
		if surfaceIsBelt(entity.record.ItemID) {
			n++
		}
		a, z := placedFootprint(entity)
		low.x = min(low.x, entity.a.x, entity.b.x, entity.a.x+a.x)
		low.y = min(low.y, entity.a.y, entity.b.y, entity.a.y+a.y)
		high.x = max(high.x, entity.a.x, entity.b.x, entity.a.x+z.x)
		high.y = max(high.y, entity.a.y, entity.b.y, entity.a.y+z.y)
	}
	if !(high.x > low.x && high.y > low.y) {
		return nil
	}
	band, _, err := densityLayoutBand(layout)
	if err != nil || longitudeSegmentCount(band.low, 200) != 200 || longitudeSegmentCount(band.high, 200) != 200 {
		return nil
	}
	lat := float64(max(absInt(band.low), absInt(band.high)) + 1)
	ratio := math.Cos(lat * math.Pi / 500)
	area := orthogonalAreaFloor(high.x-low.x, high.y-low.y, ratio)
	if upper.area > 0 && area > upper.area {
		return &blueprint.Error{Code: "GEN_I_DENSITY_DOMINATED", Message: fmt.Sprintf("已落位设备的正交迁移最小面积 %.0f 格已超过本轮预算 %.0f 格", area, upper.area)}
	}
	// 实物带数在裁尾之后固定，其余带长、升降、转向与近邻代价均非负。
	cost := candidateEnvelopeCost(LayoutMetrics{EnvelopeArea: area, conveyorEffort: .5 * float64(n)})
	if upper.cost > 0 && cost > upper.cost+1e-6 {
		return &blueprint.Error{Code: "GEN_I_DENSITY_DOMINATED", Message: fmt.Sprintf("固定部分的正交包络和必要带数成本 %.3f 超出同组已验证布局 %.3f", cost, upper.cost)}
	}
	return nil
}
