package industryplan

import (
	"context"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestExpansionFireIceOpeningChoosesInteriorNotFence(t *testing.T) {
	if got := fireIceOpeningFactor(400, 100, 1.35); got != 2 {
		t.Fatalf("应试已验与宽报价倍率之间的对数中点: %g", got)
	}
	if got := fireIceOpeningFactor(900, 100, 2); got != 3 {
		t.Fatalf("没有固定2倍上限: %g", got)
	}
	if got := fireIceOpeningFactor(120, 100, 1.1); got != 0 {
		t.Fatalf("相比原开局未有显著的改进: %g", got)
	}
}

func TestExpansionFireIceOpeningUnverifiedDoesNotMoveBound(t *testing.T) {
	req, _, prior := fireIceFixture()
	for _, passed := range []bool{false, true} {
		var events []string
		result, err := runFireIceOpening(t.Context(), req, 1.8, func(p Progress) {
			if p.Trace != nil {
				events = append(events, p.Trace.Kind+"/"+p.Trace.Reason)
			}
		}, func(_ context.Context, trial Request) (Result, error) {
			if trial.organicOpeningSurvey == nil {
				t.Fatal("先行猜测没有保留原流程的搜索后备")
			}
			if !passed {
				return Result{Status: "infeasible"}, nil
			}
			v := prior
			v.Plan.RawInputs = append(slices.Clone(v.Plan.RawInputs), quant.ItemRate{ItemID: expansionFireIceItemID, RatePerMinute: 100})
			v.Plan.Productions = append(slices.Clone(v.Plan.Productions), quant.Production{RecipeID: expansionFireIceRecipeID, MainItemID: expansionGrapheneID})
			return v, nil
		})
		if err != nil || result.Verified != passed || expansionCanSetUpper(result) || slices.Contains(events, "process-verified/fire-ice") != passed || slices.Contains(events, "process-fallback/fire-ice-opening") == passed {
			t.Fatalf("先行试档错误标记下界、上端或失败：%+v %v %v", result, events, err)
		}
	}
}
