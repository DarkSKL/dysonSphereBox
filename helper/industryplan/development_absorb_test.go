package industryplan

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestAbsorbWorksiteRebuildsSourceRoutesAndPower(t *testing.T) {
	req := Request{CenterPlanetID: 101, Profile: "low", retainDevelopmentSeed: true, DeliveryPlanetIDs: map[int]int64{1101: 103, 1000: 104},
		Quant:       quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 60}, {ItemID: 1000, RatePerMinute: 6}}, Settings: quant.Settings{MineralizeList: map[string]bool{"水": true}}},
		Mining:      MiningSettings{FacilityID: 2301, CoveredVeins: 1, SpeedMultiplier: 1, FacilityMultiplier: 1},
		EnablePower: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2203}},
	}
	saved := []Resource{{ItemID: 1001, Kind: "solid", Source: "saved", Count: 1}}
	world := World{SnapshotID: "fixture", Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: saved, WindFactor: 1},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: saved, Position: [3]float64{10000}, WindFactor: 1},
		{ID: 103, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{20000}, WindFactor: 1},
		{ID: 104, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{50000}, WindFactor: 1},
	}}
	verify := func(_ context.Context, p PlanetPlan) (PlanetActual, error) {
		cap := 30.
		if len(p.Mines) == 0 {
			return PlanetActual{Ports: p.Ports, Power: p.Power}, nil
		}
		if p.PlanetID == 101 {
			cap = 60
		}
		return PlanetActual{Ports: p.Ports, Power: p.Power, ConnectedMining: map[int]float64{1001: cap}}, nil
	}
	old, err := planOnce(t.Context(), req, world, verify, nil, nil)
	if err != nil || !old.Verified || old.developmentSeed == nil || !slices.Equal(worksiteIDs(old), []int64{101, 102, 103, 104}) {
		t.Fatalf("未取得普通三站核验：%v / %v", worksiteIDs(old), err)
	}
	old.AchievedTargets = append([]quant.Target(nil), req.Quant.Targets...)
	old.miningSnapshotID = world.SnapshotID
	seed := old.developmentSeed
	if !slices.Equal(seed.absorptionHosts(world, old, 102), []int64{101}) {
		t.Fatalf("宿主=%v，矿池=%+v，中心=%d 仓=%d 保护=%v", seed.absorptionHosts(world, old, 102), newSourceConsolidationPool(seed.request, world, old), old.CenterPlanetID, old.StoragePlanetID, consolidationProtectedSites(seed.request, old))
	}
	if _, ok := seed.absorbWorksite(t.Context(), world, old, 103, 101); ok {
		t.Fatal("指定交付星不可被撤")
	}
	next, ok := seed.absorbWorksite(t.Context(), world, old, 102, 101)
	if !ok || next.Verified || !slices.Equal(worksiteIDs(next), []int64{101, 103, 104}) || !reflect.DeepEqual(next.Plan, old.Plan) ||
		!slices.Equal(next.AchievedTargets, req.Quant.Targets) || len(next.Routes) == 0 || next.Planets[0].Power == nil {
		t.Fatalf("撤站合同未闭合：%t %+v 路线 %+v", ok, worksiteIDs(next), next.Routes)
	}
	for _, r := range next.Routes {
		if r.FromPlanetID == 102 || r.ToPlanetID == 102 {
			t.Fatalf("保留了已撤航线 %+v", r)
		}
	}
	if len(next.Planets[0].Mines) != 1 || next.Planets[0].Mines[0].RatePerMinute != 60 ||
		next.Planets[0].Power.Count != old.Planets[0].Power.Count+old.Planets[1].Power.Count {
		t.Fatalf("承接星缺矿机或发电设施：%+v / %+v", next.Planets[0].Mines, next.Planets[0].Power)
	}
	var checked []int64
	if _, err := verifyCandidate(t.Context(), &next, old, assignment{}, world, func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
		checked = append(checked, site.PlanetID)
		return verify(ctx, site)
	}, func(Progress) {}); err != nil {
		t.Fatal("施工验证未接受重算合约", err)
	}
	slices.Sort(checked)
	if !slices.Equal(checked, []int64{101, 103}) {
		t.Fatalf("重验 %v：旧航路 %+v；新航路 %+v；old103 %+v；new103 %+v", checked, old.Routes, next.Routes, old.Planets[2].Ports, next.Planets[1].Ports)
	}
	world.RemoteRules = func(from, to, item int64) (bool, bool) { return false, from == 101 && to == 103 }
	if _, ok := seed.absorbWorksite(t.Context(), world, old, 102, 101); ok {
		t.Fatal("禁运新航线不能借旧回执或外供通过")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok := seed.absorbWorksite(ctx, world, old, 102, 101); ok {
		t.Fatal("取消后仍构造出结果")
	}
}

func TestAbsorbWorksitesJointlyRebuildsSharedShipping(t *testing.T) {
	req := Request{CenterPlanetID: 101, Profile: "low", retainDevelopmentSeed: true, DeliveryPlanetIDs: map[int]int64{1101: 105},
		Quant:       quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 120}}},
		Mining:      MiningSettings{FacilityID: 2301, CoveredVeins: 1, SpeedMultiplier: 1, FacilityMultiplier: 1},
		EnablePower: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2203}},
	}
	world := World{SnapshotID: "joint"}
	for id := int64(101); id <= 105; id++ {
		p := Planet{ID: id, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{float64(id-101) * 10000}, WindFactor: 1}
		if id != 105 {
			p.Resources = []Resource{{ItemID: 1001, Kind: "solid", Source: "saved", Count: 1}}
		}
		world.Planets = append(world.Planets, p)
	}
	verify := func(_ context.Context, p PlanetPlan) (PlanetActual, error) {
		actual := PlanetActual{Ports: p.Ports, Power: p.Power}
		if len(p.Mines) > 0 {
			cap := 30.
			if p.PlanetID == 101 || p.PlanetID == 103 {
				cap = 60
			}
			actual.ConnectedMining = map[int]float64{1001: cap}
		}
		return actual, nil
	}
	old, err := planOnce(t.Context(), req, world, verify, nil, nil)
	if err != nil || !old.Verified || old.developmentSeed == nil || len(old.Planets) != 5 {
		t.Fatalf("没有取得全部五站真实求解：%v / %v", worksiteIDs(old), err)
	}
	old.miningSnapshotID = world.SnapshotID
	seed := old.developmentSeed
	// 两笔同货物同端点的已验航线属于原合同。折叠别的航线不能合并它们或重新取整。
	i := slices.IndexFunc(old.Routes, func(r Route) bool {
		return r.FromPlanetID != 102 && r.ToPlanetID != 102 && r.FromPlanetID != 104 && r.ToPlanetID != 104
	})
	if i < 0 {
		t.Fatal("对照已验合同没有一条不改端点的航线")
	}
	retained := old.Routes[i]
	half := retained
	half.RatePerMinute /= 2
	half.VesselLoad /= 2
	half.VesselPowerMW /= 2
	half.WarperRatePerMinute /= 2
	old.Routes = slices.Replace(old.Routes, i, i+1, half, half)
	sameHost := map[int64]int64{102: 101, 104: 101}
	if _, ok := seed.absorbWorksites(t.Context(), world, old, sameHost); ok {
		t.Fatal("两座矿场不能分别占用承接星同一份剩余矿量")
	}
	if _, ok := seed.absorbWorksites(t.Context(), world, old, map[int64]int64{102: 104, 104: 103}); ok {
		t.Fatal("已撤工地不能作为另一项迁移的承接星")
	}
	old.Actuals[101].ConnectedMining[1001] = 90
	shared, ok := seed.absorbWorksites(t.Context(), world, old, sameHost)
	if !ok || !slices.Equal(worksiteIDs(shared), []int64{101, 103, 105}) || len(shared.Planets[0].Mines) != 1 ||
		shared.Planets[0].Mines[0].RatePerMinute != 90 {
		t.Fatalf("同一工地收到两个矿场的实接供量后应统一结算：%t %v", ok, worksiteIDs(shared))
	}
	old.Actuals[101].ConnectedMining[1001] = 60
	new, ok := seed.absorbWorksites(t.Context(), world, old, map[int64]int64{102: 101, 104: 103})
	if !ok || !slices.Equal(worksiteIDs(new), []int64{101, 103, 105}) {
		t.Fatalf("共享工地一次收回两站失败：%v / %v", ok, worksiteIDs(new))
	}
	repeat := slices.Index(new.Routes, half)
	if repeat < 0 || repeat+1 == len(new.Routes) || new.Routes[repeat+1] != half {
		t.Fatal("未换端点的两笔重复航路必须保持原始记录与顺序")
	}
	if _, err := verifyCandidate(t.Context(), &new, old, assignment{}, world, verify, func(Progress) {}); err != nil {
		t.Fatal("共享物流与宿主矿口整体验证失败", err)
	}
}

func TestAbsorbPowerPreservesMatchedFuelAndRejectsMixing(t *testing.T) {
	x := &PowerPlan{FacilityID: 2210, FuelItemID: 1803, Count: 1, FuelRatePerMinute: 6, PowerMW: 72, RequiredMW: 50,
		Sources: []PowerSource{{FacilityID: 2210, FuelItemID: 1803, Factor: 1, Count: 1, FuelRatePerMinute: 6, PowerMW: 72}}}
	y := *x
	y.Sources = slices.Clone(x.Sources)
	p, ok := absorbPower(x, &y)
	if !ok || p.Count != 2 || p.FuelRatePerMinute != 12 || p.PowerMW != 144 || p.Sources[0].FuelRatePerMinute != 12 ||
		x.Sources[0].Count != 1 || y.Sources[0].Count != 1 {
		t.Fatalf("合并未原样继承常额燃料，或改了原回执：%+v", p)
	}
	y.Sources[0].Factor = 2
	if _, ok := absorbPower(x, &y); ok {
		t.Fatal("不同功率燃料合同未回到正常方案")
	}
}
