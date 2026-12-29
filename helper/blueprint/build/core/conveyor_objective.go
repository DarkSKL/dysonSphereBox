package build

// 文件职责：从同一比较组已验收的真实蓝图提取有界目标，定稿时证明部分候选已无法取胜。
// 使用：只在路线、物理记录和区域已经冻结后比较。
// 边界：不跳过任何获选图的规则。不可比较的形状、纬带边缘、设施和恢复路径一律不提供上界。

import (
	"context"
	"fmt"

	"DysonSphereBox/helper/blueprint"
)

// LayoutCeiling 职责：封装可用于严格支配的上界；使用：由已验证的成品签发；边界：零值不作证明。
type LayoutCeiling struct {
	mode, facilities int
	cost             float64
}

// TighterThan 职责：先比较设施档，再比较统一实物成本；使用：同组并发归约；边界：不同模式不共用。
func (c LayoutCeiling) TighterThan(other LayoutCeiling) bool {
	return c.cost > 0 && (other.cost == 0 || c.mode == other.mode && (c.facilities < other.facilities || c.facilities == other.facilities && c.cost < other.cost))
}

// ceilingFacilities 职责：与普通布局比较器保持同一计数；使用：直连不以箱数优先，配送仅计配送器，站点按塔；边界：不将带和分拣器混入设施优先级。
func ceilingFacilities(mode int, records []blueprint.Building) int {
	count := 0
	if mode != 1 {
		for i := range records {
			item := records[i].ItemID
			if mode == 2 && item == 2107 || mode > 2 && surfaceIsStation(item) {
				count++
			}
		}
	}
	return count
}

// LayoutCeiling 职责：签发已满足形状、布局与规则的上界；使用：正常生产布局；边界：避免与按纬带边缘或保底顺序优先的候选混排。
func (s VerifiedSnapshot) LayoutCeiling() LayoutCeiling {
	if s.dataMismatch() || !LayoutShapeAccepted(s.Metrics()) {
		return LayoutCeiling{}
	}
	req := s.geometry.data.request
	if req.Mode < 1 || req.Mode > 4 || req.Setting.UseMixed {
		return LayoutCeiling{}
	}
	if req.Mode == 1 && (!machineDirectObjectiveScope(req) || connectedBufferedShelfProof(s.validation)) {
		return LayoutCeiling{}
	}
	return LayoutCeiling{req.Mode, ceilingFacilities(req.Mode, s.geometry.data.document.Buildings), candidateEnvelopeCost(s.Metrics())}
}

// CheckLayoutCeiling 职责：从已经冻结的区域和实物线路给出成本下界；使用：坐标和带路固定后，补电或逐条证明之前；边界：仅当同档严格更差时剪枝，等值要保留其他比较字段的机会。
func (d GeometryDraft) CheckLayoutCeiling(ctx context.Context, c LayoutCeiling) error {
	if c.cost <= 0 || d.data == nil || d.data.phase != geometryCargoBound && d.data.phase != geometryPositioned || d.data.assembly.data == nil || d.data.surface == nil {
		return nil
	}
	req := d.data.assembly.data.request
	if req.Mode != c.mode || req.Setting.UseMixed || req.Mode == 1 && !machineDirectObjectiveScope(req) {
		return nil
	}
	// 标准排位和原生高纬定位以后只增删电塔、调整分拣器与监测器，不会迁移实体带。
	// 低中纬密铺还有正交或刚体迁移机会，须在货物重绑后才可用最终面积和米数。
	if d.data.phase == geometryPositioned && !fixedConveyorFrame(req) {
		return nil
	}
	return c.compareTracks(ctx, d.data.surface, d.data.records)
}

// fixedConveyorFrame 职责：识别位置冻结后没有迁移步骤的定稿。使用：与 RelocateGeometry 的分支一致。边界：普通定位前和保留换纬机会的记录不可使用。
func fixedConveyorFrame(req Request) bool {
	return req.Density == densityStandard || denseNativeLatitude(req)
}

// compareTracks 职责：从不可再改变的带图计算设施、包络和带长下界。使用：冻结后、补电和定稿时共用。边界：任何未完成的附加验收只可增加成本。
func (c LayoutCeiling) compareTracks(ctx context.Context, surface *surfaceEncoding, records []blueprint.Building) error {
	facilities := ceilingFacilities(c.mode, records)
	if facilities < c.facilities {
		return nil
	}
	if facilities > c.facilities {
		return &blueprint.Error{Code: "GEN_I_DENSITY_DOMINATED", Message: fmt.Sprintf("定稿物流设施 %d 台多于本组已验收的 %d 台", facilities, c.facilities)}
	}
	lower := documentEnvelopeArea(surface.areas)
	if lower <= 0 {
		return nil
	}
	if lower <= c.cost {
		m := LayoutMetrics{EnvelopeArea: lower}
		if err := updateTotalBeltMetrics(ctx, surface, records, &m); err != nil {
			return err
		}
		if err := measureConveyorChains(ctx, records, nil, &m); err != nil {
			return err
		}
		// 局部并带和入口压力是非负附加项，本阶段以零作为安全下界。
		lower = candidateEnvelopeCost(m)
	}
	if lower > c.cost+1e-6 {
		return &blueprint.Error{Code: "GEN_I_DENSITY_DOMINATED", Message: fmt.Sprintf("定稿面积与线路成本下界 %.3f 高于本组已验收布局 %.3f", lower, c.cost)}
	}
	return nil
}

// sealedConveyorKey 职责：保存装配前已通过完整校验的本组上界。使用：只有固定端口和完整带路的工厂可提前比较。边界：不复用不同搜索组的上界。
type sealedConveyorKey struct{}

// WithSealedConveyorLimit 职责：将已通过校验的成品界交给制作固定端口布局的候选。使用：配送和塔组装配入口。边界：无界或恢复候选按原流程求解。
func WithSealedConveyorLimit(ctx context.Context, best LayoutCeiling) context.Context {
	if best.mode < 2 || best.mode > 4 || best.cost <= 0 {
		return ctx
	}
	return context.WithValue(ctx, sealedConveyorKey{}, best)
}

// checkBeforePower 职责：在固定的局部带路上证明普通候选已输给同组完整解。使用：最后添加电塔之前。边界：仍有缩带、重排、改区、再选锚点或转动机会时，推迟到定稿。
func (b *builder) checkBeforePower(ctx context.Context, req Request, surface *surfaceEncoding, records []blueprint.Building) error {
	c, ok := ctx.Value(sealedConveyorKey{}).(LayoutCeiling)
	if !ok || c.mode != req.Mode || req.Setting.UseMixed || req.Density != densityStandard || !b.denseSpatial || b.directBoundaryUnits == nil || b.policy == nil || b.policy.foldSurfaceBus || len(b.surfaceBlocks) > 0 || surface.packed || surface.rootCoordinates || len(surface.areas) != 1 || len(records) != len(b.all) {
		return nil
	}
	if shorten, _ := ctx.Value(hubFreeBeltShortcutsKey{}).(bool); shorten {
		return nil
	}
	if b.policy.connectedSurfaceAnchor && req.SurfaceLayout != nil && (req.SurfaceLayout.Mode == "autoTropic" || req.SurfaceLayout.ExpandAdjacent) {
		return nil
	}
	return c.compareTracks(ctx, surface, records)
}
