package industryplan

import (
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestConsolidationMiningRoutesReuseExistingLanesAndDebitSlack(t *testing.T) {
	const coal = 1006
	book := Result{Verified: true, Planets: []PlanetPlan{
		{PlanetID: 1, Mines: []Mine{{ItemID: coal, RatePerMinute: 90}}},
		{PlanetID: 2, Mines: []Mine{{ItemID: coal, RatePerMinute: 100, ConnectedCapacityPerMinute: 160}}},
		{PlanetID: 3, Mines: []Mine{{ItemID: coal, RatePerMinute: 40, ConnectedCapacityPerMinute: 80}}},
		{PlanetID: 4}, {PlanetID: 5},
	}, Routes: []Route{
		{FromPlanetID: 1, ToPlanetID: 4, ItemID: coal, RatePerMinute: 70},
		{FromPlanetID: 1, ToPlanetID: 5, ItemID: coal, RatePerMinute: 20},
		{FromPlanetID: 2, ToPlanetID: 4, ItemID: coal, RatePerMinute: 100},
	}}
	world := World{Planets: []Planet{{ID: 1, Buildable: true}, {ID: 2, Buildable: true, Position: [3]float64{40}}, {ID: 3, Buildable: true}, {ID: 4, Buildable: true}, {ID: 5, Buildable: true}}}
	removed := map[int64]bool{1: true}
	pool := newSourceConsolidationPool(Request{}, world, book)
	policy := assignment{preferredMiningRoutes: map[int][]Route{coal: {book.Routes[2]}}}
	preferConsolidationMiningRoutes(&policy, world, book, pool, removed)
	routes := policy.preferredMiningRoutes[coal]
	if len(routes) != 4 || routes[0].RatePerMinute != 100 || routes[1].FromPlanetID != 2 || routes[1].ToPlanetID != 4 || routes[1].RatePerMinute != 60 ||
		routes[2].FromPlanetID != 3 || routes[2].ToPlanetID != 4 || routes[2].RatePerMinute != 10 || routes[3].FromPlanetID != 3 || routes[3].ToPlanetID != 5 || routes[3].RatePerMinute != 20 {
		t.Fatalf("保持旧航线并只分额外真实接带余量：%v", routes)
	}
	world.RemoteRules = func(from, to, item int64) (bool, bool) { return false, from == 2 && to == 4 }
	policy = assignment{}
	preferConsolidationMiningRoutes(&policy, world, book, pool, removed)
	total := 0.
	for _, r := range policy.preferredMiningRoutes[coal] {
		if r.FromPlanetID == 2 && r.ToPlanetID == 4 {
			t.Fatal("不能标记禁航路线")
		}
		total += r.RatePerMinute
	}
	if want := 60.; total+quant.FlowTolerance(total, want) < want || total-quant.FlowTolerance(total, want) > want {
		t.Fatalf("禁航后的30缺口应留给现有普通后备，已派：%g", total)
	}
}

func TestConnectedSourcePolicyPinsUnrelatedMinesAndZeroes(t *testing.T) {
	const coal, iron = 1006, 1001
	book := Result{Verified: true, CenterPlanetID: 4, Planets: []PlanetPlan{
		{PlanetID: 1, Mines: []Mine{{ItemID: coal, RatePerMinute: 30}}},
		{PlanetID: 2, Mines: []Mine{{ItemID: coal, RatePerMinute: 100, ConnectedCapacityPerMinute: 160}, {ItemID: iron, RatePerMinute: 90, ConnectedCapacityPerMinute: 120}}},
		{PlanetID: 3, Mines: []Mine{{ItemID: iron, RatePerMinute: 160}}},
		{PlanetID: 4},
	}, Routes: []Route{{FromPlanetID: 1, ToPlanetID: 4, ItemID: coal, RatePerMinute: 30}, {FromPlanetID: 2, ToPlanetID: 4, ItemID: coal, RatePerMinute: 100}}}
	world := World{Planets: []Planet{{ID: 1, Buildable: true}, {ID: 2, Buildable: true}, {ID: 3, Buildable: true}, {ID: 4, Buildable: true}}}
	base := assignment{sourceLimits: map[resourceSite]float64{}}
	p, ok := connectedSourceConsolidationPolicy(Request{}, world, book, []int64{1}, base)
	if !ok || p.sourceLimits[resourceSite{2, coal}] != 130 || p.sourceLimits[resourceSite{2, iron}] != 90 || p.sourceLimits[resourceSite{3, iron}] != 160 {
		t.Fatalf("只可增加接手旧航线所需的煤容量：%v", p.sourceLimits)
	}
	if v, found := p.sourceLimits[resourceSite{4, coal}]; !found || v != 0 {
		t.Fatal("保留原位无矿不能改派开采")
	}
	if len(base.sourceLimits) != 0 {
		t.Fatal("不能影响原候选后备")
	}
	book.Routes[0].RatePerMinute = 29
	if _, ok = connectedSourceConsolidationPolicy(Request{}, world, book, []int64{1}, base); ok {
		t.Fatal("旧矿路不全不得走严格保留后备")
	}
}
