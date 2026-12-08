package industryplan

import (
	"DysonSphereBox/helper/quant"
	"context"
	"slices"
	"testing"
)

func TestDevelopmentSplitReassignsConstrainedDonor(t *testing.T) {
	const coal = 1006
	mine := func(r, c float64) []Mine {
		return []Mine{{ItemID: coal, Kind: "solid", RatePerMinute: r, ConnectedCapacityPerMinute: c}}
	}
	book := Result{Verified: true, CenterPlanetID: 4, Planets: []PlanetPlan{
		{PlanetID: 1, Mines: mine(130, 130), Ports: []Port{{ItemID: coal, Kind: "export", RatePerMinute: 130}}},
		{PlanetID: 2, Mines: mine(80, 160)},
		{PlanetID: 3, Mines: mine(50, 100)},
		{PlanetID: 4}, {PlanetID: 5},
	}, Routes: []Route{
		{FromPlanetID: 1, ToPlanetID: 4, ItemID: coal, RatePerMinute: 80},
		{FromPlanetID: 1, ToPlanetID: 5, ItemID: coal, RatePerMinute: 50},
		{FromPlanetID: 2, ToPlanetID: 4, ItemID: coal, RatePerMinute: 80},
		{FromPlanetID: 3, ToPlanetID: 4, ItemID: coal, RatePerMinute: 50},
	}}
	world := World{Planets: []Planet{{ID: 1, Buildable: true}, {ID: 2, Buildable: true, Position: [3]float64{800}}, {ID: 3, Buildable: true, Position: [3]float64{900}}, {ID: 4, Buildable: true, Position: [3]float64{1000}}, {ID: 5, Buildable: true, Position: [3]float64{2000}}},
		RemoteRules: func(from, to, item int64) (bool, bool) { return true, from == 3 && to == 5 }}
	req := Request{DeliveryPlanetIDs: map[int]int64{1: 2, 2: 3}}
	trials := developmentSplitCandidates(t.Context(), req, world, book)
	if len(trials) != 1 || trials[0].Drop != 1 {
		t.Fatalf("多星应能承接撤站 #1：%+v", trials)
	}
	got := map[[2]int64]float64{}
	for _, r := range trials[0].Routes {
		got[[2]int64{r.FromPlanetID, r.ToPlanetID}] += r.RatePerMinute
	}
	if got[[2]int64{2, 5}] != 50 || got[[2]int64{2, 4}] != 30 || got[[2]int64{3, 4}] != 50 || len(got) != 3 {
		t.Fatalf("受限接货星分配或余量错误：%v", got)
	}
	if trials[0].Host != 2 {
		t.Fatalf("主要配套宿主应优先复用需求较多的供货星：%d", trials[0].Host)
	}
	world.RemoteRules = func(from, to, item int64) (bool, bool) { return true, to == 5 }
	if got := developmentSplitCandidates(t.Context(), req, world, book); len(got) > 0 {
		t.Fatalf("接货完全禁航不能给出候选：%v", got)
	}
}

func TestAbsorbWorksitesWithSplitKeepsOriginalSupplyAndDelivery(t *testing.T) {
	req := Request{CenterPlanetID: 101, Profile: "low", retainDevelopmentSeed: true, DeliveryPlanetIDs: map[int]int64{1101: 106},
		Quant:       quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 150}}},
		Mining:      MiningSettings{FacilityID: 2301, CoveredVeins: 1, SpeedMultiplier: 1, FacilityMultiplier: 1},
		EnablePower: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2203}},
	}
	world := World{SnapshotID: "split"}
	for id := int64(101); id <= 106; id++ {
		p := Planet{ID: id, StarID: 1, Buildable: true, ResourcesKnown: true, WindFactor: 4, Position: [3]float64{float64(id-101) * 10000}}
		if id < 106 {
			p.Resources = []Resource{{ItemID: 1001, Kind: "solid", Source: "saved", Count: 1}}
		}
		world.Planets = append(world.Planets, p)
	}
	verify := func(_ context.Context, p PlanetPlan) (PlanetActual, error) {
		out := PlanetActual{Ports: p.Ports, Power: p.Power}
		if len(p.Mines) > 0 {
			r := 30.
			if p.PlanetID == 101 || p.PlanetID == 103 || p.PlanetID == 105 {
				r = 60
			}
			out.ConnectedMining = map[int]float64{1001: r}
		}
		return out, nil
	}
	prior, err := planOnce(t.Context(), req, world, verify, nil, nil)
	if err != nil || !prior.Verified || prior.developmentSeed == nil || len(prior.Planets) != 6 {
		t.Fatalf("原六站核验失败：%v %v", worksiteIDs(prior), err)
	}
	prior.miningSnapshotID = world.SnapshotID
	s := prior.developmentSeed
	split := developmentSplitTrial{Drop: 102, Host: 101, Routes: []Route{
		{FromPlanetID: 101, ToPlanetID: 106, ItemID: 1001, RatePerMinute: 15},
		{FromPlanetID: 103, ToPlanetID: 106, ItemID: 1001, RatePerMinute: 15},
	}}
	moves := map[int64]int64{104: 105}
	if !s.addAbsorbSplitMining(world, prior, map[int64]int64{102: 101, 104: 105}, split, map[int64]map[int]float64{105: {1001: 30}}) {
		t.Fatal("原货运和接带预检不闭合")
	}
	next, ok := s.absorbWorksitesWithSplit(t.Context(), world, prior, moves, split)
	if !ok || next.Verified || !slices.Equal(worksiteIDs(next), []int64{101, 103, 105, 106}) {
		t.Fatalf("同一候选应收回两站，仍待验收：%t %v；原航线%v", ok, worksiteIDs(next), prior.Routes)
	}
	if len(moves) != 1 {
		t.Fatal("不能改变原单站后备")
	}
	var mined, delivery float64
	for _, p := range next.Planets {
		for _, port := range p.Ports {
			if port.ItemID == 1001 && port.Kind == "mining" {
				mined += port.RatePerMinute
			}
			if port.ItemID == 1101 && port.Kind == "delivery" && p.PlanetID == 106 {
				delivery += port.RatePerMinute
			}
		}
	}
	if mined != 150 || delivery != 150 || !slices.Equal(next.EnergyNeeds, prior.EnergyNeeds) {
		t.Fatalf("原料、净交付、辅助燃料比例要守恒：%g %g %v", mined, delivery, next.EnergyNeeds)
	}
	for _, x := range next.External {
		if x.Kind != "warpers" && x.Kind != "charging-peak" && !slices.Contains(prior.External, x) {
			t.Fatalf("不得悄增外供：%+v", x)
		}
	}
	if bad, e := verifyCandidate(t.Context(), &next, prior, assignment{}, world, verify, func(Progress) {}); e != nil {
		t.Fatal(bad, e)
	}
	if _, ok := s.absorbWorksitesWithSplit(t.Context(), world, prior, map[int64]int64{104: 101}, split); ok {
		t.Fatal("不能把原实接的30余量同时分给常规30加分流15")
	}
	limited := prior
	limited.Planets = slices.Clone(prior.Planets)
	for i, site := range limited.Planets {
		if site.PlanetID != 103 {
			continue
		}
		power := *site.Power
		power.PowerMW = .9
		limited.Planets[i].Power = &power
	}
	if _, ok := s.absorbWorksitesWithSplit(t.Context(), world, limited, moves, split); ok {
		t.Fatal("次承接星有旧带余量但实装电力不足，不能以主宿主的发电替代")
	}
	forged := split
	forged.Routes = slices.Clone(split.Routes)
	forged.Routes[0].ToPlanetID = 105
	if _, ok := s.absorbWorksitesWithSplit(t.Context(), world, prior, moves, forged); ok {
		t.Fatal("不能把原订交付路线悄悄送到其他接货星")
	}
}
