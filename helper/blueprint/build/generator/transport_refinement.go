package generator

// 文件职责：把单张获选图的局部升档接入可配置的工作流。
// 使用：装配与选区全部完成后才考虑余量。边界：提案没有编码权限，重做几何验证和区域验收后才能替换基线。

import (
	"context"
	"reflect"
	"time"

	core "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/workflow"
)

// transportReserveArgs 职责：限制逐件升档的目标和代价。使用：由 factory 工作流指定。边界：额定能力仍由原型表定义。
type transportReserveArgs struct {
	// UtilizationPercent 职责：限制计划负荷。使用：按额定能力百分比。边界：100 只处理额定不足。
	UtilizationPercent int `json:"utilizationPercent" min:"50" max:"100"`
	// MaxExtraPercent 职责：限制带爪相对用料增长。使用：零为关闭。边界：不承诺实际矿耗增幅。
	MaxExtraPercent int `json:"maxExtraPercent" min:"0" max:"100"`
	// AdjustDenseBelts 职责：允许小范围错开密铺带段。使用：仅在已有局部风险时尝试。边界：不能跨区、改接或移动端口。
	AdjustDenseBelts bool `json:"adjustDenseBelts"`
	// CombineTaps 职责：允许将共享原料连续取料口合并到一个同跨度高档爪。使用：配合余量复核。边界：禁止提档时自动关闭。
	CombineTaps bool `json:"combineTaps"`
	// BudgetMS 职责：限制建议求解时间。使用：不占用后续重验和编码保留时间。边界：不扩展任务总时限。
	BudgetMS int `json:"budgetMs" min:"1" max:"5000"`
}

// PrepareTransportReserve 职责：对获选布局计算最多一份提案。使用：可选精修前。边界：局部预算耗尽跳过，父任务取消不吞错。
func (t *toolset) PrepareTransportReserve(ctx context.Context, s *workflow.StepContext, args transportReserveArgs) error {
	base, err := workflow.Read(s, t.keys.approved)
	if err != nil {
		return err
	}
	budget := time.Duration(args.BudgetMS) * time.Millisecond
	if end, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(end)-1500*time.Millisecond)
	}
	var plan core.TransportRefinement
	if (args.MaxExtraPercent > 0 || args.AdjustDenseBelts) && budget > 0 {
		local, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		plan = base.Verified.PlanTransportRefinement(local, args.UtilizationPercent, args.MaxExtraPercent, args.AdjustDenseBelts, args.CombineTaps)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return workflow.Stage(s, t.keys.reserve, plan)
}

// transportReserveProvider 职责：只公开是否有可验收的提案。使用：无变动时直接编码。边界：不能用 YAML 伪造逐件替换。
func transportReserveProvider(a artifacts) workflow.StateProvider {
	return workflow.StateProvider{Name: "transport.reserve-available", Type: reflect.TypeFor[bool](), Requires: []workflow.Artifact{a.reserve.Ref()},
		Resolve: func(_ context.Context, s *workflow.StepContext) (any, error) {
			plan, err := workflow.Read(s, a.reserve)
			return plan.Available(), err
		}}
}

// transportReserveCandidates 职责：公开已验证来源的有限调整顺序。使用：优先做最小位移，第一版落选后才试第二版。边界：不公开坐标与档位写权限。
func transportReserveCandidates(a artifacts) workflow.StateProvider {
	return workflow.StateProvider{Name: "transport.reserve-candidates", Type: reflect.TypeFor[[]candidateIndex](), Requires: []workflow.Artifact{a.reserve.Ref()},
		Resolve: func(_ context.Context, s *workflow.StepContext) (any, error) {
			p, err := workflow.Read(s, a.reserve)
			if err != nil {
				return nil, err
			}
			rows := make([]candidateIndex, p.Count())
			for i := range rows {
				rows[i].Index = i
			}
			return rows, nil
		}}
}

// ApplyTransportReserve 职责：给升档图建立独立预览、几何和证明身份。使用：只在独立的候选分支运行。边界：不写入基线，不跳过后续任何检查。
func (t *toolset) ApplyTransportReserve(ctx context.Context, s *workflow.StepContext, args indexArgs) error {
	base, err := workflow.Read(s, t.keys.approved)
	if err != nil {
		return err
	}
	plan, err := workflow.Read(s, t.keys.reserve)
	if err != nil {
		return err
	}
	ctx, err = core.WithCandidateObservation(ctx, s.Node(), s.Candidate())
	if err != nil {
		return err
	}
	draft, err := base.Verified.RefineTransport(ctx, plan, args.Index)
	if err != nil {
		return domainFailure(ctx, s, err)
	}
	return workflow.Stage(s, t.keys.geometryStages.cargoBound, draft)
}

// FreezeTransportReserve 职责：把复测可用纬度后的精修图转为独立几何。使用：只接收带有来源的精修草案。边界：后续还需重新执行全套规则和选区校验。
func (t *toolset) FreezeTransportReserve(ctx context.Context, s *workflow.StepContext, _ emptyArgs) error {
	draft, err := workflow.Read(s, t.keys.geometryStages.rangeComputed)
	if err != nil {
		return err
	}
	geometry, err := core.FreezeTransportRefinement(ctx, draft)
	if err != nil {
		return domainFailure(ctx, s, err)
	}
	return workflow.Stage(s, t.keys.geometry, geometry)
}

// reserveAchieved 职责：第一版改良通过后停止后续试装。使用：胜者对比精修前的原图。边界：拒绝或超时不算改善。
func (r *runtime) reserveAchieved(a, b *workflow.FrozenSnapshot) (bool, error) {
	decision, err := r.reserveComparison(a, b)
	return decision < 0, err
}

// reserveComparison 职责：在独立验证后接受同一来源的余量改进。使用：单一增量候选和当前胜者比较。边界：只有两者都通过最终选区才能参与。
func (r *runtime) reserveComparison(a, b *workflow.FrozenSnapshot) (int, error) {
	next, err := workflow.SnapshotRead(a, r.keys.approved, "")
	if err != nil {
		return 0, err
	}
	base, err := workflow.SnapshotRead(b, r.keys.approved, "")
	if err != nil {
		return 0, err
	}
	if core.PreferTransportRefinement(next.Verified, base.Verified) {
		return -1, nil
	}
	return 0, nil
}
