package industryplan

import (
	"context"
	"errors"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestBatchSurveyDependsOnMachineLoadNotMinerSize 职责：核对大小矿机共享高负荷批反馈阈值。
// 使用：最大化订单的候选派工回归。边界：低负荷和未最大化的施工不改变派工。
func TestBatchSurveyDependsOnMachineLoadNotMinerSize(t *testing.T) {
	for _, facility := range []int{2301, 2316} {
		req := Request{Mining: MiningSettings{FacilityID: facility, MaximizeOutput: true}}
		if BatchSourceSurvey(withBatchSourceSurvey(t.Context(), req, 16383)) || !BatchSourceSurvey(withBatchSourceSurvey(t.Context(), req, 16384)) {
			t.Fatalf("矿机 %d 应仅在达到负荷阈值时合并反馈", facility)
		}
		req.Mining.MaximizeOutput = false
		if BatchSourceSurvey(withBatchSourceSurvey(t.Context(), req, 32768)) {
			t.Fatalf("矿机 %d 未开启最大化，不应改变反馈派工", facility)
		}
	}
}

// TestRepairReopensUnsurveyedSources 缩紧已查矿源后，订单才应精算真正能补缺的下一颗星。
func TestRepairReopensUnsurveyedSources(t *testing.T) {
	const coal = 1006
	req := Request{Mining: MiningSettings{FacilityID: 2316}}
	base := quant.Result{RawInputs: []quant.ItemRate{{ItemID: coal, RatePerMinute: 100}}}
	known := []Resource{{ItemID: coal, Kind: "solid", CapacityPerMinute: 150, UnitRatePerMinute: 30}}
	ids := []int64{1, 2}
	planets := map[int64]Planet{
		1: {ID: 1, Buildable: true, ResourcesKnown: true, Resources: known},
		2: {ID: 2, Buildable: true, Resources: []Resource{{ItemID: coal, Kind: "solid"}}},
	}
	world := World{ResolveResources: func(_ context.Context, id int64) ([]Resource, bool, error) {
		if id != 2 {
			t.Fatalf("重复调查已经确认的矿源 %d", id)
		}
		return known, true, nil
	}}
	progress := func(Progress) {}
	if inspected, _, err := resolveCandidateResources(t.Context(), req, world, base, planets, ids, 2, progress); err != nil || inspected != 0 {
		t.Fatalf("理论容量够时不应调查：%d, %v", inspected, err)
	}
	capacity := assignment{sourceLimits: map[resourceSite]float64{{1, coal}: 30}}
	if inspected, _, err := resolveCandidateResources(t.Context(), req, world, base, planets, ids, 2, progress, capacity); err != nil || inspected != 1 {
		t.Fatalf("真实容量不足应调查并补缺：%d, %v", inspected, err)
	}
}

// TestSurveyBatchLeavesSingleRepair 证明同矿区反馈可以并入，但不改变原先只修第一种资源的候选。
func TestSurveyBatchLeavesSingleRepair(t *testing.T) {
	miss := &SourcePlacementError{ItemID: 1006, AvailableRatePerMinute: 360, OtherMines: []SourcePlacementLimit{
		{ItemID: 1005, AvailableRatePerMinute: 720},
		{ItemID: 1007},
	}}
	single, ok := repairAssignment(assignment{}, Result{}, 101, miss, nil, nil)
	if !ok {
		t.Fatal("应可修复首个煤矿容量")
	}
	batch, ok := combineSourcePlacementLimits(single, Result{}, 101, miss, nil, nil)
	if !ok || len(single.sourceLimits) != 1 || single.sourceLimits[resourceSite{101, 1006}] != 360 ||
		batch.sourceLimits[resourceSite{101, 1006}] != 360 || batch.sourceLimits[resourceSite{101, 1005}] != 720 ||
		!batch.excludedSources[resourceSite{101, 1007}] || len(single.excludedSources) != 0 {
		t.Fatalf("联合与原后备不一致：%+v，%+v", batch, single)
	}
}

// TestSurveyBatchRetainsOnlyPassedContracts 区分本轮已通过的矿区和仅给出试摆限额的失败矿区。
func TestSurveyBatchRetainsOnlyPassedContracts(t *testing.T) {
	const coal = 1006
	ctx := context.WithValue(t.Context(), batchSourceSurveyKey{}, true)
	jobs := []siteLayoutCheck{
		{input: PlanetPlan{PlanetID: 1, Mines: []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 360}}}},
		{input: PlanetPlan{PlanetID: 2, Mines: []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 720}}},
			err: &SourcePlacementError{ItemID: coal, AvailableRatePerMinute: 360, Description: "本矿场缺煤"}},
	}
	id, err := collectSourceSurvey(ctx, jobs)
	batch, ok := err.(*siteFeedbackBatch)
	if id != 2 || !ok || len(batch.surveyedMining[coal]) != 1 || batch.surveyedMining[coal][1] != 360 {
		t.Fatalf("首失败或成功矿区凭证错误：星 %d，%+v", id, err)
	}
}

// TestExactLayoutReuseRetainsSourceFeedback 核对跨倍率已实摆的矿区无需重复预检，改过矿量的工地仍能触发真实反馈。
func TestExactLayoutReuseRetainsSourceFeedback(t *testing.T) {
	const coal = 1006
	ctx := context.WithValue(t.Context(), batchSourceSurveyKey{}, true)
	proven := PlanetPlan{PlanetID: 1, Mines: []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 360}}}
	old := PlanetPlan{PlanetID: 2, Mines: []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 720}}}
	changed := old
	changed.Mines = []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 800}}
	prior := Result{Verified: true, Planets: []PlanetPlan{proven, old},
		Actuals: map[int64]PlanetActual{1: {}, 2: {}}}
	calls := 0
	world := World{CheckSourceSites: func(_ context.Context, p PlanetPlan) error {
		calls++
		if p.PlanetID != 2 || p.Mines[0].RatePerMinute != 800 {
			t.Fatalf("预检了已有完整回执或不同合同：%+v", p)
		}
		return &SourcePlacementError{ItemID: coal, AvailableRatePerMinute: 720, Description: "本矿区曾实接720"}
	}}
	current := Result{Planets: []PlanetPlan{proven, changed}}
	id, err := verifyCandidate(ctx, &current, prior, assignment{}, world, func(context.Context, PlanetPlan) (PlanetActual, error) {
		t.Fatal("矿区预检未通过，不应启动整星新摆位")
		return PlanetActual{}, nil
	}, func(Progress) {})
	var batch *siteFeedbackBatch
	if id != 2 || !errors.As(err, &batch) || batch.surveyedMining[coal][1] != 360 || calls != 1 {
		t.Fatalf("预检或同批成功矿源回执丢失：calls %d, site %d, %v", calls, id, err)
	}
}

func TestMergeRetainedSurveyedSourcesPreservesDirectRoutesAndLimits(t *testing.T) {
	const coal, water, oil = 1006, 1000, 1007
	base := assignment{retainedWorksites: true, surveyedMining: map[int]map[int64]float64{coal: {701: 7110, 901: 7470}, water: {2503: 3225}}, preferredMiningRoutes: map[int][]Route{coal: {{FromPlanetID: 701, ToPlanetID: 2601, RatePerMinute: 4512}}}, sourceLimits: map[resourceSite]float64{{901, coal}: 7830}, excludedSources: map[resourceSite]bool{{204, oil}: true}}
	passed := map[int]map[int64]float64{coal: {701: 6480, 901: 8100, 3202: 540}, water: {2503: 3225, 1504: 975}, oil: {204: 4800, 303: 2642}}
	got, ok := mergeRetainedSurveyedSources(base, passed, coal)
	if !ok || got.surveyedMining[coal][701] != 7110 || got.surveyedMining[coal][901] != 7830 || got.surveyedMining[coal][3202] != 540 || got.surveyedMining[water][1504] != 975 || got.surveyedMining[oil][204] != 0 || got.surveyedMining[oil][303] != 2642 || len(got.sourceLimits) != 1 || got.preferredMiningRoutes[coal][0].RatePerMinute != 4512 {
		t.Fatalf("combined=%+v", got)
	}
	if base.surveyedMining[coal][901] != 7470 || base.surveyedMining[water][1504] != 0 || base.surveyedMining[oil] != nil {
		t.Fatalf("original=%+v", base)
	}
	if _, ok := mergeRetainedSurveyedSources(base, passed, 1003); ok {
		t.Fatal("no measured gain for the failed item")
	}
}

func TestSurveyedGainsRequireAllReportedMaterialShortfalls(t *testing.T) {
	const water, coal, oil = 1000, 1006, 1007
	book := Result{Planets: []PlanetPlan{
		{PlanetID: 2503, Mines: []Mine{{ItemID: water, RatePerMinute: 3344.5}}},
		{PlanetID: 6005, Mines: []Mine{{ItemID: coal, RatePerMinute: 5006.56657}}},
	}}
	first := &SourcePlacementError{ItemID: water, AvailableRatePerMinute: 3225, Err: errors.New("limited shoreline")}
	coalFailure := &SourcePlacementError{ItemID: coal, AvailableRatePerMinute: 4320, Err: errors.New("bounded coal contractor")}
	batch := &siteFeedbackBatch{others: []siteFailure{{planetID: 6005, err: coalFailure}, {planetID: 6005, err: coalFailure}}}
	base := assignment{surveyedMining: map[int]map[int64]float64{water: {901: 862.18, 1504: 679.3877}, coal: {204: 4950}, oil: {303: 1562}}}
	for _, tc := range []struct {
		name                         string
		waterGain, coalGain, oilGain float64
		want                         bool
	}{
		{"r22 small water and unrelated oil", 9.2837, 0, 400, false},
		{"first covered but next coal still short", 120, 680, 0, false},
		{"same coal failure counted once", 120, 690, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pick := assignment{surveyedMining: map[int]map[int64]float64{water: {901: 862.18 + tc.waterGain, 1504: 679.3877}, coal: {204: 4950 + tc.coalGain}, oil: {303: 1562 + tc.oilGain}}}
			if got := surveyedGainsCoverShortfalls(base, pick, book, 2503, first, batch); got != tc.want {
				t.Fatalf("first=%v want %v", got, tc.want)
			}
		})
	}
}
