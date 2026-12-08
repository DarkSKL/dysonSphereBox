package industryplan

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestCandidateGeometryPreservesTiesAndScopes 核对同距顺序、坐标更改和候选子集不会误用整张星表。
func TestCandidateGeometryPreservesTiesAndScopes(t *testing.T) {
	planets := map[int64]Planet{
		10: {ID: 10, Position: [3]float64{0, 0, 0}},
		20: {ID: 20, Position: [3]float64{3, 4, 0}},
		30: {ID: 30, Position: [3]float64{-3, 4, 0}},
		40: {ID: 40, Position: [3]float64{0, 4, 3}},
	}
	ids := []int64{40, 20, 10, 30}
	fuel := &fuelQuantifier{}
	old := candidate{ids: ids, world: map[int64]*location{}}
	for id, p := range planets {
		old.world[id] = &location{planet: p}
	}
	g := fuel.geometryFor(ids, planets)
	for from := range planets {
		if order := g.orderFor(from); !slices.Equal(order, old.orderFor(from)) {
			t.Fatalf("星球 %d 的稳定顺序改变：%v", from, order)
		}
	}
	if !slices.Equal(g.orderFor(10), []int64{10, 40, 20, 30}) || fuel.geometryFor(ids, planets) != g {
		t.Fatal("相同星表没有复用，或改变了距离相等时的原始次序")
	}
	if reverse := fuel.geometryFor([]int64{30, 10, 40, 20}, planets); slices.Equal(reverse.orderFor(10), g.orderFor(10)) {
		t.Fatal("不同有序星表误用了平局顺序")
	}
	if subset := fuel.geometryFor([]int64{10, 30}, planets); !slices.Equal(subset.orderFor(10), []int64{10, 30}) {
		t.Fatal("子集保留了不再允许的来源星")
	}
	changed := planets[10]
	changed.Position[0] = 200
	planets[10] = changed
	if next := fuel.geometryFor(ids, planets); next == g || !slices.Equal(next.orderFor(10), []int64{10, 20, 40, 30}) {
		t.Fatal("坐标变化误用了旧距离")
	}
}

// TestMiningContributionKeepsDynamicConstraints 核对缓存基础矿速之后，开采余额、矿区限额与液泵需求仍实时结算。
func TestMiningContributionKeepsDynamicConstraints(t *testing.T) {
	const oil, water = 1007, 1000
	p := Planet{ID: 101, Resources: []Resource{
		{ItemID: oil, Kind: "oil", Count: 2, BaseRatePerMinute: 400, OilWellRatesPerMinute: []float64{100, 300}},
		{ItemID: water, Kind: "liquid", UnitRatePerMinute: 50},
	}}
	site := &location{planet: p}
	c := candidate{req: Request{ConstructionBeltLevel: 1, Mining: MiningSettings{SpeedMultiplier: 2}},
		sourceLimits: map[resourceSite]float64{}, excludedSources: map[resourceSite]bool{}}
	key := resourceSite{planetID: p.ID, itemID: oil}
	if got := c.miningContribution(site, oil, 80, 700); got != 480 {
		t.Fatalf("逐井基础容量变为 %g", got)
	}
	c.sourceLimits[key] = 330
	if got := c.miningContribution(site, oil, 100, 900); got != 230 {
		t.Fatalf("用了过期的矿区限额或已分配量：%g", got)
	}
	c.excludedSources[key] = true
	if got := c.miningContribution(site, oil, 0, 900); got != 0 {
		t.Fatal("重新引入本候选禁用的矿种")
	}
	if a, b := c.miningContribution(site, water, 1000, 49), c.miningContribution(site, water, 1001, 90); a != 49 || b != 90 {
		t.Fatalf("把首次液体需求误作后续泵容量：%g, %g", a, b)
	}
}

// TestCachedCandidateMatchesRouteAndWorksite 使用完整分工器，不仅比较距离。两种资源限额都须得到相同分工和路线。
func TestCachedCandidateMatchesRouteAndWorksite(t *testing.T) {
	const ore = 1001
	req := Request{Preference: "construction", CenterPlanetID: 101,
		Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 90}}}}
	req, profile, err := normalize(req)
	if err != nil {
		t.Fatal(err)
	}
	base, err := quant.Solve(t.Context(), req.Quant)
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{101, 102, 103}
	planets := map[int64]Planet{101: {ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true}}
	for i, id := range ids[1:] {
		planets[id] = Planet{ID: id, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{float64(1-2*i) * 4000},
			Resources: []Resource{{ItemID: ore, Kind: "solid", Source: "saved", Count: 20}}}
	}
	fuel := &fuelQuantifier{request: req.Quant}
	reused := context.WithValue(t.Context(), unitFuelQuantifierKey{}, fuel)
	for _, id := range ids[1:] {
		policy := assignment{center: 101, strategy: 2, sourceLimits: map[resourceSite]float64{{planetID: id, itemID: ore}: 12}}
		first := evaluate(t.Context(), req, base, planets, ids, ids, profile, policy, nil)
		second := evaluate(reused, req, base, planets, ids, ids, profile, policy, nil)
		if len(first.Planets) == 0 || !reflect.DeepEqual(first, second) {
			t.Fatalf("矿区限额不同仍须保留精确的分工、物料与路线：星 %d", id)
		}
	}
}
