package industryplan

// 文件职责：核对固定订单下充分开发的公开规划入口；边界：逐星验证器为可控回执，不代替真实原版试贴。

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestDevelopmentWithdrawsVerifiedSourceWithoutChangingDelivery(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail bool
	}{
		{name: "实际验证后撤掉矿星"},
		{name: "新工地核验失败后保留原全套", fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := Request{CenterPlanetID: 101, Profile: "low", DevelopFully: true, DeliveryPlanetIDs: map[int]int64{1101: 103},
				Quant:       quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 60}}},
				Mining:      MiningSettings{FacilityID: 2301, CoveredVeins: 1, SpeedMultiplier: 1, FacilityMultiplier: 1},
				EnablePower: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2203}},
			}
			saved := []Resource{{ItemID: 1001, Kind: "solid", Source: "saved", Count: 1}}
			world := World{SnapshotID: "fixture", Planets: []Planet{
				{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: saved, WindFactor: 1},
				{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: saved, Position: [3]float64{10000}, WindFactor: 1},
				{ID: 103, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{20000}, WindFactor: 1},
			}}
			trial, validatedChanged := false, false
			var stages []string
			verifier := func(_ context.Context, p PlanetPlan) (PlanetActual, error) {
				if trial {
					validatedChanged = true
					if tc.fail {
						return PlanetActual{}, errors.New("替代矿口在实际落位时被占用")
					}
				}
				connected := 30.
				if p.PlanetID == 101 {
					// 两座普通矿机可以覆盖同一矿点；实际回执才准许从初排每矿点30扩大到60。
					connected = 60
				}
				return PlanetActual{Ports: p.Ports, Power: p.Power, ConnectedMining: map[int]float64{1001: connected}}, nil
			}
			ordinaryReq := req
			ordinaryReq.DevelopFully = false
			ordinary, err := Plan(t.Context(), ordinaryReq, world, verifier, nil)
			if err != nil || !ordinary.Verified || ordinary.Development != nil || !slices.Equal(worksiteIDs(ordinary), []int64{101, 102, 103}) {
				t.Fatalf("普通订单不是已验三站对照：%v，工地 %v", err, worksiteIDs(ordinary))
			}
			book, err := Plan(t.Context(), req, world, verifier, func(p Progress) {
				if p.Trace != nil {
					stages = append(stages, p.Trace.Kind)
					if p.Trace.Kind == "consolidate-trial" {
						trial = true
					}
				}
			})
			d := book.Development
			if err != nil || !book.Verified || d == nil || !d.Completed || !slices.Equal(d.BaselinePlanetIDs, []int64{101, 102, 103}) ||
				!slices.Equal(book.AchievedTargets, req.Quant.Targets) || !trial || !validatedChanged {
				t.Fatalf("基线/实物试摆/固定交付不符：%+v %v，进度 %v, 工地 %+v，警告 %v", d, err, stages, worksiteIDs(book), book.Warnings)
			}
			if tc.fail {
				if d.FinalPlanets != 3 || len(d.RemovedPlanetIDs) != 0 || d.UnresolvedTrials == 0 || !slices.Equal(book.Routes, ordinary.Routes) || len(book.Actuals) != 3 {
					t.Fatalf("失败后失去基准或把试排当缺口：%+v / %+v", d, book.Routes)
				}
				return
			}
			if d.FinalPlanets != 2 || !slices.Equal(d.RemovedPlanetIDs, []int64{102}) || d.UnresolvedTrials != 0 ||
				len(book.Routes) == 0 || len(book.Actuals) != 2 || len(book.Planets) != 2 || book.Planets[0].Power == nil ||
				len(book.ResourceGaps) != 0 || book.Planets[0].PlanetID != 101 ||
				slices.ContainsFunc(book.Routes, func(route Route) bool { return route.FromPlanetID == 102 || route.ToPlanetID == 102 }) {
				t.Fatalf("矿源撤站未同时结清供电、运输和实际工地：%+v / %+v / %+v", d, book.Planets, book.Routes)
			}
			var delivered float64
			for _, port := range book.Actuals[103].Ports {
				if port.ItemID == 1101 && port.Kind == "delivery" {
					delivered += port.RatePerMinute
				}
			}
			if delivered != 60 {
				t.Fatalf("实际净交付 %.6f，不等于60", delivered)
			}
		})
	}
}

func TestDevelopmentPreservesExplicitDeliveryAndStorage(t *testing.T) {
	disabled := false
	req := Request{DevelopFully: true, CenterPlanetID: 101, StoragePlanetID: 102,
		DeliveryPlanetIDs: map[int]int64{1114: 103, 1120: 103}, EnableMining: &disabled,
		Quant: quant.Request{Targets: []quant.Target{{ItemID: 1114, RatePerMinute: 60}, {ItemID: 1120, RatePerMinute: 10}}},
	}
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{10000}},
		{ID: 103, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{20000}},
	}}
	got, err := Plan(t.Context(), req, world, func(_ context.Context, p PlanetPlan) (PlanetActual, error) {
		return PlanetActual{Ports: p.Ports, Power: p.Power}, nil
	}, nil)
	if err != nil || !got.Verified || got.Development == nil || !got.Development.Completed || got.Development.Attempts != 0 ||
		!slices.Equal(worksiteIDs(got), []int64{102, 103}) || !slices.Equal(got.AchievedTargets, req.Quant.Targets) {
		t.Fatalf("指定用途星被撤或交付变化：%+v %v，工地 %v，警告 %v", got.Development, err, worksiteIDs(got), got.Warnings)
	}
	store := false
	for id, actual := range got.Actuals {
		for _, p := range actual.Ports {
			if p.Kind == "delivery" && id != 103 {
				t.Fatalf("指定交付星变化：%d %+v", id, p)
			}
			if p.Kind == "storage" && p.ItemID == 1120 {
				store = true
				if id != 102 || p.StorageItems != 1200 || p.RatePerMinute != 20 {
					t.Fatalf("指定氢仓变化：%d %+v", id, p)
				}
			}
		}
	}
	if !store {
		t.Fatal("缺少指定氢仓实物回执")
	}
}
