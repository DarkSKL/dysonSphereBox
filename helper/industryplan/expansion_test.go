package industryplan

// 文件职责：验证扩产裁剪范围后的配置引用；使用：充分开发回归；边界：合成布局回执只验证规划契约，不代替真实落位测试。

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"DysonSphereBox/helper/quant"
)

func TestExpansionOilEvidenceKeepsUnhintedGrowth(t *testing.T) {
	hints := map[int64]float64{}
	ctx := context.WithValue(t.Context(), expansionOilKey{}, hints)
	cause := errors.New("真实接驳反馈")
	observeExpansionOil(ctx, 1802, &siteFeedbackBatch{
		first: &SourcePlacementError{ItemID: 1007, AvailableRatePerMinute: 5400, Err: cause},
		others: []siteFailure{
			{planetID: 204, err: &SourcePlacementError{ItemID: 1007, AvailableRatePerMinute: 4320, Err: cause}},
			{planetID: 303, err: &SourcePlacementError{ItemID: 1007, AvailableRatePerMinute: 0, Err: cause}},
		},
	})
	observeExpansionOil(ctx, 1802, &SourcePlacementError{ItemID: 1007, AvailableRatePerMinute: 6120, Err: cause})
	observeExpansionOil(ctx, 3103, &SourcePlacementError{ItemID: 1007, AvailableRatePerMinute: 2880, Err: cause})
	old := resourceSite{planetID: 1802, itemID: 1007}
	original := assignment{sourceLimits: map[resourceSite]float64{old: 6480}}
	hinted, ok := expansionOilPolicy(ctx, original, map[int64]Planet{1802: {Buildable: true}, 204: {Buildable: true}, 303: {Buildable: true}})
	if !ok || hinted.sourceLimits[old] != 5400 || hinted.sourceLimits[resourceSite{planetID: 204, itemID: 1007}] != 4320 || len(hinted.sourceLimits) != 2 ||
		len(original.sourceLimits) != 1 || original.sourceLimits[old] != 6480 {
		t.Fatalf("候选应沿用正原油回执但不能改变不带提示的后备：%+v，旧 %+v", hinted.sourceLimits, original.sourceLimits)
	}
}

// TestExpansionOilFirstAvoidsOrdinaryCandidate 端到端核对选中工地的提示优先，及不限定新油口的后备。
func TestExpansionOilFirstAvoidsOrdinaryCandidate(t *testing.T) {
	for _, rejectHint := range []bool{false, true} {
		order := Request{Preference: "construction", CenterPlanetID: 103,
			TargetPlanetIDs: []int64{103},
			Quant:           quant.Request{Targets: []quant.Target{{ItemID: 1007, RatePerMinute: 260}}}}
		const oil = 1007
		world := World{Planets: []Planet{
			{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{10000, 0, 0}, Resources: []Resource{{ItemID: oil, Kind: "oil", CapacityPerMinute: 100, UnitRatePerMinute: 10}}},
			{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{20000, 0, 0}, Resources: []Resource{{ItemID: oil, Kind: "oil", CapacityPerMinute: 250, UnitRatePerMinute: 10}}},
			{ID: 103, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{0, 0, 0}},
		}}
		receipt := func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
			return PlanetActual{Ports: site.Ports, Power: site.Power}, nil
		}
		base, err := planOnce(t.Context(), order, world, receipt, nil, nil)
		if err != nil || !base.Verified || len(base.Planets) != 3 {
			t.Fatalf("基础合同不含两个油源和交付星：%+v，%v", base.Planets, err)
		}
		order.Quant.Targets[0].RatePerMinute = 280
		ctx := context.WithValue(t.Context(), expansionOilKey{}, map[int64]float64{102: 200})
		var firstRate float64
		var ordinary int
		trial, err := planOnce(ctx, order, world, func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
			if site.PlanetID == 102 {
				if firstRate == 0 {
					firstRate = site.Mines[0].RatePerMinute
				}
				if rejectHint && site.Mines[0].RatePerMinute <= 200 {
					return PlanetActual{}, errors.New("半量油路因本地已有布局无法完成末段施工")
				}
			}
			return receipt(ctx, site)
		}, func(p Progress) {
			if p.Trace != nil && p.Trace.Kind == "assignment-probe" {
				ordinary++
			}
		}, &base)
		if err != nil || !trial.Verified || firstRate != 200 || !rejectHint && ordinary != 0 {
			t.Fatalf("原油提示未按预期首试，拒绝提示=%t，首验油量=%g，普通候选=%d，结果=%q，%v，%v", rejectHint, firstRate, ordinary, trial.Status, trial.Warnings, err)
		}
		if rejectHint {
			if got := surveyedMineRates(trial)[oil][102]; got <= 200 {
				t.Fatalf("提示方案未通过后，必须放开限额并允许新建油井，实际 %.2f", got)
			}
		}
	}
}

// TestExpansionStartsFromMeasuredLoad 固定上档燃料和负荷只作为扩产初值，不写回已验结果或改变原始交付目标。
func TestExpansionStartsFromMeasuredLoad(t *testing.T) {
	prior := Result{Verified: true, AchievedTargets: []quant.Target{{ItemID: 6006, RatePerMinute: 2000}},
		EnergyNeeds:   []quant.ItemRate{{ItemID: 1803, RatePerMinute: 160}},
		Planets:       []PlanetPlan{{PlanetID: 101, Power: &PowerPlan{FacilityID: 2210, RequiredMW: 200}}},
		Actuals:       map[int64]PlanetActual{101: {Power: &PowerPlan{RequiredMW: 210}}},
		expansionSeed: &assignment{powerMultipliers: map[int64]float64{101: 1.2}}}
	base := quant.Result{Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 2250}}}
	policy := expansionAssignment(prior, base)
	if len(policy.initialFuel) != 1 || policy.initialFuel[0].RatePerMinute != 180 ||
		policy.powerMultipliers[101] != 1.26 || policy.preferredAutoPower[101] != 2210 {
		t.Fatalf("扩产没有沿用上档实装燃料或负荷：%+v", policy)
	}
	if prior.EnergyNeeds[0].RatePerMinute != 160 || prior.expansionSeed.powerMultipliers[101] != 1.2 {
		t.Fatal("扩产试算改写了已通过的上档合同")
	}
}

// TestExpansionIgnoresUnusedReferences 职责：确认未使用的配置星不会令扩产虚假停止；使用：仓储、能源和接收声明回归；边界：不能借用未获选星的矿量或增大戴森球额度。
func TestDevelopmentSingleWorksitePreservesReferencesAndTarget(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*Request)
		photons bool
	}{
		{name: "unused_warehouse", prepare: func(req *Request) { req.StoragePlanetID = 102 }},
		{name: "unused_energy_override", prepare: func(req *Request) {
			req.Energy.Overrides = []EnergyOverride{{PlanetID: 102, Choice: EnergyChoice{Mode: "fixed", FacilityID: 2209, ChargePlanetID: 201}}}
		}},
		{name: "unused_receivers", prepare: func(req *Request) {
			req.Dyson = DysonSettings{Mode: "sphere", Supplies: []DysonSupply{
				{StarID: 1, PlanetIDs: []int64{102}, AvailableMW: 240, Efficiency: 1, Uptime: 1},
				{StarID: 2, PlanetIDs: []int64{201}, AvailableMW: 120, Efficiency: 1, Uptime: 1},
			}}
		}},
		{name: "active_receiver_keeps_original_budget", photons: true, prepare: func(req *Request) {
			req.StoragePlanetID = 102
			req.Quant.Targets = append(req.Quant.Targets, quant.Target{ItemID: 1208, RatePerMinute: 3})
			req.Dyson = DysonSettings{Mode: "sphere", Supplies: []DysonSupply{
				{StarID: 1, PlanetIDs: []int64{101, 102}, AvailableMW: 240, Efficiency: 1, Uptime: 1},
				{StarID: 2, PlanetIDs: []int64{201}, AvailableMW: 120, Efficiency: 1, Uptime: 1},
			}}
		}},
		{name: "disabled_charging_reference", prepare: func(req *Request) {
			req.Energy.Default = EnergyChoice{Mode: "fixed", FacilityID: 2209, ChargePlanetID: 102}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := Request{DevelopFully: true, CenterPlanetID: 101, Profile: "low",
				Quant:  quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 30}}},
				Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}},
			}
			tc.prepare(&req)
			world := World{Planets: []Planet{
				{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{{ItemID: 1001, Kind: "solid", Count: 4}}},
				{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{10000, 0, 0}, Resources: []Resource{{ItemID: 1001, Kind: "solid", Count: 100}}},
				{ID: 201, StarID: 2, Buildable: true, ResourcesKnown: true, Position: [3]float64{2000000, 0, 0}, Resources: []Resource{{ItemID: 1001, Kind: "solid", Count: 1000}}},
			}}
			before, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			result, err := Plan(ctx, req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
				if site.PlanetID != 101 {
					t.Fatalf("扩产使用了首轮之外的星球 %d", site.PlanetID)
				}
				return PlanetActual{Ports: site.Ports, Power: site.Power}, nil
			}, nil)
			if err != nil || !result.Verified || len(result.AchievedTargets) != len(req.Quant.Targets) || result.AchievedTargets[0].RatePerMinute != 30 {
				t.Fatalf("充分开发不得改动原始净交付：目标 %+v，状态 %s，警告 %v，错误 %v", result.AchievedTargets, result.Status, result.Warnings, err)
			}
			d := result.Development
			if len(result.Planets) != 1 || result.Planets[0].PlanetID != 101 || d == nil || !d.Completed ||
				d.BaselinePlanets != 1 || d.FinalPlanets != 1 || d.Attempts != 0 || len(d.RemovedPlanetIDs) != 0 {
				t.Fatalf("已核验单星应直接完成：星球 %+v，合并报告 %+v", result.Planets, d)
			}
			if tc.photons {
				photon := result.Planets[0].Photons
				if result.AchievedTargets[1].RatePerMinute != 3 || photon == nil || photon.Count != 1 || photon.RatePerMinute != 3 || photon.SpherePowerMW != 120 || photon.Efficiency != 1 || photon.Uptime != 1 {
					t.Fatalf("过滤额外接收星改变了原戴森球额度：%+v", photon)
				}
			}
			after, err := json.Marshal(req)
			if err != nil || string(before) != string(after) {
				t.Fatal("扩产改写了用户的原始配置", err)
			}
		})
	}
}

// TestExpansionOpeningUsesDiscountedSiteEvidence models the two archived first-book
// coal ledgers without claiming that their independent scouting receipts are feasible together.
func TestExpansionOpeningUsesDiscountedSiteEvidence(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		coal, delivered, alternate float64
	}{
		{"r22-white10000", 273124.998, 273690, 10080},
		{"r22-white6000", 163898.629, 164610, 6660},
	} {
		t.Run(tc.name, func(t *testing.T) {
			book := Result{Verified: true, miningSnapshotID: "frozen-world",
				Planets: []PlanetPlan{
					{PlanetID: 101, Mines: []Mine{{ItemID: coalItemID, FacilityID: 2316, RatePerMinute: tc.coal}}},
					{PlanetID: 102, Mines: []Mine{{ItemID: 1003, FacilityID: 2316, RatePerMinute: 2000}}},
				},
				Actuals: map[int64]PlanetActual{
					101: {ConnectedMining: map[int]float64{coalItemID: tc.delivered}},
					102: {ConnectedMining: map[int]float64{1003: 2200}},
				},
			}
			evidence := newExpansionCoalEvidence()
			evidence.scouted[101] = tc.delivered + tc.alternate
			ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
			if !expansionFirstCoalJump(ctx, book, expansionProbe(book)) {
				t.Fatal("已验既有固矿加折扣后的本域煤证据应优先安排一次较近试算")
			}
			book.Actuals[102].ConnectedMining[1003] = 2010
			if expansionFirstCoalJump(ctx, book, expansionProbe(book)) {
				t.Fatal("不能忽略另一固矿已证出带不足")
			}
			book.Actuals[102].ConnectedMining[1003] = 2200
			evidence.scouted[101] = tc.delivered + tc.coal*.02
			evidence.checked[101] = evidence.scouted[101] // 同一星不能叠两次。
			evidence.scouted[999] = 1e8                   // 不属于已验工地。
			if expansionFirstCoalJump(ctx, book, expansionProbe(book)) {
				t.Fatal("同星重复或域外证据不应支持首跳")
			}
		})
	}
}

func TestExpansionOpeningFallsBackWithoutRepeatingOrFakingBounds(t *testing.T) {
	const small = 1 + expansionInitialStep
	jump := expansionInitialJump
	for _, tc := range []struct {
		name    string
		result  Result
		retry   bool
		unknown bool
		upper   bool
	}{
		{"通过", Result{Verified: true}, false, false, false},
		{"真实未找到", Result{Status: "layout_not_found"}, true, false, true},
		{"未决限额", Result{Status: "layout_not_found", LimitStage: "blueprint"}, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := expansionOpening{baseline: small, jump: jump}
			if retry := o.reconsider(jump, tc.result); retry != tc.retry || expansionCanSetUpper(tc.result) != tc.upper {
				t.Fatalf("首跳后备错误：retry=%v upper=%v", retry, expansionCanSetUpper(tc.result))
			}
			if o.reconsider(jump, tc.result) {
				t.Fatal("首跳不应被重复处理")
			}
			b := expansionBounds{low: 1, nearFirst: true}
			switch {
			case tc.result.Verified:
				b.low = jump
				if next := o.avoidUnresolved(b.low, b.next(jump)); next != 1+4*expansionInitialStep || b.closed() {
					t.Fatal("通过较近跳档仍须按原逻辑上探且不能假收敛")
				}
			case tc.upper:
				b.high = jump
				if b.closed() || o.baseline != small {
					t.Fatal("证实的失败也先核验原初档")
				}
				b.low = small
				if !b.closed() {
					t.Fatal("原初档验证通过后，真实上下界已在百分之二内")
				}
			case tc.unknown:
				b.low = small
				if b.closed() || o.avoidUnresolved(b.low, b.next(small)) != (small+jump)/2 {
					t.Fatal("未决不得充当上界或立刻重试同一档")
				}
			}
		})
	}
}

// TestExpansionOpeningBridgeKeepsNextSmallRealVerification uses the r22 coal ledger at 10,312.5.
func TestExpansionOpeningBridgeKeepsNextSmallRealVerification(t *testing.T) {
	book := Result{Planets: []PlanetPlan{{PlanetID: 101, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: 281758.817}}}},
		Actuals: map[int64]PlanetActual{101: {ConnectedMining: map[int]float64{coalItemID: 282690}}}}
	evidence := newExpansionCoalEvidence()
	evidence.scouted[101] = 284850
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	const low, near, wide = 1.03125, 1.046875, 1.0625
	if got := expansionCoalBridgeAt(ctx, book, low, wide, near); got != near {
		t.Fatalf("应先核验更近且能收敛的真实档位，得到 %v", got)
	}
	evidence.scouted[101] = 295000
	if got := expansionCoalBridgeAt(ctx, book, low, wide, near); got != 0 {
		t.Fatalf("已知煤余量足够宽档时不增加中间试算，得到 %v", got)
	}
}
