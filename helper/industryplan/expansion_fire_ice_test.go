package industryplan

import (
	"context"
	"maps"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func fireIceFixture() (Request, World, Result) {
	req, w, best := expansionOrganicFixture()
	w.Planets[0].Resources = append(w.Planets[0].Resources, Resource{ItemID: expansionFireIceItemID, Kind: "solid", Source: "saved", Count: 1000, CapacityPerMinute: 100000, UnitRatePerMinute: 90})
	best.Plan.RawInputs = []quant.ItemRate{{ItemID: coalItemID, RatePerMinute: 100}, {ItemID: organicCrystalID, RatePerMinute: 10}}
	best.Planets = []PlanetPlan{{PlanetID: 101, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: 100}}}}
	best.Actuals = map[int64]PlanetActual{101: {ConnectedMining: map[int]float64{coalItemID: 100}}}
	best.EnergyNeeds = []quant.ItemRate{{ItemID: 1803, RatePerMinute: 12}}
	return req, w, best
}

func TestExpansionFireIceScopeAndCosts(t *testing.T) {
	req, w, best := fireIceFixture()
	if preferExpansionFireIce(best, 1) || !preferExpansionFireIce(best, 1.02) {
		t.Fatal("应仅在实接不足时优先改工艺")
	}
	trial, offered, err := expansionFireIceRequest(t.Context(), req, w, best, 1.02, nil)
	if err != nil || !offered {
		t.Fatalf("同域足量实体矿未试算: %t %v", offered, err)
	}
	cost := trial.Quant.Scheme.CostWeight.ItemExtraCost["石墨烯"]
	if cost.OverflowCost != 10 || len(req.Quant.Scheme.CostWeight.ItemExtraCost) != 0 ||
		!slices.Contains(trial.Quant.Settings.DirectResourceItemIDs, organicCrystalID) || trial.Quant.Scheme.ItemRecipeChoices["金刚石"] == 0 ||
		trial.Quant.Scheme.ItemRecipeChoices["氢"] != 0 || !slices.Equal(trial.Quant.Targets, req.Quant.Targets) {
		t.Fatalf("默认余料权重、显式配方或原目标被改写: %+v", trial.Quant)
	}
	req.Quant.Scheme.CostWeight.ItemExtraCost = map[string]quant.ItemCost{"石墨烯": {OverflowCost: 12}, "铁矿": {Cost: 3, Enabled: true}}
	trial, offered, err = expansionFireIceRequest(t.Context(), req, w, best, 1.02, nil)
	if err != nil || !offered || !maps.Equal(trial.Quant.Scheme.CostWeight.ItemExtraCost, req.Quant.Scheme.CostWeight.ItemExtraCost) {
		t.Fatalf("显式成本不应覆盖: %+v %t %v", trial.Quant.Scheme.CostWeight.ItemExtraCost, offered, err)
	}
	req.Quant.Scheme.CostWeight = quant.CostWeight{Power: 2}
	trial, offered, err = expansionFireIceRequest(t.Context(), req, w, best, 1.02, nil)
	if err != nil || !offered || trial.Quant.Scheme.CostWeight.Power != 2 || len(trial.Quant.Scheme.CostWeight.ItemExtraCost) > 0 {
		t.Fatalf("显式成本模型下不能插入默认处理费: %+v %t %v", trial.Quant.Scheme.CostWeight, offered, err)
	}
}

func TestExpansionFireIceDoesNotOverrideContract(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Request, *World, *Result)
	}{
		{"禁开采", func(q *Request, _ *World, _ *Result) { no := false; q.EnableMining = &no }},
		{"锁石墨烯", func(q *Request, _ *World, _ *Result) {
			q.Quant.Scheme.ItemRecipeChoices = map[string]int{"石墨烯": 1}
		}},
		{"锁氢", func(q *Request, _ *World, _ *Result) { q.Quant.Scheme.ItemRecipeChoices = map[string]int{"氢": 1} }},
		{"外供冰", func(q *Request, _ *World, _ *Result) { q.Quant.Settings.MineralizeList["可燃冰"] = true }},
		{"禁光子", func(q *Request, _ *World, _ *Result) { zero := 0.; q.Dyson.ExternalPhotonLimitPerMinute = &zero }},
		{"没有陆矿", func(_ *Request, w *World, _ *Result) { w.Planets[0].Resources[2].Kind = "orbital" }},
		{"配方未解锁", func(_ *Request, w *World, _ *Result) {
			w.RecipeUnlocked = func(i int) bool { return i != expansionFireIceRecipeID }
		}},
		{"双替代未验", func(_ *Request, _ *World, b *Result) { b.Verified = false }},
		{"上档实接足够", func(_ *Request, _ *World, b *Result) { b.Actuals[101].ConnectedMining[coalItemID] = 105 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, w, best := fireIceFixture()
			tc.change(&req, &w, &best)
			if _, offered, err := expansionFireIceRequest(t.Context(), req, w, best, 1.02, nil); offered || err != nil {
				t.Fatalf("不应启用: %t %v", offered, err)
			}
		})
	}
}

func TestExpansionFireIceFallbackAndTrace(t *testing.T) {
	req, w, best := fireIceFixture()
	for _, mode := range []string{"ice", "original", "unresolved"} {
		t.Run(mode, func(t *testing.T) {
			var events []string
			var calls []bool
			got, _, err := expansionLayoutTrial(t.Context(), req, w, best, 1.02, func(p Progress) {
				if p.Trace != nil {
					events = append(events, p.Trace.Kind+"/"+p.Trace.Reason)
				}
			}, func(q Request) (Result, error) {
				offer := q.Quant.Scheme.ItemRecipeChoices["石墨烯"] != 0
				calls = append(calls, offer)
				if offer {
					if mode != "ice" {
						return Result{Status: "search_limited", LimitStage: "layout"}, context.DeadlineExceeded
					}
					verified := best
					verified.Plan.RawInputs = append(slices.Clone(best.Plan.RawInputs), quant.ItemRate{ItemID: expansionFireIceItemID, RatePerMinute: 80})
					verified.Plan.Productions = append(slices.Clone(best.Plan.Productions), quant.Production{RecipeID: expansionFireIceRecipeID, MainItemID: expansionGrapheneID})
					return verified, nil
				}
				if mode == "original" {
					return best, nil
				}
				return Result{Status: "infeasible"}, nil
			})
			if err != nil || len(calls) == 0 || !calls[0] || len(events) == 0 || events[0] != "process-trial/fire-ice" {
				t.Fatalf("未先试可燃冰: %v %v %v", calls, events, err)
			}
			if has := slices.Contains(events, "process-verified/fire-ice"); has != (mode == "ice") {
				t.Fatalf("只对真实验成的可燃冰发事件: %v", events)
			}
			if got.Verified != (mode != "unresolved") || mode == "unresolved" && expansionCanSetUpper(got) || mode == "ice" && len(calls) != 1 {
				t.Fatalf("原工艺后备或未决状态丢失: %v %+v", calls, got)
			}
		})
	}
}

func TestExpansionFireIceVerifiedSwitchInvalidatesOldBracket(t *testing.T) {
	_, _, baseline := fireIceFixture()
	candidate := baseline
	candidate.Plan.RawInputs = append(slices.Clone(baseline.Plan.RawInputs), quant.ItemRate{ItemID: expansionFireIceItemID, RatePerMinute: 90})
	candidate.Plan.Productions = append(slices.Clone(baseline.Plan.Productions), quant.Production{RecipeID: expansionFireIceRecipeID, MainItemID: expansionGrapheneID})
	candidate.Actuals = nil
	if !preferExpansionFireIce(candidate, 1.02) {
		t.Fatal("下一档没有新煤压时也应继承已验可燃冰")
	}
	if !expansionProcessChanged(baseline, candidate) || !expansionProcessChanged(candidate, baseline) || expansionProcessChanged(candidate, candidate) {
		t.Fatal("只有双向工艺切换才清除旧高端，同工艺不清空")
	}
	candidate.Verified = false
	if expansionProcessChanged(baseline, candidate) {
		t.Fatal("候选未验证不能改变旧高端")
	}
}
