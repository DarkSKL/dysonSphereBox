package industryplan

import (
	"context"
	"errors"
	"sync/atomic"
)

type measuredPowerReviewKey struct{}
type completeMeasuredReviewKey struct{}
type completeFleetReviewKey struct{}

// canDeferFactoryDuringReview 在补电候选与原合同恢复中要求完整的制造结果。
func canDeferFactoryDuringReview(ctx context.Context) bool {
	complete, _ := ctx.Value(completeMeasuredReviewKey{}).(bool)
	return !complete
}

type measuredPowerReview struct {
	deferred atomic.Bool
	// divertedSite 指向同一条分流修复链中尚未重新施工的工地。只用于矿源预检完成后的首验顺序。
	divertedSite int64
	// surveyRejected 只由发工前的采集预检设置，整星施工退矿、取消及失败后备不能延续优先级。
	surveyRejected bool
	// priorShortfalls 仅供换档后的第一轮分散制造复核，按本档合同实测，派工后清空。
	priorShortfalls map[int64]bool
	// powerCheck 只安排紧接同址补电的首批，历史实耗不能代替新合同验收。
	powerCheck *powerCheckOrder
	// keepSupplyFallback 在同批实测欠电和机位超限都已返回时保留原合同。仅收回全部工位后调用。
	keepSupplyFallback func() bool
	// pairedRecheck 记录先取得机位退件、后以同批实测欠电作为首退的两处工地，只供紧接的一轮补电使用。
	pairedRecheck *powerCheckOrder
	// interrupted 只登记本轮换档首批因欠电中止的分工，供下一次原地补电后比对。
	interrupted *interruptedPowerGroup
	// rebalancing 换档后仍持有同档原分工，可在原图后备前用实测机位、负荷联合报价。
	rebalancing bool
	// probeFleet 只为换档分工首次遇到机位超额时保留快速改派，改派后的首验仍跑完整后备。
	probeFleet bool
	// allowFleet 仅在分散制造且保留原合同完整后备时打开，避免提前降低副产物加工量。
	allowFleet bool
	// checkSharedTower 允许制造共塔先按实测分流，separateFreight 仅在分货试验的独立工位有效。
	checkSharedTower, separateFreight bool
}

// pendingFleetSite 给直接修正本轮退件的新分工保留一次机位首验。只有预检退矿才续传，切换候选后失效。
func (r *measuredPowerReview) pendingFleetSite(id int64, err error) int64 {
	if r == nil || !r.allowFleet {
		return 0
	}
	if overCapacityLocalFleet(err) {
		// 联合分流还会改动其它工地的供电或货单，保留整组原有的优先复核。
		var batch *siteFeedbackBatch
		if errors.As(err, &batch) && len(batch.others) != 0 {
			return 0
		}
		return id
	}
	if r.surveyRejected {
		return r.divertedSite
	}
	return 0
}

// CanReassignFleet 报告当前分工能否按实摆机位重新改派并保留原合同后备。
// 使用：安排物料试排的独立供料顺序。边界：一次性探测和必须完整复核的工地沿用原顺序，查询不登记退件。
func CanReassignFleet(ctx context.Context) bool {
	review, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview)
	return review != nil && review.allowFleet && ctx.Value(completeFleetReviewKey{}) == nil && canDeferFactoryDuringReview(ctx)
}

// DeferFastLayoutFleet 让大单先按真实塔位的机位缺口调整分工，免去同一工地立刻恢复所有制造与采矿模板。
// 使用：已有原合同后备的分散制造首轮。边界：预估值、取消、单星和完整后备仍走原流程。
func DeferFastLayoutFleet(ctx context.Context, cause error) bool {
	review, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview)
	if review == nil || !(review.allowFleet || review.probeFleet) || ctx.Err() != nil || !overCapacityLocalFleet(cause) ||
		ctx.Value(completeFleetReviewKey{}) != nil {
		return false
	}
	review.deferred.Store(true)
	return true
}

// distributedPowerReview 分散制造先按已装好的塔与机组修正分工。采集预检是否并批不决定制造后备。
func distributedPowerReview(ctx context.Context, policy assignment, sites []PlanetPlan) (context.Context, *measuredPowerReview) {
	if policy.completeMeasuredPower || policy.retainedWorksites || manufacturingSiteCount(sites) < 2 {
		return ctx, nil
	}
	if !BatchSourceSurvey(ctx) {
		total := 0
		for _, site := range sites {
			total += site.Plan.MachineCount
		}
		if total < parallelRepairMachines {
			return ctx, nil
		}
	}
	review := &measuredPowerReview{}
	return context.WithValue(ctx, measuredPowerReviewKey{}, review), review
}

// distributedPowerFallback 允许原合同完整重摆，避免把某个快布局的实测负荷当成该合同所有布局的下界。
func distributedPowerFallback(policy assignment, review *measuredPowerReview) (assignment, bool) {
	if review == nil || !review.deferred.Load() {
		return policy, false
	}
	policy.completeMeasuredPower = true
	return policy, true
}

type deferredMeasuredPower struct {
	cause error
}

func (d *deferredMeasuredPower) Error() string { return d.cause.Error() }
func (d *deferredMeasuredPower) Unwrap() error { return d.cause }

// IsDeferredLayoutPower 识别已交给规划器先补电的实摆退件；使用：保留原合同的单星后备；边界：普通缺电、未装下机组和静态估算均为假。
func IsDeferredLayoutPower(err error) bool {
	var deferred *deferredMeasuredPower
	return errors.As(err, &deferred)
}

// DeferFastLayoutPower 职责：让已测得的快速布局缺电先试补机组；使用：原全站恢复前；边界：该测值只描述当前布局。
func DeferFastLayoutPower(ctx context.Context, cause error) error {
	review, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview)
	if review == nil || ctx.Err() != nil {
		return nil
	}
	var power *PowerLoadError
	if !errors.As(cause, &power) || !power.MeasuredLayout || power.AvailableMW != nil {
		return nil
	}
	review.deferred.Store(true)
	return &deferredMeasuredPower{cause: cause}
}

// verifyMeasuredPowerFirst 职责：补电候选先过整线验收，失败时恢复原合同完整施工；使用：本轮主验证；边界：不会将暂缓结果写成永久失败。
func verifyMeasuredPowerFirst(
	ctx context.Context, current evaluated, item Result,
	verify func(context.Context, *Result, assignment) (int64, error),
	adjust func(int64, Result, error) (evaluated, bool),
) (evaluated, Result, int64, error) {
	if current.single || len(item.Planets) < 2 || manufacturingSiteCount(item.Planets) != 1 {
		badSite, err := verify(ctx, &item, current.policy)
		return current, item, badSite, err
	}
	review := &measuredPowerReview{}
	original := item
	badSite, err := verify(context.WithValue(ctx, measuredPowerReviewKey{}, review), &item, current.policy)
	if cancelErr := ctx.Err(); cancelErr != nil {
		return current, item, badSite, cancelErr
	}
	if err == nil || !review.deferred.Load() {
		return current, item, badSite, err
	}
	complete := context.WithValue(ctx, completeMeasuredReviewKey{}, true)
	var deferred *deferredMeasuredPower
	if errors.As(err, &deferred) {
		if candidate, ok := adjust(badSite, item, deferred.cause); ok {
			changed := candidate.result
			changed.Repairs = original.Repairs + 1
			if cancelErr := ctx.Err(); cancelErr != nil {
				return current, item, badSite, cancelErr
			}
			if _, repairErr := verify(complete, &changed, candidate.policy); repairErr == nil && ctx.Err() == nil {
				return candidate, changed, 0, nil
			}
		}
	}
	// 复查同星同合同及同搜索档位。原合同可能以不同的塔位、工区与设备布局通过。
	if cancelErr := ctx.Err(); cancelErr != nil {
		return current, item, badSite, cancelErr
	}
	originalSite, originalErr := verify(complete, &original, current.policy)
	return current, original, originalSite, originalErr
}

// manufacturingSiteCount 按制造设备数判断是否有实际制造分工；同星多行只算一个工地，区分零、一、多星即可。
func manufacturingSiteCount(sites []PlanetPlan) int {
	count := 0
	for _, site := range sites {
		for _, row := range site.Plan.Productions {
			if row.MachineCount > 0 {
				count++
				if count == 2 {
					return count
				}
				break
			}
		}
	}
	return count
}

func increasedMeasuredSupply(original, updated Result, planet int64, required float64) bool {
	var old float64
	for _, site := range original.Planets {
		if site.PlanetID == planet && site.Power != nil {
			old = site.Power.PowerMW + site.Power.ExternalGridMW
			break
		}
	}
	for _, site := range updated.Planets {
		if site.PlanetID == planet && site.Power != nil {
			supply := site.Power.PowerMW + site.Power.ExternalGridMW
			return supply > old+1e-6 && supply >= required-1e-6
		}
	}
	return false
}
