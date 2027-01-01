package industryplan

import (
	"context"
	"errors"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestExpansionCoalRetryUsesMeasuredSourcesWithoutChangingFallback 使用真实煤口量级核对三种回执隔离及普通候选不变。
func TestExpansionCoalRetryUsesMeasuredSourcesWithoutChangingFallback(t *testing.T) {
	const coal = coalItemID
	evidence := newExpansionCoalEvidence()
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	observeExpansionCoalScout(ctx, coal, map[int64]float64{901: 7830, 1201: 5670, 3703: 9720, 1103: 2160, 9999: 2160})
	cause := &siteFeedbackBatch{
		first:          &SourcePlacementError{ItemID: coal, AvailableRatePerMinute: 3330, Err: errors.New("煤口组合落位失败")},
		others:         []siteFailure{{planetID: 901, err: &SourcePlacementError{ItemID: coal, AvailableRatePerMinute: 6570, Err: errors.New("同批另一煤口组合落位失败")}}},
		surveyedMining: map[int]map[int64]float64{coal: {1103: 1800}},
	}
	observeExpansionCoal(ctx, 1201, cause)
	prior := Result{Verified: true, Actuals: map[int64]PlanetActual{
		901: {ConnectedMining: map[int]float64{coal: 7020}},
	}}
	ordinary := assignment{center: 1201, sourceLimits: map[resourceSite]float64{{1201, 1007}: 960},
		excludedSources: map[resourceSite]bool{{3703, coal}: true}}
	planets := map[int64]Planet{901: {Buildable: true}, 1201: {Buildable: true}, 3703: {Buildable: true}, 1103: {Buildable: true}}
	hinted, ok := expansionCoalRetry(ctx, ordinary, &prior, planets)
	rates := hinted.surveyedMining[coal]
	if !ok || hinted.prioritySolid != coal || rates[901] != 7020 || rates[1201] != 5670 || rates[1103] != 1800 || len(rates) != 3 {
		t.Fatalf("应优先整星、联合、单矿，并排除原未选星球：%+v", rates)
	}
	if hinted.sourceLimits[resourceSite{1201, coal}] != 3330 || hinted.sourceLimits[resourceSite{901, coal}] != 7020 ||
		hinted.sourceLimits[resourceSite{1201, 1007}] != 960 || len(hinted.sourceLimits) != 3 {
		t.Fatalf("只有已实接的联合失败可作试算上限，且不能覆盖已验流量：%+v", hinted.sourceLimits)
	}
	if ordinary.prioritySolid != 0 || ordinary.surveyedMining != nil || len(ordinary.sourceLimits) != 1 ||
		evidence.scouted[901] != 7830 || evidence.failed[901] != 6570 {
		t.Fatalf("提示候选篡改了后备或混合原始回执：原 %+v，证据 %+v", ordinary, evidence)
	}
}

// TestExpansionRetainsVerifiedCoalOrderAndOriginalFallback 核对实物采序能跨倍率传递，普通顺序仍可达。
func TestExpansionRetainsVerifiedCoalOrderAndOriginalFallback(t *testing.T) {
	const coal = coalItemID
	seed := &assignment{coalFirstSites: map[int64]bool{1703: true, 2501: true, 1201: true, 9999: true}}
	book := Result{Verified: true, expansionSeed: seed, Planets: []PlanetPlan{
		{PlanetID: 1703, Mines: []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 6300}, {ItemID: 1000, RatePerMinute: 18485}}},
		{PlanetID: 2501, Mines: []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 10710}, {ItemID: 1002, RatePerMinute: 3840}}},
		{PlanetID: 1201, Mines: []Mine{{ItemID: 1000, RatePerMinute: 12525}, {ItemID: coal, Kind: "solid", RatePerMinute: 3330}}},
	}}
	prior := expansionAssignment(book, quant.Result{})
	if len(prior.coalFirstSites) != 2 || !prior.coalFirstSites[1703] || !prior.coalFirstSites[2501] || len(seed.coalFirstSites) != 4 {
		t.Fatalf("只允许继承获选合同真实采序：%+v", prior.coalFirstSites)
	}
	pending := withRetainedCoalFallback([]retainedExpansionSeed{{policy: prior}})
	if len(pending) != 2 || len(pending[0].policy.coalFirstSites) != 2 || pending[1].policy.coalFirstSites != nil {
		t.Fatalf("默认采序后备丢失或优先级反转：%+v", pending)
	}
	evidence := newExpansionCoalEvidence()
	evidence.scouted = map[int64]float64{1703: 8640, 1201: 5670}
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	prior.measuredCoalLocal = map[int64]float64{}
	trial := book
	trial.Planets = append([]PlanetPlan(nil), book.Planets...)
	trial.Planets[0].Mines = append([]Mine(nil), book.Planets[0].Mines...)
	trial.Planets[0].Mines[0].RatePerMinute = 6660
	augmented, ok := probeRetainedCoalOrder(ctx, prior, trial, nil, func(_ context.Context, site PlanetPlan) error {
		if site.PlanetID == 1703 {
			return errors.New("旧来源不够")
		}
		return nil
	}, 1)
	if !ok || len(augmented.coalFirstSites) != 3 || !augmented.coalFirstSites[1201] || len(prior.coalFirstSites) != 2 ||
		trial.Planets[0].Mines[0].RatePerMinute != 6660 {
		t.Fatalf("新现场证据应追加而非清空已验采序，也不能写回原合同：%+v", augmented)
	}
}

// TestExpansionCoalIncrementUsesWinningJointCapacity 不以更早实测抬高同一星已选铁铜煤组合的接驳量。
func TestExpansionCoalIncrementUsesWinningJointCapacity(t *testing.T) {
	const coal = coalItemID
	evidence := newExpansionCoalEvidence()
	evidence.checked[1103] = 2160
	evidence.checked[5103] = 1080
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	prev := Result{Verified: true}
	policy := assignment{retainedWorksites: true, surveyedMining: map[int]map[int64]float64{coal: {1103: 2070, 5103: 990}}}
	got, ok := retainedCoalIncrement(ctx, policy, &prev)
	if !ok || got.measuredCoalLocal == nil || got.surveyedMining[coal][1103] != 2070 || got.surveyedMining[coal][5103] != 990 {
		t.Fatalf("不能把更早组合中的多余90/min看成实际获选合同的余额：%+v", got)
	}
}

// TestExpansionRetainedSeedsResumeAfterPhysicalFailure 核对首个可量化合同失败后仍尝试下一份保留工地合同。
func TestExpansionRetainedSeedsResumeAfterPhysicalFailure(t *testing.T) {
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, newExpansionCoalEvidence())
	const coal, oil = coalItemID, 1007
	planets := map[int64]Planet{204: {Buildable: true}, 1302: {Buildable: true}, 303: {Buildable: true}}
	prior := &Result{Verified: true, Actuals: map[int64]PlanetActual{204: {ConnectedMining: map[int]float64{coal: 4950}}}}
	strict := assignment{retainedWorksites: true, moves: map[string]int64{"原制造块": 1302},
		miningWitnesses: map[int64]any{204: "已验矿区"}, sourceLimits: map[resourceSite]float64{{204, coal}: 4950, {1302, oil}: 400},
		surveyedMining:        map[int]map[int64]float64{coal: {204: 4950}, oil: {1302: 400}},
		preferredMiningRoutes: map[int][]Route{coal: {{FromPlanetID: 204, ToPlanetID: 1302, RatePerMinute: 4950}}}}
	growth := strict
	growth.sourceLimits = nil
	pending := []retainedExpansionSeed{{policy: strict}, {policy: growth, coalGrowth: true}, {policy: growth}}
	calls := 0
	evaluate := func(policy assignment) Result {
		calls++
		return Result{Status: "conditional", Planets: []PlanetPlan{{PlanetID: 204}, {PlanetID: 1302}}}
	}
	first := nextRetainedExpansion(ctx, &pending, prior, planets, evaluate)
	if len(first) != 2 || calls != 1 || len(pending) != 2 || len(first[0].policy.miningWitnesses) != 1 || len(first[1].policy.miningWitnesses) != 0 {
		t.Fatalf("首个合同不应吞掉其他原地变体：调用 %d，候选 %d，待试 %d", calls, len(first), len(pending))
	}
	// 第一份物理合同失败后，新回执须在下一候选量化时读取，而非种子入队时冻结。
	observeExpansionCoalScout(ctx, coal, map[int64]float64{204: 5670, 1302: 9720})
	observeExpansionCoal(ctx, 204, &siteFeedbackBatch{
		first:          &SourcePlacementError{ItemID: coal, AvailableRatePerMinute: 4800, Err: errors.New("联合采集不足")},
		surveyedMining: map[int]map[int64]float64{coal: {303: 4320}},
	})
	second := nextRetainedExpansion(ctx, &pending, prior, planets, evaluate)
	if len(second) != 2 || calls != 2 || len(pending) != 1 {
		t.Fatalf("没有在普通回退前结算带新回执的保留工地候选：调用 %d，候选 %d", calls, len(second))
	}
	got := second[0].policy
	if len(got.sourceLimits) != 1 || got.sourceLimits[resourceSite{204, coal}] != 4950 ||
		got.surveyedMining[coal][1302] != 9720 || got.surveyedMining[coal][303] != 4320 ||
		got.surveyedMining[oil][1302] != 400 || len(got.preferredMiningRoutes[coal]) != 1 || got.moves["原制造块"] != 1302 {
		t.Fatalf("分工应不迁厂、不压旧煤、不锁油，单煤勘只作提示：%+v", got)
	}
	last := nextRetainedExpansion(ctx, &pending, prior, planets, evaluate)
	if calls != 3 || len(last) != 2 || last[0].policy.sourceLimits != nil || len(pending) != 0 {
		t.Fatal("原无约束保留候选应继续可达")
	}
}

// TestExpansionCoalOrderCollectsOnlyCombinedProof 模拟原档水矿交叉占位的真实量级，只留下全前缀通过的余量。
func TestExpansionCoalOrderCollectsOnlyCombinedProof(t *testing.T) {
	const coal = coalItemID
	evidence := newExpansionCoalEvidence()
	evidence.scouted = map[int64]float64{1703: 8640, 1201: 5670, 2501: 10800}
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	policy := assignment{retainedWorksites: true, measuredCoalLocal: map[int64]float64{},
		surveyedMining: map[int]map[int64]float64{coal: {1703: 3060, 1201: 3330, 2501: 9900, 1302: 9720}}}
	book := Result{Planets: []PlanetPlan{
		{PlanetID: 1703, Mines: []Mine{{ItemID: 1000, RatePerMinute: 18485}, {ItemID: coal, Kind: "solid", RatePerMinute: 3060}}},
		{PlanetID: 1201, Mines: []Mine{{ItemID: 1000, RatePerMinute: 12525}, {ItemID: coal, Kind: "solid", RatePerMinute: 3330}}},
		{PlanetID: 2501, Mines: []Mine{{ItemID: 1002, RatePerMinute: 3840}, {ItemID: coal, Kind: "solid", RatePerMinute: 9900}}},
		{PlanetID: 1302, Mines: []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 13669.9}}},
	}}
	calls := 0
	p, ok := probeRetainedCoalOrder(ctx, policy, book, nil, func(_ context.Context, site PlanetPlan) error {
		calls++
		if site.Mines[0].ItemID != coal || len(site.Mines) != 2 || site.Mines[1].RatePerMinute <= 0 {
			t.Fatalf("试探不能隐藏其他矿物：%+v", site.Mines)
		}
		if site.PlanetID == 1703 && site.Mines[0].RatePerMinute > 6300 || site.PlanetID == 1201 {
			return errors.New("同一水矿前缀不足")
		}
		return nil
	}, 1)
	if !ok || calls != 4 || p.sourceLimits != nil || len(p.coalFirstSites) != 2 || !p.coalFirstSites[1703] || !p.coalFirstSites[2501] ||
		p.surveyedMining[coal][1703] != 6300 || p.surveyedMining[coal][1201] != 3330 || p.surveyedMining[coal][2501] != 10800 ||
		policy.surveyedMining[coal][1703] != 3060 || book.Planets[0].Mines[0].ItemID != 1000 {
		t.Fatalf("联合试探改变原计划或误收水矿失败：calls=%d candidate=%+v", calls, p)
	}
	if p.searchFingerprint(book) == policy.searchFingerprint(book) {
		t.Fatal("即使同一矿额，原位顺序也不能被别的候选去重吞掉")
	}
}

func TestImprovesRetainedCoalCoverage(t *testing.T) {
	book := func(first, second float64) Result {
		return Result{Status: "ready", Planets: []PlanetPlan{
			{PlanetID: 701, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: first}}},
			{PlanetID: 1201, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: second}}},
		}}
	}
	old := map[int64]float64{701: 2250}
	measured := map[int64]float64{701: 7110}
	before := book(2250, 6000)
	for _, test := range []struct {
		name  string
		trial Result
		want  bool
	}{
		{"partial physical gain", book(7110, 1140), true},
		{"fully covered", book(7110, 0), true},
		{"same residual", book(7110, 6000), false},
		{"worse residual", book(7110, 7000), false},
		{"new measurement unused", book(2250, 100), false},
		{"infeasible", Result{Status: "missing_resources", Planets: book(7110, 0).Planets}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := improvesRetainedCoalCoverage(before, test.trial, old, measured); got != test.want {
				t.Fatalf("candidate selected = %v; want %v", got, test.want)
			}
		})
	}
}

func TestRetainedCoalWaterSourcesKeepsOriginalFallback(t *testing.T) {
	const coal, water, oil = coalItemID, 1000, 1007
	base := assignment{surveyedMining: map[int]map[int64]float64{coal: {701: 2250}, water: {701: 11700}}, sourceLimits: map[resourceSite]float64{{901, oil}: 3840}}
	src := PlanetPlan{PlanetID: 701, Mines: []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 4860}, {ItemID: water, Kind: "liquid", RatePerMinute: 11700}, {ItemID: oil, Kind: "oil", RatePerMinute: 2520}}}
	alternative := PlanetPlan{PlanetID: 901, Mines: []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: 7830}, {ItemID: oil, Kind: "oil", RatePerMinute: 3840}}}
	world := map[int64]Planet{701: {ID: 701, Buildable: true}, 901: {ID: 901, Buildable: true, Resources: []Resource{{ItemID: water, Kind: "liquid"}}}}
	cause := &SourcePlacementError{ItemID: water, AvailableRatePerMinute: 11100, Err: errors.New("water blocked after coal")}
	calls := 0
	check := func(ctx context.Context, plan PlanetPlan) error {
		calls++
		if calls == 1 && (plan.PlanetID != 701 || plan.Mines[0].RatePerMinute != 4860 || plan.Mines[1].RatePerMinute != 11100 || plan.Mines[2].RatePerMinute != 2520) {
			t.Fatalf("source contract %+v", plan.Mines)
		}
		if calls == 2 && (plan.PlanetID != 901 || plan.Mines[0].RatePerMinute != 7830 || plan.Mines[1].RatePerMinute != 3840 || plan.Mines[2].RatePerMinute != 600 || len(plan.Ports) != 1 || plan.Ports[0].Kind != "export") {
			t.Fatalf("transfer contract %+v", plan)
		}
		return nil
	}
	got, ok := retainedCoalWaterSources(t.Context(), base, src, []PlanetPlan{src, alternative}, world, cause, check)
	if !ok || calls != 2 || got.sourceLimits[resourceSite{701, water}] != 11100 || got.sourceLimits[resourceSite{901, oil}] != 3840 || got.surveyedMining[water][901] != 600 || base.surveyedMining[water][701] != 11700 || len(base.sourceLimits) != 1 || len(alternative.Mines) != 2 {
		t.Fatalf("attempt=%+v base=%+v", got, base)
	}
	calls = 0
	if _, ok := retainedCoalWaterSources(t.Context(), base, src, []PlanetPlan{alternative}, world, cause, func(ctx context.Context, p PlanetPlan) error {
		calls++
		if calls == 2 {
			return errors.New("alternate blocked")
		}
		return nil
	}); ok || calls != 2 {
		t.Fatal("failed substitute must not be offered")
	}
}

func TestExpansionCoalBridgeDoesNotCreateAnUpperBound(t *testing.T) {
	evidence := newExpansionCoalEvidence()
	evidence.failed[701], evidence.scouted[701] = 6480, 7110
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	book := Result{expansionSeed: &assignment{coalFirstSites: map[int64]bool{701: true}}, Planets: []PlanetPlan{{PlanetID: 701, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: 100000}}}}, Actuals: map[int64]PlanetActual{701: {ConnectedMining: map[int]float64{coalItemID: 100155}}}}
	if bridge := expansionCoalBridge(ctx, book, 1.015625, 1.03125, 1.0625); bridge != 1.046875 {
		t.Fatalf("bridge factor=%v", bridge)
	}
	book.Actuals[701] = PlanetActual{ConnectedMining: map[int]float64{coalItemID: 104000}}
	if bridge := expansionCoalBridge(ctx, book, 1.015625, 1.03125, 1.0625); bridge != 0 {
		t.Fatalf("existing room avoids another probe: %v", bridge)
	}
}

func TestRetainedUnusedCoalNeedsTrueMatchingReceipt(t *testing.T) {
	sites := []PlanetPlan{{PlanetID: 701, Mines: []Mine{{ItemID: coalItemID, Kind: "solid", FacilityID: 2316, RatePerMinute: 6480}}},
		{PlanetID: 800, Ports: []Port{{ItemID: coalItemID, Kind: "import", RatePerMinute: 800}}},
		{PlanetID: 3202, Plan: quant.Result{Productions: []quant.Production{{}}}},
		{PlanetID: 6003, Plan: quant.Result{Productions: []quant.Production{{}}}},
		{PlanetID: 4004, Plan: quant.Result{Productions: []quant.Production{{}}}}}
	world := map[int64]Planet{3202: {Buildable: true, Resources: []Resource{{ItemID: coalItemID, Kind: "solid"}}}, 6003: {Buildable: true, Resources: []Resource{{ItemID: coalItemID, Kind: "solid"}}}}
	calls := 0
	got := probeRetainedUnusedCoal(t.Context(), assignment{}, sites, world, map[int64]float64{701: 6480}, 360, 2300, func(_ context.Context, p PlanetPlan) error {
		calls++
		if p.PlanetID == 4004 || len(p.Plan.Productions) != 1 || p.Mines[0].FacilityID != 2316 || p.Ports[1].PeerPlanetID != 800 {
			t.Fatalf("unexpected new mine contract %+v", p)
		}
		if p.PlanetID == 3202 && p.Mines[0].RatePerMinute != 540 {
			return &SourcePlacementError{ItemID: coalItemID, AvailableRatePerMinute: 540, Err: errors.New("one connected miner")}
		}
		return nil
	})
	if got[3202] != 540 || got[6003] != 1080 || calls != 3 || len(sites[2].Mines) != 0 || len(sites[2].Ports) != 0 {
		t.Fatalf("measured=%v calls=%d original=%+v", got, calls, sites[2])
	}
}

func TestProbeRetainedCoalOrderCanKeepOriginalStoneBeforeCoal(t *testing.T) {
	const stone = 1005
	evidence := newExpansionCoalEvidence()
	evidence.scouted[1302] = 9720
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	policy := assignment{measuredCoalLocal: map[int64]float64{1302: 8640}, surveyedMining: map[int]map[int64]float64{coalItemID: {1302: 8640}}}
	book := Result{Planets: []PlanetPlan{{PlanetID: 1302, Mines: []Mine{{ItemID: stone, Kind: "solid", RatePerMinute: 2160}, {ItemID: coalItemID, Kind: "solid", RatePerMinute: 9720}}}}}
	tries := 0
	got, ok := probeRetainedCoalOrder(ctx, policy, book, nil, func(_ context.Context, p PlanetPlan) error {
		tries++
		if p.Mines[0].ItemID == coalItemID {
			return &SourcePlacementError{ItemID: stone, AvailableRatePerMinute: 1980, Err: errors.New("coal first overlaps stone")}
		}
		if p.Mines[0].RatePerMinute != 2160 || p.Mines[1].RatePerMinute != 9720 {
			t.Fatalf("old-order input %+v", p.Mines)
		}
		return nil
	}, 1)
	if !ok || tries != 2 || got.coalFirstSites[1302] || got.surveyedMining[coalItemID][1302] != 9720 || policy.surveyedMining[coalItemID][1302] != 8640 {
		t.Fatalf("attempt %+v original %+v tries=%d", got, policy, tries)
	}
}
