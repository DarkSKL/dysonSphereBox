package build

// 文件职责：在连续换锚时用新文档重测上一次命中的建筑对。
// 使用：仅用于串行的临时工区。边界：只能提前退回已证实的冲突，不能签发落位或整星通过证明。

import (
	"context"

	"DysonSphereBox/helper/blueprint"
)

type placementConflictRule uint8

const (
	placementStatic placementConflictRule = iota + 1
	placementPower
	placementStation
)

type placementEndpoint struct {
	index       int
	item, model int16
}

// PlanetPlacementConflict 只保存记录身份，不持有模板或上一次的投影坐标。
// AfterStatic 表示本工区可以移杆，必须先让原规则选出首个静态撞对。
type PlanetPlacementConflict struct {
	AfterStatic bool
	Rechecked   bool
	rule        placementConflictRule
	ends        [2]placementEndpoint
}

type planetPlacementConflictKey struct{}

// WithPlanetPlacementConflict 为一次独立试摆传递相邻落点的退件。不要跨工区或并发共享。
func WithPlanetPlacementConflict(ctx context.Context, conflict *PlanetPlacementConflict) context.Context {
	return context.WithValue(ctx, planetPlacementConflictKey{}, conflict)
}

// remember 仅记录实际命中规则的两个实体。整星装配按切片位置重编号，非这种编号时放弃提示。
func (w *PlanetPlacementConflict) remember(rule placementConflictRule, records []blueprint.Building, first, second int) {
	if w == nil || w.AfterStatic && rule == placementStatic || first == second {
		return
	}
	var ends [2]placementEndpoint
	for j, i := range [2]int{first, second} {
		if i < 0 || i >= len(records) || int(records[i].Index) != i {
			return
		}
		ends[j] = placementEndpoint{i, records[i].ItemID, records[i].ModelIndex}
	}
	w.rule, w.ends = rule, ends
}

// recheck 使用本次锚点、全部 Area 和当前两条记录执行原规则。投影失败或模型不明时按原顺序全查。
func (w *PlanetPlacementConflict) recheck(ctx context.Context, encoding *surfaceEncoding, records []blueprint.Building) error {
	if w == nil || w.rule == 0 || ctx.Err() != nil {
		return nil
	}
	var pair [2]blueprint.Building
	for i, end := range w.ends {
		if end.index < 0 || end.index >= len(records) {
			return nil
		}
		b := &records[end.index]
		if int(b.Index) != end.index || b.ItemID != end.item || b.ModelIndex != end.model {
			return nil
		}
		pair[i] = *b
	}
	probe, plan := *encoding, *encoding.plan
	probe.plan, probe.positionSnapshot, probe.placementConflict = &plan, nil, nil
	var err error
	switch w.rule {
	case placementStatic:
		if w.AfterStatic {
			return nil
		}
		var private PlanetStaticConflict
		err = probe.validateStaticColliders(WithPlanetStaticConflict(ctx, &private), pair[:])
		if !private.Found {
			return nil
		}
	case placementPower:
		err = probe.validateSurfacePowerNodeSpacing(ctx, pair[:])
	case placementStation:
		err = probe.validateSurfaceStationSpacing(ctx, pair[:])
	}
	if hit, ok := err.(*blueprint.Error); ok && hit.Code == "GEN_E_COLLISION" && ctx.Err() == nil {
		w.Rechecked = true
		return err
	}
	return nil
}
