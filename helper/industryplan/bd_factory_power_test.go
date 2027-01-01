package industryplan

import (
	"context"
	"errors"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestFactoryPowerReviewFallback(t *testing.T) {
	for _, test := range []struct {
		name   string
		cancel bool
	}{
		{"完整恢复", false},
		{"补电时取消", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			geometry := &FactoryPlacementError{FirstUnplaced: 1, DeferredTemplates: true, Err: errors.New("首星工区待复查")}
			measured := &PowerLoadError{RequiredMW: 2, MeasuredLayout: true, Err: errors.New("另一星实装快路欠电")}
			original := evaluated{result: Result{Planets: []PlanetPlan{{PlanetID: 1}, {PlanetID: 2, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 20}}}}}},
				policy: assignment{fullSearch: map[int64]factorySearchDepth{1: retryQuickFactorySearch}}}
			checks := 0
			verify := func(ctx context.Context, item *Result, p assignment) (int64, error) {
				checks++
				if p.fullSearch[1] != retryQuickFactorySearch || len(item.Planets) != 2 {
					t.Fatal("原合同或复查档位被改变")
				}
				if checks == 1 {
					if !canDeferFactoryDuringReview(ctx) || DeferFastLayoutPower(ctx, measured) == nil {
						t.Fatal("主轮没有开启独立的制造与供电快路")
					}
					if test.cancel {
						return 2, &deferredMeasuredPower{cause: measured}
					}
					return 1, geometry
				}
				if canDeferFactoryDuringReview(ctx) || DeferFastLayoutPower(ctx, measured) != nil {
					t.Fatal("恢复过程再次暂缓制造或供电")
				}
				return 0, nil
			}
			adjust := func(_ int64, _ Result, _ error) (evaluated, bool) {
				if !test.cancel {
					t.Fatal("不能用另一个星球的电力结果代替本轮首个反馈")
				}
				cancel()
				return original, true
			}
			_, _, _, err := verifyMeasuredPowerFirst(ctx, original, original.result, verify, adjust)
			if test.cancel {
				if !errors.Is(err, context.Canceled) || checks != 1 {
					t.Fatalf("取消后继续复查：调用 %d，错误 %v", checks, err)
				}
			} else if checks != 2 || err != nil {
				t.Fatalf("原合同未完成复查：调用 %d，错误 %v", checks, err)
			}
		})
	}
}
