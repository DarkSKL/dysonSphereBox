package industryplan

// 文件职责：验证天然晶体备选的同域准入、用户约束及未决回退。
// 使用：充分开发工艺选择回归；边界：真实采集与电力以服务端工地回放验收。

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestExpansionOrganicOpeningStalledJointBatches(t *testing.T) {
	s := &organicOpeningSurvey{}
	ctx, cancel := s.scope(t.Context())
	defer cancel()
	failed := func(item int, rate float64) error {
		return &SourcePlacementError{ItemID: item, AvailableRatePerMinute: rate, Err: errors.New("接驳不足")}
	}
	s.observe(101, &siteFeedbackBatch{first: failed(1005, 20), others: []siteFailure{{102, failed(coalItemID, 50)}}})
	s.observe(101, failed(1005, 20))
	s.observe(101, failed(coalItemID, 87))
	s.observe(101, failed(1005, 21))
	s.observe(101, failed(coalItemID, 87))
	s.observe(101, failed(1005, 21))
	if s.yielded || ctx.Err() != nil {
		t.Fatal("正向联合变化未被认可")
	}
	s.observe(101, failed(coalItemID, 87))
	if !s.yielded || !errors.Is(ctx.Err(), context.Canceled) || t.Context().Err() != nil {
		t.Fatal("石煤反复退件应只暂停先行试算，不中断父订单")
	}
	working := &organicOpeningSurvey{}
	ctx2, stop := working.scope(t.Context())
	defer stop()
	working.observe(101, nil)
	for range 5 {
		working.observe(101, failed(1005, 0))
	}
	if working.yielded || ctx2.Err() != nil {
		t.Fatal("已经打通矿源后应保留后续完整建设")
	}
}

func TestExpansionOrganicOpeningUsesSameSnapshotAndFuel(t *testing.T) {
	req, world, prior := expansionOrganicFixture()
	world.CheckSourceSites = func(context.Context, PlanetPlan) error { return nil }
	prior.miningSnapshotID = world.SnapshotID
	prior.Planets = []PlanetPlan{{PlanetID: 101, Mines: []Mine{{ItemID: coalItemID, Kind: "solid", RatePerMinute: 11900}}}}
	prior.Actuals = map[int64]PlanetActual{101: {ConnectedMining: map[int]float64{coalItemID: 12000}}}
	prior.EnergyNeeds = []quant.ItemRate{{ItemID: 1803, RatePerMinute: 100}}
	evidence := newExpansionCoalEvidence()
	evidence.failed[101] = 9800
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	low, near, wide := 1.390625, 1.4375, 1.65
	trial, ahead := expansionOrganicOpening(ctx, req, world, prior, low, near, wide, nil)
	if ahead != near*expansionTolerance || trial.Quant.Targets[0].RatePerMinute != req.Quant.Targets[0].RatePerMinute*ahead ||
		!slices.Contains(trial.Quant.Settings.DirectResourceItemIDs, organicCrystalID) ||
		slices.Contains(req.Quant.Settings.DirectResourceItemIDs, organicCrystalID) {
		t.Fatalf("未只放宽一档天然晶体试排：%v, %v", ahead, trial.Quant.Targets)
	}
	prior.EnergyNeeds[0].RatePerMinute = 100000
	if _, ahead = expansionOrganicOpening(ctx, req, world, prior, low, near, wide, nil); ahead != 0 {
		t.Fatal("不能忽略旧工地实耗燃料选择远档")
	}
	prior.EnergyNeeds[0].RatePerMinute = 100
	prior.miningSnapshotID = "other-save"
	if _, ahead = expansionOrganicOpening(ctx, req, world, prior, low, near, wide, nil); ahead != 0 {
		t.Fatal("不能用另一个读档的矿口选择远档")
	}
}

func TestRunExpansionOrganicOpeningKeepsOnlyVerified(t *testing.T) {
	for _, tc := range []struct {
		book Result
		err  error
	}{
		{book: Result{Verified: true, Status: "conditional"}},
		{book: Result{Status: "layout_not_found"}},
		{book: Result{Status: "search_limited"}},
		{err: context.Canceled},
	} {
		next, err := runExpansionOrganicOpening(t.Context(), Request{}, nil, func(req Request) (Result, error) {
			if req.organicOpeningSurvey == nil {
				t.Fatal("跨档试排未绑定联合预检停滞让步")
			}
			return tc.book, tc.err
		})
		if err != nil || next.Verified != tc.book.Verified || !next.Verified && next.Status != "" {
			t.Fatalf("应只采信已验实物，未验档不写上界：%v/%v", next.Status, err)
		}
	}
}

func TestExpansionOrganicOpeningKeepsBothFallbacks(t *testing.T) {
	for _, ordinaryWins := range []bool{true, false} {
		req, world, prior := expansionOrganicFixture()
		prior.Planets = []PlanetPlan{{PlanetID: 101, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: 100}}}}
		prior.Actuals = map[int64]PlanetActual{101: {ConnectedMining: map[int]float64{coalItemID: 100}}}
		world.CheckSourceSites = func(context.Context, PlanetPlan) error { return nil }
		var sequence []string
		run := func(r Request) (Result, error) {
			if r.organicOpeningSurvey != nil {
				sequence = append(sequence, "晶体推测")
				ctx, cancel := r.organicOpeningSurvey.scope(t.Context())
				defer cancel()
				for i := range 5 {
					r.organicOpeningSurvey.observe(101, &SourcePlacementError{ItemID: []int{1005, coalItemID}[i%2], AvailableRatePerMinute: 100, Err: errors.New("接驳不足")})
				}
				if !r.organicOpeningSurvey.yielded {
					t.Fatal("重复联合退件没有让位")
				}
				return Result{}, ctx.Err()
			}
			if slices.Contains(r.Quant.Settings.DirectResourceItemIDs, organicCrystalID) {
				sequence = append(sequence, "晶体完整")
				return Result{Status: "search_limited", LimitStage: "construction"}, nil
			}
			sequence = append(sequence, "原工艺")
			if ordinaryWins {
				return Result{Verified: true, Status: "ready"}, nil
			}
			return Result{Status: "layout_not_found"}, nil
		}
		var events []string
		got, _, err := expansionLayoutTrial(t.Context(), req, world, prior, 1.02, func(p Progress) {
			if p.Trace != nil {
				events = append(events, p.Trace.Kind+"/"+p.Trace.Reason)
			}
		}, run)
		want := []string{"晶体推测", "原工艺"}
		if !ordinaryWins {
			want = append(want, "原工艺", "晶体完整")
		}
		if err != nil || got.Verified != ordinaryWins || !slices.Equal(sequence, want) || expansionCanSetUpper(got) {
			t.Fatalf("让步遗漏原工艺或完整直采后备: %v / %v；%s %v", sequence, want, got.Status, err)
		}
		if len(events) < 3 || events[0] != "process-trial/organic" || events[1] != "process-fallback/organic-joint-stalled" {
			t.Fatalf("天然直采试排与真实停滞回退未报告：%v", events)
		}
		if gotVerified := slices.ContainsFunc(events, func(event string) bool {
			return event == "process-verified/original" || event == "process-verified/kimberlite"
		}); gotVerified != ordinaryWins || slices.Contains(events, "process-verified/organic") {
			t.Fatalf("未通过方案不能获得已验回执：%v", events)
		}
	}
}

func TestExpansionProcessProgressDeduplicatesInheritedProcess(t *testing.T) {
	var events []string
	progress := expansionProcessProgress(func(p Progress) {
		events = append(events, p.Trace.Kind+"/"+p.Trace.Reason)
	})
	for range 2 {
		traceExpansionProcess(progress, "process-trial", "kimberlite")
		traceExpansionProcess(progress, "process-verified", "kimberlite")
	}
	traceExpansionProcess(progress, "process-trial", "organic")
	traceExpansionProcess(progress, "process-fallback", "organic-joint-stalled")
	traceExpansionProcess(progress, "process-trial", "kimberlite")
	traceExpansionProcess(progress, "process-verified", "kimberlite")
	want := []string{"process-trial/kimberlite", "process-verified/kimberlite", "process-trial/organic",
		"process-fallback/organic-joint-stalled", "process-trial/kimberlite", "process-verified/kimberlite"}
	if !slices.Equal(events, want) {
		t.Fatalf("同工艺连续扩产不应刷屏，回切则应该再通知：%v", events)
	}
}

// TestExpansionOrganicBridge 使用同一份已核验合同中的煤与晶体余量，避免把旧工艺的远档当作新工艺已能达到的增幅。
func TestExpansionOrganicBridge(t *testing.T) {
	book := Result{Verified: true, Planets: []PlanetPlan{
		{PlanetID: 1, Mines: []Mine{{ItemID: organicCrystalID, Kind: "solid", FacilityID: 2316, RatePerMinute: 400}}},
		{PlanetID: 2, Mines: []Mine{{ItemID: coalItemID, Kind: "solid", FacilityID: 2316, RatePerMinute: 1000}}},
	}, Actuals: map[int64]PlanetActual{
		1: {ConnectedMining: map[int]float64{organicCrystalID: 540}},
		2: {ConnectedMining: map[int]float64{coalItemID: 1010}},
	}}
	low := 1.45
	if next := expansionOrganicBridge(book, low, 1.66); next != low*expansionTolerance {
		t.Fatalf("实际煤余量只够小步，应先试相邻档，得到 %g", next)
	}
	if next := expansionOrganicBridge(book, low, low*1.03); next != 0 {
		t.Fatalf("接近的远档应直接核验，得 %g", next)
	}
	delete(book.Actuals, 1)
	if next := expansionOrganicBridge(book, low, 1.66); next != 0 {
		t.Fatalf("晶体没有实接回执，不应插档，得 %g", next)
	}
}

func expansionOrganicFixture() (Request, World, Result) {
	req := Request{CenterPlanetID: 101, Preference: "construction", DevelopFully: true,
		Dyson: DysonSettings{Mode: "external"},
		Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 300}},
			Settings: quant.Settings{MineralizeList: map[string]bool{"临界光子": true}}}}
	dataset, _ := quant.LoadVanillaDataset("Vanilla")
	req.Quant.Scheme.SchemeForRecipe = make([]quant.RecipeScheme, len(dataset.Recipes))
	for i, recipe := range dataset.Recipes {
		if recipe.Proliferator&2 != 0 {
			req.Quant.Scheme.SchemeForRecipe[i] = quant.RecipeScheme{IncreasePoints: 4, ProductionMode: 2}
		}
	}
	world := World{SnapshotID: "save", RecipeUnlocked: func(int) bool { return true }, Planets: []Planet{{
		ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{
			{ItemID: organicCrystalID, Kind: "solid", Source: "saved", Count: 32, CapacityPerMinute: 360, UnitRatePerMinute: 60},
			{ItemID: kimberliteItemID, Kind: "solid", Source: "saved", Count: 32, CapacityPerMinute: 10000, UnitRatePerMinute: 60},
		}}}}
	best := Result{Verified: true, Plan: quant.Result{Productions: []quant.Production{{RecipeID: kimberliteRecipeID}}}}
	return req, world, best
}

func TestExpansionOrganicScopeAndConstraints(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Request, *World)
		offer  bool
	}{
		{name: "同域矿可与金伯利并用", offer: true},
		{name: "晶体显式配方", mutate: func(q *Request, _ *World) { q.Quant.Scheme.ItemRecipeChoices = map[string]int{"有机晶体": 1} }},
		{name: "晶体玩家外供", mutate: func(q *Request, _ *World) { q.Quant.Settings.MineralizeList["有机晶体"] = true }},
		{name: "不允许本星采矿", mutate: func(q *Request, _ *World) { v := false; q.EnableMining = &v }},
		{name: "有机晶体尚未解锁", mutate: func(_ *Request, w *World) { w.RecipeUnlocked = func(i int) bool { return i != organicCrystalRecipeID } }},
		{name: "光子明确零额度", mutate: func(q *Request, _ *World) { v := 0.; q.Dyson.ExternalPhotonLimitPerMinute = &v }},
		{name: "同域无天然晶体", mutate: func(_ *Request, w *World) { w.Planets[0].Resources = w.Planets[0].Resources[1:] }},
		{name: "气巨星不是地面矿", mutate: func(_ *Request, w *World) { w.Planets[0].Resources[0].Kind = "orbital" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, world, best := expansionOrganicFixture()
			if tc.mutate != nil {
				tc.mutate(&req, &world)
			}
			got, ok, err := expansionOrganicRequest(t.Context(), req, world, best, nil)
			if ok != tc.offer || err != nil {
				baseline := req.Quant
				baseline.Scheme.ItemRecipeChoices = map[string]int{"金刚石": 2}
				old, oldErr := quant.Solve(t.Context(), baseline)
				baseline.Settings.DirectResourceItemIDs = []int{organicCrystalID}
				new, newErr := quant.Solve(t.Context(), baseline)
				t.Fatalf("备选=%t, 应为 %t: %v；煤 %g→%g，机器 %d→%d，MW %g→%g，外供 %v→%v，量化错误 %v / %v", ok, tc.offer, err,
					recipeItemRate(old.RawInputs, coalItemID), recipeItemRate(new.RawInputs, coalItemID),
					old.MachineCount, new.MachineCount, old.PowerMW, new.PowerMW, old.ExternalInputItemIDs, new.ExternalInputItemIDs, oldErr, newErr)
			}
			if ok && (!slices.Contains(got.Quant.Settings.DirectResourceItemIDs, organicCrystalID) || got.Quant.Scheme.ItemRecipeChoices["金刚石"] != 2 || req.Quant.Scheme.ItemRecipeChoices != nil || len(req.Quant.Settings.DirectResourceItemIDs) != 0) {
				t.Fatal("丢失金伯利工艺或原玩家请求被修改")
			}
		})
	}
}

func TestExpansionOrganicFallbackRetainsUnresolved(t *testing.T) {
	req, world, prior := expansionOrganicFixture()
	prior.Plan.RawInputs = []quant.ItemRate{{ItemID: organicCrystalID, RatePerMinute: 48}}
	ordinary := Result{Status: "layout_not_found"}
	organic := Result{Status: "search_limited", LimitStage: "local-layout"}
	var choices []bool
	run := func(q Request) (Result, error) {
		auto := slices.Contains(q.Quant.Settings.DirectResourceItemIDs, organicCrystalID)
		choices = append(choices, auto)
		if auto {
			return organic, nil
		}
		return ordinary, nil
	}
	got, _, err := expansionLayoutTrial(t.Context(), req, world, prior, 1.02, nil, run)
	if err != nil || !slices.Equal(choices, []bool{true, false, false}) || expansionCanSetUpper(got) || got.LimitStage != organic.LimitStage {
		t.Fatalf("直采未决或原工艺后备丢失：%v %v %v", choices, got.LimitStage, err)
	}
	choices = nil
	ordinary = Result{Verified: true, Status: "ready"}
	got, _, err = expansionLayoutTrial(t.Context(), req, world, prior, 1.02, nil, run)
	if err != nil || !got.Verified || !slices.Equal(choices, []bool{true, false}) {
		t.Fatalf("原工艺核验通过未保留：%v %t %v", choices, got.Verified, err)
	}
	choices = nil
	organic = prior
	got, combo, err := expansionLayoutTrial(t.Context(), req, world, prior, 1.02, nil, run)
	if err != nil || !got.Verified || !combo || !slices.Equal(choices, []bool{true}) {
		t.Fatalf("直采与金伯利通过后仍尝试原方案：%v %t %t %v", choices, got.Verified, combo, err)
	}
}

func TestExpansionOrganicPrioritizesJointCoalDeficit(t *testing.T) {
	req, world, prior := expansionOrganicFixture()
	prior.Planets = []PlanetPlan{{PlanetID: 101, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: 100}}}}
	prior.Actuals = map[int64]PlanetActual{101: {ConnectedMining: map[int]float64{coalItemID: 101}}}
	evidence := newExpansionCoalEvidence()
	evidence.checked[101], evidence.scouted[101] = 102, 110
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	if expansionCoalPressure(ctx, prior, Result{}, 1.04) {
		t.Fatal("普通煤压信号应被独立勘查值覆盖，测试未命中原分歧")
	}
	if preferOrganicForJointCoal(ctx, prior, 1.04) {
		t.Fatal("没有真实煤源退件不改变顺序")
	}
	evidence.failed[102] = 90
	if preferOrganicForJointCoal(ctx, prior, 1.04) {
		t.Fatal("不借其它星域的退件作本域煤压")
	}
	evidence.failed[101] = 90
	if !preferOrganicForJointCoal(ctx, prior, 1.04) || preferOrganicForJointCoal(ctx, prior, 1.005) {
		t.Fatal("只在已验工地的联合实接低于增长需求时优先")
	}
	unverified := prior
	unverified.Verified = false
	if preferOrganicForJointCoal(ctx, unverified, 1.04) {
		t.Fatal("未验合同不应作为已验联合证据")
	}
	incomplete := prior
	incomplete.Actuals = nil
	if preferOrganicForJointCoal(ctx, incomplete, 1.04) {
		t.Fatal("缺失实接收据不能当零产能")
	}
	var order []bool
	got, _, err := expansionLayoutTrial(ctx, req, world, prior, 1.04, nil, func(q Request) (Result, error) {
		auto := slices.Contains(q.Quant.Settings.DirectResourceItemIDs, organicCrystalID)
		order = append(order, auto)
		if auto {
			return Result{Status: "search_limited", LimitStage: "local-layout"}, nil
		}
		return Result{Verified: true, Status: "ready"}, nil
	})
	if err != nil || !got.Verified || !slices.Equal(order, []bool{true, false}) {
		t.Fatalf("顺序调整不能阻止原工艺成功回退: %v %v %v", order, got.Verified, err)
	}
}
