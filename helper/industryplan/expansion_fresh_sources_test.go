package industryplan

import (
	"context"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// TestProbeExpansionFreshSources 核对真实新来源需缩量再通过，不能丢弃原候选其它矿或拿一个工况推断另一个。
func TestProbeExpansionFreshSources(t *testing.T) {
	const mine, spare, rejected = 1302, 6003, 6004
	coal := Resource{ItemID: coalItemID, Kind: "solid", Source: "saved", Count: 50}
	oil := Resource{ItemID: 1007, Kind: "oil", Source: "saved", Count: 20, BaseRatePerMinute: 2000}
	other := Mine{ItemID: 1001, Kind: "solid", RatePerMinute: 900, FacilityID: 2316}
	sites := []PlanetPlan{
		{PlanetID: mine, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: 3500}, {ItemID: 1007, RatePerMinute: 1800}},
			Plan: quant.Result{Productions: []quant.Production{{Inputs: []quant.ItemRate{{ItemID: coalItemID, RatePerMinute: 3500}, {ItemID: 1007, RatePerMinute: 1800}}}}}},
		{PlanetID: spare, Mines: []Mine{other}}, {PlanetID: rejected, Mines: []Mine{other}},
	}
	planets := map[int64]Planet{
		mine:     {ID: mine, Buildable: true, ResourcesKnown: true, Resources: []Resource{coal, oil}},
		spare:    {ID: spare, Buildable: true, ResourcesKnown: false, Resources: []Resource{{ItemID: coalItemID}, {ItemID: 1007}}, Position: [3]float64{5000}},
		rejected: {ID: rejected, Buildable: true, ResourcesKnown: true, Resources: []Resource{coal}, Position: [3]float64{5100}},
	}
	world := World{ResolveResources: func(_ context.Context, id int64) ([]Resource, bool, error) {
		if id != spare {
			t.Fatalf("勘探了意外星球 %d", id)
		}
		return []Resource{coal, oil}, true, nil
	}}
	checks := map[int64]int{}
	world.CheckSourceSites = func(_ context.Context, site PlanetPlan) error {
		checks[site.PlanetID]++
		if len(site.Mines) != 2 || site.Mines[0] != other || site.Mines[1].ItemID != coalItemID {
			t.Fatalf("原矿条件或探查种类改变：%+v", site.Mines)
		}
		if site.PlanetID == rejected {
			return &SourcePlacementError{ItemID: 1001, AvailableRatePerMinute: 850}
		}
		if site.Mines[1].RatePerMinute > 1080 {
			return &SourcePlacementError{ItemID: coalItemID, AvailableRatePerMinute: 1080}
		}
		return nil
	}
	policy := assignment{retainedWorksites: true, surveyedMining: map[int]map[int64]float64{coalItemID: {mine: 1080}},
		preferredMiningRoutes: map[int][]Route{coalItemID: {{FromPlanetID: mine, ToPlanetID: 902, ItemID: coalItemID, RatePerMinute: 270}}}}
	req := Request{ConstructionBeltLevel: 1}
	req.Mining.FacilityID, req.Mining.CoveredVeins, req.Mining.SpeedMultiplier, req.Mining.FacilityMultiplier = 2316, 12, 1.5, 1
	profile := transport.VesselProfile{Cargo: 600, CruiseSpeed: 1200, WarpDistance: 120000, WarpSpeed: 240000, TurnaroundSeconds: 10}
	got, ok := probeExpansionFreshSources(t.Context(), req, profile, world, policy, Result{Planets: sites}, Result{Verified: true, Planets: sites}, planets)
	if !ok || checks[spare] != 2 || checks[rejected] != 1 || got.surveyedMining[coalItemID][spare] != 1080 || got.surveyedMining[coalItemID][rejected] != 0 || got.surveyedMining[1007][spare] != 0 || !planets[spare].ResourcesKnown {
		t.Fatalf("联合探查没有按证据筛选：%v / %+v", checks, got.surveyedMining)
	}
	routes := got.preferredMiningRoutes[coalItemID]
	if len(routes) != 2 || !reflect.DeepEqual(routes[:1], policy.preferredMiningRoutes[coalItemID]) || routes[1].FromPlanetID != spare || routes[1].ToPlanetID != mine || policy.surveyedMining[coalItemID][spare] != 0 || len(sites[1].Mines) != 1 {
		t.Fatalf("新增补量没有保留原运输及施工合同：%+v", routes)
	}
}

// TestProbeExpansionExistingCoal 只有原合同可同时再接出的增量才能增加新航线，原煤出口不重复计数。
func TestProbeExpansionExistingCoal(t *testing.T) {
	const target, source = 1302, 204
	deposit := Resource{ItemID: coalItemID, Kind: "solid", Source: "saved", Count: 70}
	other := Mine{ItemID: 1001, Kind: "solid", RatePerMinute: 500}
	sites := []PlanetPlan{{PlanetID: target, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: 5000}}},
		{PlanetID: source, Mines: []Mine{other, {ItemID: coalItemID, RatePerMinute: 1800, FacilityID: 2316}}}}
	planets := map[int64]Planet{target: {ID: target, Buildable: true, ResourcesKnown: true, Resources: []Resource{deposit}},
		source: {ID: source, Buildable: true, ResourcesKnown: true, Resources: []Resource{deposit}, Position: [3]float64{3000}}}
	checks := 0
	world := World{CheckSourceSites: func(_ context.Context, plan PlanetPlan) error {
		checks++
		if plan.PlanetID != source || len(plan.Mines) != 2 || plan.Mines[0] != other {
			t.Fatalf("复验没有保留原有同星采矿合同：%+v", plan.Mines)
		}
		if plan.Mines[1].RatePerMinute > 2160 {
			return &SourcePlacementError{ItemID: coalItemID, AvailableRatePerMinute: 2160}
		}
		return nil
	}}
	key := resourceSite{source, coalItemID}
	policy := assignment{retainedWorksites: true, surveyedMining: map[int]map[int64]float64{coalItemID: {target: 3000, source: 1800}}, sourceLimits: map[resourceSite]float64{key: 1800}}
	req := Request{ConstructionBeltLevel: 1}
	req.Mining.FacilityID, req.Mining.CoveredVeins, req.Mining.SpeedMultiplier, req.Mining.FacilityMultiplier = 2316, 12, 1.5, 1
	profile := transport.VesselProfile{Cargo: 600, CruiseSpeed: 1200, WarpDistance: 120000, WarpSpeed: 240000, TurnaroundSeconds: 10}
	got, ok := probeExpansionFreshSources(t.Context(), req, profile, world, policy, Result{Planets: sites}, Result{Verified: true, Planets: sites}, planets)
	routes := got.preferredMiningRoutes[coalItemID]
	if !ok || checks != 2 || got.surveyedMining[coalItemID][source] != 2160 || got.sourceLimits[key] != 2160 || policy.sourceLimits[key] != 1800 || len(routes) != 1 || routes[0].RatePerMinute != 360 {
		t.Fatalf("已有矿口的真实增量没被单独记账：%+v，源验证次数%d", routes, checks)
	}
}

func TestProbeExpansionIdleCoalInFixedDomain(t *testing.T) {
	const peer, useful, rejected, occupiedNow, occupiedBefore, blocked, failedOnly, outside = 101, 201, 301, 401, 501, 601, 701, 801
	deposit := Resource{ItemID: coalItemID, Kind: "solid", Source: "saved", Count: 60}
	planets := map[int64]Planet{}
	world := World{SnapshotID: "save"}
	evidence := newExpansionCoalEvidence()
	for _, id := range []int64{peer, useful, rejected, occupiedNow, occupiedBefore, blocked, failedOnly, outside} {
		planets[id] = Planet{ID: id, Buildable: true, ResourcesKnown: true, Resources: []Resource{deposit}, Position: [3]float64{float64(id * 100)}}
		if id != outside {
			world.Planets = append(world.Planets, planets[id])
		}
		evidence.scouted[id] = 1080
	}
	delete(evidence.scouted, failedOnly)
	evidence.failed[failedOnly] = 1080
	world.RemoteRules = func(from, to, item int64) (bool, bool) {
		return false, from == blocked && to == peer && item == coalItemID
	}
	ctx := context.WithValue(t.Context(), expansionCoalKey{}, evidence)
	checks := map[int64]int{}
	world.CheckSourceSites = func(_ context.Context, plan PlanetPlan) error {
		checks[plan.PlanetID]++
		if len(plan.Mines) != 1 || plan.Mines[0].ItemID != coalItemID || len(plan.Ports) != 1 || plan.Ports[0].Kind != "mining" {
			t.Fatalf("闲置星只需现行实矿预检：%+v", plan)
		}
		if plan.PlanetID == useful {
			return nil
		}
		return &SourcePlacementError{ItemID: 1001, AvailableRatePerMinute: 1080}
	}
	req := Request{ConstructionBeltLevel: 1, Mining: MiningSettings{MaximizeOutput: true}}
	req.Mining.FacilityID, req.Mining.CoveredVeins, req.Mining.SpeedMultiplier, req.Mining.FacilityMultiplier = 2316, 12, 1.5, 1
	profile := transport.VesselProfile{Cargo: 600, CruiseSpeed: 1200, WarpDistance: 120000, WarpSpeed: 240000, TurnaroundSeconds: 10}
	consume := PlanetPlan{PlanetID: peer, Mines: []Mine{{ItemID: coalItemID, RatePerMinute: 3000}},
		Plan: quant.Result{Productions: []quant.Production{{Inputs: []quant.ItemRate{{ItemID: coalItemID, RatePerMinute: 3000}}}}}}
	book := Result{Planets: []PlanetPlan{consume, {PlanetID: occupiedNow}}}
	prior := Result{Verified: true, miningSnapshotID: world.SnapshotID, Planets: []PlanetPlan{consume, {PlanetID: occupiedBefore}}}
	policy := assignment{retainedWorksites: true}
	got, ok := probeExpansionFreshSources(ctx, req, profile, world, policy, book, prior, planets)
	routes := got.preferredMiningRoutes[coalItemID]
	if !ok || !reflect.DeepEqual(checks, map[int64]int{useful: 1, rejected: 1}) ||
		got.surveyedMining[coalItemID][useful] != 1080 || len(routes) != 1 || routes[0].ToPlanetID != peer {
		t.Fatalf("准入、联合预检或收货口过滤不正确：%+v，%+v", checks, routes)
	}
	checks = map[int64]int{}
	prior.miningSnapshotID = "other-save"
	if _, ok := probeExpansionFreshSources(ctx, req, profile, world, policy, book, prior, planets); ok || len(checks) != 0 {
		t.Fatal("不同原档不应启动空白星预检")
	}
	prior.miningSnapshotID = world.SnapshotID
	book.Planets[0].Plan.Productions = nil
	if _, ok := probeExpansionFreshSources(ctx, req, profile, world, policy, book, prior, planets); ok || len(checks) != 0 {
		t.Fatal("没找到真实收货端不应启动空白星预检")
	}
	book.Routes = []Route{{FromPlanetID: occupiedNow, ToPlanetID: peer, ItemID: coalItemID, RatePerMinute: 3000}}
	for _, id := range []int64{901, 1001, 1101} {
		planets[id] = Planet{ID: id, Buildable: true, ResourcesKnown: true, Resources: []Resource{deposit}, Position: [3]float64{float64(id * 100)}}
		world.Planets = append(world.Planets, planets[id])
		evidence.checked[id] = 1080
	}
	if _, ok := probeExpansionFreshSources(ctx, req, profile, world, policy, book, prior, planets); !ok ||
		!reflect.DeepEqual(checks, map[int64]int{useful: 1, rejected: 1, 901: 1}) {
		t.Fatalf("合法进口端应限定试查最近三个闲置候选，实际查了 %+v", checks)
	}
}
