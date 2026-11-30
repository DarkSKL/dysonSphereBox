package build

// 文件职责：从一个已通过形状与实体终检的候选取得成本上界，拒绝同一比较组内必败的小厂直递方案。
// 状态只保存在本次任务上下文，不缓存跨候选规则证明，不改变密铺验证。

import (
	"context"
	"fmt"
	"sync"

	"DysonSphereBox/helper/blueprint"
)

type machineDirectObjectiveKey struct{}
type machineDirectObjectives struct {
	mu   sync.Mutex
	cost map[string]float64
}

// WithSmallConnectedObjectives 为此小厂任务保存比较组上界。普通其他拓扑及密铺保持原流程。
func WithSmallConnectedObjectives(ctx context.Context, req Request) context.Context {
	if req.Mode != 1 || req.Density != "" && req.Density != densityStandard || req.Plan.MachineCount > machineDirectMaxRows {
		return ctx
	}
	return context.WithValue(ctx, machineDirectObjectiveKey{}, &machineDirectObjectives{cost: map[string]float64{}})
}

func machineDirectObjectiveScope(req Request) bool {
	if req.Mode != 1 || req.Density != densityStandard || req.SurfaceLayout == nil || req.SurfaceLayout.polarRoot {
		return false
	}
	selection, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	// 这档的比较器先看纬带边缘，不能仅用面积与建筑数证明。
	return !ok || selection.tier != 3 || selection.position == "center"
}

// RememberSmallConnectedObjective 只接收已经通过形状门的同一窗口组候选。
func (snapshot VerifiedSnapshot) RememberSmallConnectedObjective(ctx context.Context, scope string) {
	objectives, _ := ctx.Value(machineDirectObjectiveKey{}).(*machineDirectObjectives)
	data := snapshot.geometry.data
	if objectives == nil || scope == "" || data == nil || !machineDirectObjectiveScope(data.request) {
		return
	}
	metrics := snapshot.Metrics()
	if !LayoutShapeAccepted(metrics) || metrics.entityCount != len(data.document.Buildings) || metrics.EnvelopeArea <= 0 {
		return
	}
	cost := metrics.EnvelopeArea * float64(metrics.entityCount)
	objectives.mu.Lock()
	defer objectives.mu.Unlock()
	if old := objectives.cost[scope]; old <= 0 || cost < old {
		objectives.cost[scope] = cost
	}
}

// SmallConnectedObjectivePruning 在实际球面定位完成后读取固定包络及必留非供电建筑数。
// 此时已完成可能改区的锚点重试。普通后续阶段可以删塔，不能缩小区域或删机器、臂、带与交付箱。
func (draft GeometryDraft) SmallConnectedObjectivePruning(ctx context.Context, scope string) error {
	objectives, _ := ctx.Value(machineDirectObjectiveKey{}).(*machineDirectObjectives)
	if draft.data == nil || draft.data.phase != geometryPositioned {
		return nil
	}
	data := draft.data.assembly.data
	if objectives == nil || scope == "" || data == nil || data.evidence == nil || !machineDirectObjectiveScope(data.request) {
		return nil
	}
	encoding := draft.data.surface
	if encoding == nil || encoding.packed || encoding.rootCoordinates || len(encoding.areas) != 1 {
		return nil
	}
	direct := false
	for _, line := range data.evidence.machineLines {
		direct = direct || line != nil && line.machineDirect
	}
	if !direct {
		return nil
	}
	fixed := 0
	for _, entity := range data.evidence.all {
		if !surfaceIsPowerNode(entity.record.ItemID) {
			fixed++
		}
	}
	if data.request.Setting.NeedPower == nil || *data.request.Setting.NeedPower {
		fixed++ // 非空制造组通过供电终检至少需要一个供电节点。
	}
	area := encoding.areas[0]
	lower := float64(area.Width) * float64(area.Height) * float64(fixed)
	objectives.mu.Lock()
	upper := objectives.cost[scope]
	objectives.mu.Unlock()
	if lower > upper && upper > 0 {
		return &blueprint.Error{Code: "GEN_I_DENSITY_DOMINATED", Message: fmt.Sprintf("单机候选的固定区域与实体成本下界 %.0f 高于本组完整终检上界 %.0f", lower, upper)}
	}
	return nil
}
