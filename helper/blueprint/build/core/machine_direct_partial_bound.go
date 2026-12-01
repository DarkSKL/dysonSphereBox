package build

// 文件职责：在固定小厂机身的真实终端排布与布线前应用同窗口成品成本界。
// 使用：严格单纬带的单机直递候选；边界：允许跨区重排、未知投影及边缘优先比较时沿用完整流程。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
)

// smallConnectedComparisonScopeKey 职责：携带引擎当前直连比较组；使用：装配工具；边界：不会跨群组共用已终检上界。
type smallConnectedComparisonScopeKey struct{}

// WithSmallConnectedComparisonScope 职责：为本次真实装配绑定比较组；使用：公开的直连候选工具；边界：没有小厂目标表时直接保留原上下文。
func WithSmallConnectedComparisonScope(ctx context.Context, scope string) context.Context {
	if scope == "" || ctx.Value(machineDirectObjectiveKey{}) == nil {
		return ctx
	}
	return context.WithValue(ctx, smallConnectedComparisonScopeKey{}, scope)
}

// smallConnectedPartialUpper 职责：读取同组已通过完整规则的最小成本；使用：局部形状下界；边界：空组、可扩带及非指定原版单区请求返回零。
func smallConnectedPartialUpper(ctx context.Context, req Request, b *builder) float64 {
	layout := req.SurfaceLayout
	if !machineDirectObjectiveScope(req) || layout.Mode != "explicitTropic" || layout.GridSegment != 200 || layout.ExpandAdjacent ||
		len(b.surfaceBlocks) != 0 || b.connectedPowerEncoding != nil || b.surfaceBusEncoding != nil {
		return 0
	}
	scope, _ := ctx.Value(smallConnectedComparisonScopeKey{}).(string)
	objectives, _ := ctx.Value(machineDirectObjectiveKey{}).(*machineDirectObjectives)
	if scope == "" || objectives == nil {
		return 0
	}
	objectives.mu.Lock()
	upper := objectives.cost[scope]
	objectives.mu.Unlock()
	return upper
}

// smallDirectAreaLower 职责：以固定实体跨度给最终单区包络面积下界；使用：局部试排或布线之前。
// 边界：普通只平移。低纬密铺中心段以内邻域允许横向压缩，按整环的最大归一变形扣除宽度，保留实际纬向跨度。
func smallDirectAreaLower(req Request, wide, high float64) float64 {
	if req.Density == densityStandard {
		return (math.Ceil(wide) + 1) * (math.Ceil(high) + 1)
	}
	selection, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	if !ok || selection.tier > 3 || selection.position != "center" || denseNativeLatitude(req) {
		return 0
	}
	band, _, err := densityLayoutBand(req.SurfaceLayout)
	if err != nil {
		return 0
	}
	// 正交映射在同一严格纬带内，源和宿的经度段数相同；各行比例是两纬度 cos 的商。
	// 将边界各放宽一整格，覆盖区域原点和单精度偏移。实际实体仍逐锚点验证。
	step := float64(float32(2*float32(math.Pi)) / 1000)
	low, top := band.low-1, band.high+1
	outer := max(absInt(low), absInt(top))
	inner := 0
	if low > 0 || top < 0 {
		inner = min(absInt(low), absInt(top))
	}
	denominator := math.Cos(float64(outer) * step)
	if denominator <= 0 {
		return 0
	}
	delta := math.Cos(float64(inner)*step)/denominator - 1
	if delta >= 1 {
		return 0
	}
	// 对任意以后补出的总宽 W，实体端点距 Area 中心至多 (W+1)/2。
	// 因此最终总跨度至少 W-delta*(W+1)。这个式子随 W 增大，代入必留实体的当前跨度仍是下界。
	const projectionAllowance = .002 // 1000 个原生细格范围内，覆盖两端的 float32 投影和归一化取整误差。
	return (max(0, math.Ceil((1-delta)*wide-delta-projectionAllowance)) + 1) * (max(0, math.Ceil(high-projectionAllowance)) + 1)
}

// rejectMachineDirectPartial 职责：在几何仍只会增加实体时比较真实成本下界；使用：单机整块局部验证与全场寻路之前。
// 边界：只有严格差于本窗口成品才结束；并列、未知或未有成品时继续原流程。
func (b *builder) rejectMachineDirectPartial(ctx context.Context, req Request, mandatory int) error {
	upper := smallConnectedPartialUpper(ctx, req, b)
	if upper <= 0 {
		return nil
	}
	lo, hi := bounds(b.all)
	lower := smallDirectAreaLower(req, hi.x-lo.x, hi.y-lo.y) * float64(len(b.all)+mandatory)
	if lower > upper {
		return &blueprint.Error{Code: "GEN_I_DENSITY_DOMINATED", Message: fmt.Sprintf("单机组必留实体与单区包络成本下界 %.0f 严格高于本组终检成品 %.0f", lower, upper)}
	}
	return nil
}

// machineDirectPendingEntityLower 职责：核对仍需落位的单独臂和真实物料带的最小实体数；使用：固定箱位置已计入前缀时。
// 边界：同物料可共带，故每物料仅计一带，独立逐机槽仍各须一个臂。
func machineDirectPendingEntityLower(terminals []machineDirectTerminal) int {
	items := make(map[int]bool, len(terminals))
	for _, terminal := range terminals {
		if !terminal.out || terminal.route.to != nil {
			items[terminal.route.edge.ItemID] = true
		}
	}
	return len(terminals) + len(items)
}
