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

// TestSinglePowerRepairRetainsOriginalContracts 验证单星实测缺电后逐次重算燃料，并在新电厂无地时恢复每一份原合同。
// 使用：从正式分工入口核对取货星和电力报价的顺序；边界：此处的验证器只模拟实摆反馈，实体回读另测。
func TestSinglePowerRepairRetainsOriginalContracts(t *testing.T) {
	req := Request{EnablePower: true, EnableFuel: true, TargetPlanetIDs: []int64{101},
		Quant:                     quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 1800}}},
		ConstructionInserterLevel: 3, ConstructionBeltLevel: 3, ConstructionDroneCargo: 25,
		Energy: EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2204, FuelItemID: 1006}}}
	resources := []Resource{{ItemID: 1001, Kind: "solid", Count: 1000}, {ItemID: 1006, Kind: "solid", Count: 1000}}
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: resources},
		{ID: 201, StarID: 2, Buildable: true, ResourcesKnown: true, Resources: resources},
	}}
	for _, test := range []struct {
		name    string
		restore bool
	}{{"两次补电后通过", false}, {"新增机组无地后恢复旧合同", true}} {
		t.Run(test.name, func(t *testing.T) {
			var quotes []PowerPlan
			result, err := Plan(t.Context(), req, world, func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
				if !site.SinglePlanet || site.PlanetID != 101 || site.Power == nil || site.Power.FuelItemID != 1006 {
					t.Fatal("重新报价改变了单星交付或指定燃料")
				}
				quotes = append(quotes, *site.Power)
				if len(quotes) <= 2 {
					cause := &PowerLoadError{RequiredMW: site.Power.PowerMW + 3, MeasuredLayout: true, Err: errors.New("实摆后欠电")}
					if deferred := DeferFastLayoutPower(ctx, cause); deferred != nil {
						return PlanetActual{}, deferred
					}
					t.Fatal("可恢复的实测缺电没有先试同星补电")
				}
				if test.restore && len(quotes) < 5 {
					return PlanetActual{}, &PowerSiteError{FacilityID: 2204, Placed: quotes[0].Count, Err: errors.New("较大电厂无地")}
				}
				return PlanetActual{Ports: site.Ports, Power: site.Power}, nil
			}, nil)
			if err != nil || !result.Verified || len(result.AchievedTargets) != 1 || result.AchievedTargets[0].RatePerMinute != 1800 || len(quotes) < 3 {
				t.Fatalf("报价 %v，实际交付 %v，错误 %v", quotes, result.AchievedTargets, err)
			}
			if quotes[0].Count >= quotes[1].Count || quotes[1].Count >= quotes[2].Count || quotes[2].FuelRatePerMinute <= quotes[1].FuelRatePerMinute {
				t.Fatal("新机组和自用燃料没有同时提高")
			}
			if test.restore {
				if len(quotes) != 5 || !reflect.DeepEqual(quotes[0], quotes[4]) || !reflect.DeepEqual(quotes[1], quotes[3]) {
					t.Fatalf("未完整恢复已暂缓的单星报价：%+v", quotes)
				}
			} else if len(quotes) != 3 {
				t.Fatalf("补电通过后又核验了 %d 份报价", len(quotes)-3)
			}
		})
	}
}

func TestDistributedMeasuredPowerKeepsIndependentOriginalFallback(t *testing.T) {
	base := context.WithValue(t.Context(), batchSourceSurveyKey{}, true)
	policy := assignment{moves: map[string]int64{"a": 4502, "b": 4601}}
	sites := []PlanetPlan{
		{PlanetID: 4502, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 470}}}},
		{PlanetID: 4601, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 32}}}},
		{PlanetID: 31},
	}
	ctx, review := distributedPowerReview(base, policy, sites)
	if review == nil {
		t.Fatal("分散制造候选没有建立欠电反馈")
	}
	geometry := errors.New("静态构筑碰撞")
	if DeferFastLayoutPower(ctx, geometry) != nil {
		t.Fatal("几何失败不能暂缓成可合并的欠电")
	}
	if _, ok := distributedPowerFallback(policy, review); ok {
		t.Fatal("未发生快布局欠电不应创建后备")
	}
	measuredA := &PowerLoadError{RequiredMW: 1738.272, MeasuredLayout: true, Err: errors.New("工地a暂缺电")}
	measuredB := &PowerLoadError{RequiredMW: 145.375, MeasuredLayout: true, Err: errors.New("工地b暂缺电")}
	siteA := PlanetPlan{PlanetID: 4502, Power: &PowerPlan{RequiredMW: 1725}}
	siteB := PlanetPlan{PlanetID: 4601, Power: &PowerPlan{RequiredMW: 143}}
	_, err := layoutBatchFailure([]siteLayoutCheck{
		{input: siteA, err: DeferFastLayoutPower(ctx, measuredA)},
		{input: siteB, err: DeferFastLayoutPower(ctx, measuredB)},
	})
	var group *siteFeedbackBatch
	if !errors.As(err, &group) || !errors.Is(group.first, measuredA) || len(group.others) != 1 || !errors.Is(group.others[0].err, measuredB) {
		t.Fatalf("快布局实测不能按原样进入同批补电：%v", err)
	}
	fallback, ok := distributedPowerFallback(policy, review)
	if !ok || !fallback.completeMeasuredPower || policy.completeMeasuredPower || !reflect.DeepEqual(fallback.moves, policy.moves) {
		t.Fatalf("后备改变了原工位或不允许完整原合同：%+v", fallback)
	}
	if fallback.searchFingerprint(Result{}) == policy.searchFingerprint(Result{}) {
		t.Fatal("原合同完整后备被分工去重丢弃")
	}
	ctx, review = distributedPowerReview(base, fallback, sites)
	if review != nil || DeferFastLayoutPower(ctx, measuredA) != nil {
		t.Fatal("原合同的另一同星布局仍可采用低负荷完整路径")
	}
	for _, ignored := range []struct {
		ctx    context.Context
		policy assignment
		sites  []PlanetPlan
	}{
		{base, assignment{retainedWorksites: true}, sites},
		{t.Context(), policy, sites},
		{base, assignment{dryFactoryHosts: []int64{4502, 4601}}, []PlanetPlan{sites[0], sites[2]}},
	} {
		if _, review = distributedPowerReview(ignored.ctx, ignored.policy, ignored.sites); review != nil {
			t.Fatal("未开启大单并行、正在保留工地或只有单个制造星时不得暂缓")
		}
	}
}
