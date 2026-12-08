package planet

import (
	"context"
	"errors"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
)

// TestSourceSurveyMaxRetryKeepsOriginalScope 检查同一位姿必然重复的预检不会二次执行。
func TestSourceSurveyMaxRetryKeepsOriginalScope(t *testing.T) {
	input := ProductionRequest{
		Plan:    industryplan.PlanetPlan{Mines: []industryplan.Mine{{FacilityID: 2316}, {FacilityID: 2316}}},
		Options: ProductionOptions{MaximizeMiningOutput: true},
	}
	first := &Error{Code: "PLANET_MINING_SITE", mineIndex: 0}
	later := &Error{Code: "PLANET_MINING_SITE", mineIndex: 1}
	if sourceSurveyMaxRetry(t.Context(), input, first) != nil ||
		sourceSurveyMaxRetry(t.Context(), input, errors.New("取消")) != nil ||
		sourceSurveyMaxRetry(t.Context(), input, later) != later {
		t.Fatal("只有前序大型矿区可能改变后续矿种的可施工性")
	}
	input.Options.MaximizeMiningOutput = false
	if sourceSurveyMaxRetry(t.Context(), input, later) != nil {
		t.Fatal("未勾选最大化时不能试摆最大化矿区")
	}
}

// TestSourceSurveyBatchKeepsFirstFailureSame 测量默认与联合预检的主要失败相同，附带速率只给完全同合同使用。
func TestSourceSurveyBatchKeepsFirstFailureSame(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: 101, Mines: []industryplan.Mine{
		{ItemID: 1001, FacilityID: 2316, RatePerMinute: 720, SpeedMultiplier: 1.5},
		{ItemID: 1006, FacilityID: 2316, RatePerMinute: 360, SpeedMultiplier: 1.5},
	}}}
	probe := func(ctx context.Context) *Error {
		req := Request{PlanetID: 101}
		_, _, err := placeMining(ctx, &req, input, catalog)
		var issue *Error
		if !errors.As(err, &issue) {
			t.Fatalf("预检应得到真实矿场错误：%v", err)
		}
		return issue
	}
	single := probe(t.Context())
	batched := probe(context.WithValue(t.Context(), sourceSurveyBatchKey{}, true))
	others := batched.SurveyShortfalls()
	if single.Error() != batched.Error() || len(single.SurveyShortfalls()) != 0 ||
		len(others) != 1 || others[0].ItemID != 1006 || others[0].AvailableRatePerMinute != 0 {
		t.Fatalf("预检失效的首项或补充依据错误：%v，%v，%+v", single, batched, others)
	}
	if receipt := MiningFailureRangeFromError(batched); receipt == nil || len(receipt.Failure(800).SurveyShortfalls()) != 0 {
		t.Fatal("改变需求的回执不能携带原先联合矿序数据")
	}
}
