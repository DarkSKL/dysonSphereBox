package build

// 文件职责：给大型单源联产工厂分配独立的工序塔和真实余料出口。
// 使用：普通及密铺的授权物流塔候选。边界：不改变设备、库存角色、规范流量、机队能力或最终验收。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/contract"
	"DysonSphereBox/helper/blueprint/build/shared/stationlayout"
	"DysonSphereBox/utils/exact"
)

// recoveryStationsKind 职责：标注供需、余料和塔槽已在局部确定的闭合工序。使用：固定拓扑优先接线。边界：失败仍可回退。
const recoveryStationsKind = "production-recovery-stations"

// recoveryStationKey 职责：仅在本轮工序塔内启用回收侧排布。使用：本地布线与全场装箱。边界：回退分支不会继承。
type recoveryStationKey struct{}

// recoveryStationField 职责：识别当前分区候选。使用：已有普通塔和对撞机保持原装箱规则。边界：不从物品编号反推布局。
func recoveryStationField(ctx context.Context) bool {
	active, _ := ctx.Value(recoveryStationKey{}).(bool)
	return active
}

// productionRecoveryEligible 职责：选择单条联产工序自身就构成大厂、且占全厂至少一半的场景。使用：候选前置和装配校验共用。边界：原生极区、回流及双源优先等仍走既有路径。
func productionRecoveryEligible(input *PreparedInput) bool {
	req := input.request
	s := req.Setting
	if req.search == nil || req.search.LargeLayoutThreshold < 1 || input.graph == nil || input.policy.separateBelts ||
		req.Mode != 3 && req.Mode != 4 || len(req.productions) < 2 || len(req.Plan.Leftovers) == 0 ||
		s.EnableIntermediateBuffer || s.EnableFlowMonitor || s.UseMixed || s.RequestStationWarpers || s.StationInputPilerLevel > 1 ||
		req.SurfaceLayout != nil && req.SurfaceLayout.polarRoot || !stationGroundModuleZone(input) {
		return false
	}
	found := false
	for i, p := range req.productions {
		if p.IncreasePoints != 0 || p.facts == nil {
			return false
		}
		if p.MachineCount >= req.search.LargeLayoutThreshold && 2*p.MachineCount >= req.Plan.MachineCount && len(p.Outputs) > 1 && len(stationlayout.LeftoverKinds(input.graph, i)) > 0 {
			found = true
		}
	}
	return found
}

// recoveryStationRows 职责：按独立进出单带的配置毛流保留余量。使用：只细分超限行。边界：原行上限、真实机器数量及整数分配保持有效。
// 逻辑流：1. 从满负荷输入和输出取最大值 => 2. 使用精确带速和整机比例推导行上限 => 3. 沿用已有容量组拆分。
func recoveryStationRows(p productionLine, counts []int, capacity materialRate) ([]int, error) {
	peak := exact.Zero()
	for _, f := range p.facts.ConfiguredGrossInputs {
		peak = exact.Max(peak, f)
	}
	for _, f := range p.facts.ConfiguredGrossOutputs {
		peak = exact.Max(peak, f)
	}
	if !exact.IsPositive(peak) || !exact.IsPositive(capacity) || p.MachineCount < 1 {
		return nil, &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: "工序塔缺少正的额定带速或整机毛流"}
	}
	allowed := exact.Mul(directReserveCapacity(capacity), exact.Int(int64(p.MachineCount)))
	limit := rateFloorCount(exact.MustQuo(allowed, peak))
	return splitCapacityGroups(counts, func(int) (int, error) { return limit, nil }, false)
}

// recoveryStationPorts 职责：为每条可能产生余料的进塔带另留一个物理出带口。使用：计算同塔行数上界。边界：实际出带份额由累计规范区间的交集决定。
func recoveryStationPorts(row *denseStationRow, routes []denseStationRoute) int {
	count := len(row.routes)
	for _, i := range row.routes {
		if routes[i].leftover {
			count++
		}
	}
	return count
}

// configureRecoveryStations 职责：选择共用工艺带的地面机排。使用：在规划前校核每行的所有输入输出。边界：保持实际请求密度下的球面、机臂和实体净空验证。
func (b *builder) configureRecoveryStations(ctx context.Context, req Request, prepared *contract.StationLayoutInput) (context.Context, error) {
	for i, src := range prepared.Productions {
		counts, err := recoveryStationRows(req.productions[i], src.Counts, b.logistics.beltCapacity)
		if err != nil {
			return ctx, err
		}
		prepared.Productions[i].Counts = counts
	}
	policy := *b.policy
	policy.groundRowGeometry, policy.sharedSupply, policy.neighborPacking = true, true, true
	b.policy = &policy
	ctx = context.WithValue(ctx, recoveryStationKey{}, true)
	ctx = context.WithValue(ctx, denseGroundTracksKey{}, true)
	b.generationCtx = ctx
	return ctx, nil
}

// recoveryStationHeight 职责：按实测模块面积和偏好宽高比估算装箱纬高。使用：密铺留出整塔接驳带的回转空间。边界：实际纬圈和最终形状检查保持原值。
func (b *builder) recoveryStationHeight(area, short float64) float64 {
	height := math.Floor(math.Sqrt(area / b.policy.shape.PackingPreferredAspect))
	if b.policy.density == densityDense {
		height += 6
		if b.setting.DisableVerticalBelts {
			height += 6
		}
	}
	return math.Max(short+2, height)
}

// rotateRecoveryOffsets 职责：闭合块旋转时让回收出口的相对向量同步顺时针转向。使用：以塔身份选取本块的全部回收带。边界：不从成图反填或迁移取料点。
func (b *builder) rotateRecoveryOffsets(unit denseSpatialUnit) {
	for _, p := range unit.entities {
		if !surfaceIsStation(p.record.ItemID) {
			continue
		}
		for i := range b.stationLeftovers {
			r := &b.stationLeftovers[i]
			if r.tower == p {
				r.offset.x, r.offset.y = r.offset.y, -r.offset.x
			}
		}
	}
}
