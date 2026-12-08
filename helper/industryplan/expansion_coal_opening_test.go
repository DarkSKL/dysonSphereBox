package industryplan

import (
	"context"
	"errors"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestOpeningSurveyStopsOnlyUnproductiveProbe 核对首档可以独立退回，进入真实施工后继续接受供电和制造修复。
func TestOpeningSurveyStopsOnlyUnproductiveProbe(t *testing.T) {
	parent := t.Context()
	work, cancel := context.WithCancel(parent)
	defer cancel()
	probe := openingSurvey{cancel: cancel}
	miss := &SourcePlacementError{ItemID: coalItemID, Err: errors.New("矿口退件")}
	batch := &siteFeedbackBatch{first: miss, others: []siteFailure{{planetID: 2, err: miss}}}
	probe.observe(batch)
	probe.observe(miss)
	if work.Err() != nil {
		t.Fatal("退件的星球从两个减到一个，应继续尝试")
	}
	probe.observe(miss)
	if work.Err() == nil || parent.Err() != nil {
		t.Fatal("只应结束停滞的额外首档")
	}
	work, cancel = context.WithCancel(parent)
	defer cancel()
	probe = openingSurvey{cancel: cancel}
	probe.observe(batch)
	probe.observe(nil)
	probe.observe(batch)
	if work.Err() != nil {
		t.Fatal("已通过矿源预检后不应中断正常复核")
	}
}

// TestSurveyedCoalStepUsesSamePlanetOnce 验证联合与单矿查勘只取每星最大值，域外证据不能推高试档。
func TestSurveyedCoalStepUsesSamePlanetOnce(t *testing.T) {
	book := Result{Plan: quant.Result{Productions: []quant.Production{{RecipeID: kimberliteRecipeID}}},
		Planets: []PlanetPlan{{PlanetID: 101, Mines: []Mine{{ItemID: coalItemID, Kind: "solid", RatePerMinute: 100}}}},
		Actuals: map[int64]PlanetActual{101: {ConnectedMining: map[int]float64{coalItemID: 100}}}}
	evidence := newExpansionCoalEvidence()
	evidence.checked[101], evidence.scouted[101], evidence.scouted[202] = 104, 108, 3000
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	if got := surveyedCoalStep(ctx, book, 1.25, 1.5); got != 1.34375 {
		t.Fatalf("试档应按一颗星的 108 煤折算到原倍率网格，得到 %g", got)
	}
	evidence.checked[101], evidence.scouted[101] = 0, 100
	if got := surveyedCoalStep(ctx, book, 1.25, 1.5); got != 1.25*expansionTolerance {
		t.Fatalf("已知煤量只够当前订单时，仍应实试更高档，得到 %g", got)
	}
}
