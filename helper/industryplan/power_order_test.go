package industryplan

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestMeasuredPowerRecoveryOrder(t *testing.T) {
	measured := &PowerLoadError{RequiredMW: 1000.502, MeasuredLayout: true, Err: errors.New("实装缺电")}
	old := evaluated{result: Result{Planets: []PlanetPlan{{PlanetID: 4906, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 20}}}, Power: &PowerPlan{Count: 65, PowerMW: 975}}, {PlanetID: 7}}},
		policy: assignment{fullSearch: map[int64]factorySearchDepth{4906: centerFactorySearch}}}
	next := evaluated{result: Result{Planets: []PlanetPlan{{PlanetID: 4906, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 20}}}, Power: &PowerPlan{Count: 67, PowerMW: 1005}}, {PlanetID: 7}}},
		policy: old.policy}
	for _, testcase := range []struct {
		name                                string
		canPrice, canPlace, separateFailure bool
		expected                            []string
		generators                          int
	}{
		{"补电通过", true, true, false, []string{"快查旧合同", "重算", "完整新合同"}, 67},
		{"原合同较低功耗可建", true, false, false, []string{"快查旧合同", "重算", "完整新合同", "完整旧合同"}, 65},
		{"资源或限制拒绝新合同", false, false, false, []string{"快查旧合同", "重算", "完整旧合同"}, 65},
		{"批内另有优先报错", true, true, true, []string{"快查旧合同", "完整旧合同"}, 65},
	} {
		t.Run(testcase.name, func(t *testing.T) {
			var calls []string
			verify := func(ctx context.Context, item *Result, policy assignment) (int64, error) {
				if policy.fullSearch[4906] != centerFactorySearch {
					t.Fatal("复查改变原搜索档位")
				}
				if item.Planets[0].Power.Count == 67 {
					calls = append(calls, "完整新合同")
					if DeferFastLayoutPower(ctx, measured) != nil {
						t.Fatal("补电后验又被暂缓")
					}
					if !testcase.canPlace {
						return 4906, errors.New("补电新合同的光子或布局未通过")
					}
				} else if deferred := DeferFastLayoutPower(ctx, measured); deferred != nil {
					calls = append(calls, "快查旧合同")
					if testcase.separateFailure {
						return 7, errors.New("另一个星球先失败")
					}
					return 4906, deferred
				} else {
					calls = append(calls, "完整旧合同")
					if !reflect.DeepEqual(item.Planets, old.result.Planets) {
						t.Fatal("原合同内容发生变化")
					}
				}
				item.Actuals = map[int64]PlanetActual{4906: {}, 7: {}}
				return 0, nil
			}
			adjust := func(id int64, original Result, err error) (evaluated, bool) {
				calls = append(calls, "重算")
				if id != 4906 || !errors.Is(err, measured) || !increasedMeasuredSupply(original, next.result, id, measured.RequiredMW) {
					t.Fatal("补电未采用原版实装 MW 与原星")
				}
				return next, testcase.canPrice
			}
			_, result, _, err := verifyMeasuredPowerFirst(t.Context(), old, old.result, verify, adjust)
			if err != nil || result.Planets[0].Power.Count != testcase.generators || len(result.Actuals) != 2 || !reflect.DeepEqual(calls, testcase.expected) {
				t.Fatalf("工位实际调用 %v，机组 %d，错误 %v", calls, result.Planets[0].Power.Count, err)
			}
		})
	}
}

func TestMeasuredPowerOnlyDefersCompletedLayout(t *testing.T) {
	review := &measuredPowerReview{}
	ctx := context.WithValue(t.Context(), measuredPowerReviewKey{}, review)
	capacity := 100.0
	for _, err := range []error{
		&PowerLoadError{RequiredMW: 120, Err: errors.New("静态下界")},
		&PowerLoadError{RequiredMW: 120, AvailableMW: &capacity, MeasuredLayout: true, Err: errors.New("电厂选址失败")},
	} {
		if DeferFastLayoutPower(ctx, err) != nil || review.deferred.Load() {
			t.Fatal("暂缓了已有原版反馈路径")
		}
	}
}
