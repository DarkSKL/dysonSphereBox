package build

// 文件职责：从一个已通过形状与实体终检的候选取得成本上界，拒绝同一比较组内必败的小厂直递方案。
// 使用：小型单机组的区域固定后；边界：状态只保存在单次任务与比较窗口，候选成功仍须完整终检。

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

// WithSmallConnectedObjectives 职责：为小型直连任务保留比较组上界；使用：生成入口；边界：超出单机组适配范围时沿用原搜索。
func WithSmallConnectedObjectives(ctx context.Context, req Request) context.Context {
	if !machineDirectEligible(req) || req.Plan.MachineCount > machineDirectMaxRows {
		return ctx
	}
	return context.WithValue(ctx, machineDirectObjectiveKey{}, &machineDirectObjectives{cost: map[string]float64{}})
}

func machineDirectObjectiveScope(req Request) bool {
	if req.Mode != 1 || req.Density != densityStandard && req.Density != densityDense || req.SurfaceLayout == nil || req.SurfaceLayout.polarRoot {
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

// SmallConnectedObjectivePruning 职责：以固定包络及必留实体数比较同组已终检的实体面积乘积；使用：普通定位后或密铺绑定货物后。
// 边界：密铺迁移前允许改变包络，故延后至记录与区域皆固定，再省去连续纬度范围扫描；同分保留原比较流程。
func (draft GeometryDraft) SmallConnectedObjectivePruning(ctx context.Context, scope string) error {
	objectives, _ := ctx.Value(machineDirectObjectiveKey{}).(*machineDirectObjectives)
	if objectives == nil || scope == "" || draft.data == nil || draft.data.assembly.data == nil {
		return nil
	}
	data := draft.data.assembly.data
	if data.evidence == nil || !machineDirectObjectiveScope(data.request) {
		return nil
	}
	encoding := draft.data.surface
	if encoding == nil || encoding.rootCoordinates || len(encoding.areas) != 1 {
		return nil
	}
	fixed := 0
	switch draft.data.phase {
	case geometryPositioned:
		if data.request.Density != densityStandard || encoding.packed {
			return nil
		}
		for _, entity := range draft.data.records {
			if !surfaceIsPowerNode(entity.ItemID) {
				fixed++
			}
		}
		if data.request.Setting.NeedPower == nil || *data.request.Setting.NeedPower {
			// 普通后续阶段可删冗余电杆，已有制造组至少需一个供电节点。
			fixed++
		}
	case geometryCargoBound:
		if data.request.Density != densityDense {
			return nil
		}
		fixed = len(draft.data.records)
	default:
		return nil
	}
	area := encoding.areas[0]
	if area.Width <= 0 || area.Height <= 0 || fixed <= 0 {
		return nil
	}
	lower := float64(area.Width) * float64(area.Height) * float64(fixed)
	objectives.mu.Lock()
	upper := objectives.cost[scope]
	objectives.mu.Unlock()
	if lower > upper && upper > 0 {
		return &blueprint.Error{Code: "GEN_I_DENSITY_DOMINATED", Message: fmt.Sprintf("单机候选的固定区域与实体成本下界 %.0f 高于本组完整终检上界 %.0f", lower, upper)}
	}
	return nil
}
