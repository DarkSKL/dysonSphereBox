package industryplan

import (
	"context"
	"errors"
	"sync/atomic"
)

type measuredPowerReviewKey struct{}
type completeMeasuredReviewKey struct{}

// canDeferFactoryDuringReview 在补电候选与原合同恢复中要求完整的制造结果。
func canDeferFactoryDuringReview(ctx context.Context) bool {
	complete, _ := ctx.Value(completeMeasuredReviewKey{}).(bool)
	return !complete
}

type measuredPowerReview struct {
	deferred atomic.Bool
}

// distributedPowerReview 只对已分散制造的大单暂缓快布局已实测的欠电后备。普通布局与单星原路径仍保留。
func distributedPowerReview(ctx context.Context, policy assignment, sites []PlanetPlan) (context.Context, *measuredPowerReview) {
	if policy.completeMeasuredPower || policy.retainedWorksites || !BatchSourceSurvey(ctx) || manufacturingSiteCount(sites) < 2 {
		return ctx, nil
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
