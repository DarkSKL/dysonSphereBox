package industryplan

// 文件职责：对同一制造块收发争用无人机位的退件，先按货物分开派船，再走原带口试拆。
// 使用：分散制造仍能恢复原合同的实装工批。边界：不修改公开合同，不能拿试摆负荷替代最终的建筑和电力核验。

import (
	"context"
	"errors"
	"slices"

	"DysonSphereBox/helper/quant"
)

// sharedTowerProbe 区分需保留完整后备的同塔退件，仍可追溯真实机位缺口。
type sharedTowerProbe struct{ cause error }

func (p *sharedTowerProbe) Unwrap() error { return p.cause }
func (p *sharedTowerProbe) Error() string { return p.cause.Error() }

// bidirectionalIntake 只接受整块本需与本供可同时回算的实测带口。
func (h *fleetBlockHint) bidirectionalIntake() bool {
	return h != nil && h.measuredPort && h.peak < 0 && len(h.shared) > 1 &&
		slices.ContainsFunc(h.shared, func(f LocalFleetFlow) bool { return f.Rate > 0 })
}

// ProbeSharedTower 提交未通过的实装退件，不在工位内登记后备。仅本次最终回执可影响换档。
func ProbeSharedTower(ctx context.Context, site PlanetPlan, cause error) error {
	review, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview)
	if review == nil || !review.checkSharedTower || review.probeFleet || review.allowFleet || StaggeredLayout(ctx) ||
		ctx.Err() != nil || ctx.Value(completeFleetReviewKey{}) != nil || !canDeferFactoryDuringReview(ctx) ||
		site.MaterialQuote() || len(site.Mines) > 0 || site.Photons != nil || len(site.Plan.Productions) == 0 {
		return nil
	}
	var e *LocalFleetError
	if !errors.As(cause, &e) || !overCapacityLocalFleet(cause) || !measuredFleetBlock(site, e).bidirectionalIntake() {
		return nil
	}
	return &sharedTowerProbe{cause}
}

// MeasuredSeparateFreight 仅在局部实装试排时要求独立发货，不能改变原分工或物料报价。
func MeasuredSeparateFreight(ctx context.Context) bool {
	r, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview)
	return r != nil && r.separateFreight
}

// matchedRate 重报价后重新核对制造块身份、方向和所有共用带口比例。
func (h *fleetBlockHint) matchedRate(id string, line quant.Production) (float64, bool) {
	if !slices.Contains(h.blocks, id) || line.Capacity == nil || line.MachineCount < 2 {
		return 0, false
	}
	rate := recipeItemRate(line.Outputs, h.item) - recipeItemRate(line.Inputs, h.item)
	return rate, finite(rate) && rate*h.peak > 0 && h.matchesSharedFlows(line, rate/h.peak)
}

func (h *fleetBlockHint) canSeparate(site PlanetPlan) bool {
	if !h.bidirectionalIntake() || site.MaterialQuote() || len(site.Mines) > 0 || site.Photons != nil ||
		len(site.BlockIDs) == 0 || len(site.BlockIDs) != len(site.Plan.Productions) {
		return false
	}
	var own, other bool
	for _, f := range site.OutboundFleet {
		if f.VesselLoad > 0 {
			own = own || f.ItemID == h.item
			other = other || f.ItemID != h.item
		}
	}
	if !own || !other {
		return false
	}
	for i, id := range site.BlockIDs {
		if _, ok := h.matchedRate(id, site.Plan.Productions[i]); ok {
			return true
		}
	}
	return false
}

// separateMeasuredFreight 为可撤回的试排隔离补电标记与负荷观察者。
// 只归还已核端口的完整回执，或尚可恢复原图的真实装机缺口。
func (h *fleetBlockHint) separateMeasuredFreight(ctx context.Context, site PlanetPlan, validate Validator) (PlanetActual, error, bool) {
	parent, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview)
	if parent == nil || parent.allowFleet || parent.probeFleet || ctx.Err() != nil || !canDeferFactoryDuringReview(ctx) ||
		ctx.Value(completeFleetReviewKey{}) != nil || !h.canSeparate(site) {
		return PlanetActual{}, nil, false
	}
	child := &measuredPowerReview{separateFreight: true, checkSharedTower: parent.checkSharedTower}
	sub := context.WithValue(ctx, measuredPowerReviewKey{}, child)
	sub = context.WithValue(sub, earlyPowerObserverKey{}, func(*PowerLoadError) {})
	a, err := validate(sub, site)
	if ctx.Err() != nil {
		return PlanetActual{}, ctx.Err(), true
	}
	if err == nil && verifyPorts(site, a) == nil {
		return a, nil, true
	}
	power := measuredEarlyLoad(err)
	if power != nil && site.Power != nil && power.RequiredMW > site.Power.PowerMW+site.Power.ExternalGridMW+1e-6 {
		// 分货快图在原址恢复整块后，最终实装欠电会直接返回。它与快图走同一补电和原合同后备，
		// 只收本工位的最终退件，不能用过程测值、缺地或其它错误包裹的欠电代替。
		if err == power && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			err = DeferFastLayoutPower(sub, power)
		}
		if !child.deferred.Load() || !IsDeferredLayoutPower(err) {
			return PlanetActual{}, nil, false
		}
		parent.deferred.Store(true)
		ObserveEarlyLayoutPower(ctx, power)
		return a, &fleetSplitFeedback{cause: err, next: h}, true
	}
	return PlanetActual{}, nil, false
}
