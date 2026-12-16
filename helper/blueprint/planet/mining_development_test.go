package planet

// 文件职责：使用小型合成矿区核对全星开发与订单、库存、供电的边界。

import (
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// developmentMineInput 在原订单之外加入另一堆铁、铜、油和两处不可采资源。
func developmentMineInput() ProductionRequest {
	in := miningPartialInput(60)
	in.Resources.SHA256 = "合成矿区"
	in.Plan.Ports = []industryplan.Port{{ItemID: 1001, Kind: "mining", RatePerMinute: 60}, {ItemID: 1001, Kind: "delivery", RatePerMinute: 60}}
	for i, id := range []int64{1001, 1002, 1007, 1003, 1004} {
		v := in.Resources.Veins[0]
		v.ID, v.GroupID, v.ItemID, v.VeinType = int64(i+2), int64(i+2), id, id-1000
		lon := float64(i+1) * .9
		v.Position = galaxy.Vector{X: 200 * math.Sin(lon), Z: -200 * math.Cos(lon)}
		switch id {
		case 1007:
			rate := 2.0
			v.Rate = &rate
		case 1003:
			v.MinerEntityIDs = []int64{4}
		case 1004:
			v.Position.Z = -120
			v.Position.X = 0
		}
		in.Resources.Veins = append(in.Resources.Veins, v)
	}
	return in
}

// TestDevelopPlanetResources 独立解码额外矿路，逐段确认出带进入本星仓储，且不能复用作交付凭证。
func TestDevelopPlanetResources(t *testing.T) {
	in := developmentMineInput()
	ctx := WithMiningWitness(WithTemplateCache(t.Context()), nil)
	base, err := Generate(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Options.DevelopResources = &industryplan.MiningSettings{SpeedMultiplier: 3}
	in.Options.Setting.RequestStationWarpers = true
	got, err := Generate(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Mining) != 4 || got.StationCount != 4 || got.RequiredGridMW <= base.RequiredGridMW || !reflect.DeepEqual(got.Actual.Ports, base.Actual.Ports) {
		t.Fatalf("实装负荷、矿机或端口不符：%+v，%+v", got.Mining, got.Actual.Ports)
	}
	if err := industryplan.CheckSiteWitness(in.Plan, got.Actual); err != nil {
		t.Fatal(err)
	}
	doc, err := blueprint.Decode(got.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for _, row := range got.Mining {
		if len(row.VeinIDs) != 1 || seen[row.VeinIDs[0]] || row.VeinIDs[0] < 1 || row.VeinIDs[0] > 4 {
			t.Fatalf("矿点错误：%+v", row)
		}
		seen[row.VeinIDs[0]] = true
		if row.ReserveStorage == 0 {
			continue
		}
		i := row.BuildingIndex
		miner, station := doc.Buildings[i], doc.Buildings[i+1]
		p := station.Parameters
		if station.ItemID != 2104 || int(miner.ItemID) != row.FacilityID || int(p[0]) != row.ItemID || p[1] != 0 || p[2] != 0 || p[6] != 0 || int(p[3]) != row.ReserveStorage {
			t.Fatalf("独立仓储参数不符：%v", p[:10])
		}
		if row.ItemID == 1007 && (row.FacilityID != 2307 || row.RatePerMinute != 360) {
			t.Fatalf("井口速率错误：%+v", row)
		}
		j := i + 2
		if doc.Buildings[j].InputObjIdx != miner.Index {
			t.Fatal("出带未接矿机")
		}
		for ; j < len(doc.Buildings); j++ {
			b := doc.Buildings[j]
			if b.ItemID < 2001 || b.ItemID > 2003 {
				t.Fatal("出带中途断开")
			}
			if b.OutputObjIdx == station.Index {
				break
			}
			if b.OutputObjIdx != b.Index+1 {
				t.Fatal("出带跳段")
			}
		}
		if j >= len(doc.Buildings) {
			t.Fatal("未接入仓储塔")
		}
	}
	if got.MiningWitness() == nil {
		t.Fatal("主单矿路凭证丢失")
	}
	for _, routes := range got.MiningWitness().routes {
		if len(routes) != 1 {
			t.Fatalf("额外矿机混入主单凭证：%d", len(routes))
		}
	}
}

// TestDevelopPlanetLimits 塔位有限时优先补缺失矿种，电力不足时退回原交付而非减量。
func TestDevelopPlanetLimits(t *testing.T) {
	in := developmentMineInput()
	in.Plan.Power = &industryplan.PowerPlan{ExternalGridMW: 100}
	base, err := Generate(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	in.Options.DevelopResources = &industryplan.MiningSettings{SpeedMultiplier: 3}
	in.Options.MiningStationLimit = 2
	got, err := Generate(t.Context(), in)
	if err != nil || len(got.Mining) != 2 || got.Mining[1].ItemID == 1001 || got.Mining[1].ReserveStorage == 0 {
		t.Fatalf("塔限下未优先补矿种：%v %+v", err, got.Mining)
	}
	in.Plan.Power.ExternalGridMW = base.Actual.Power.RequiredMW + .0001
	got, err = Generate(t.Context(), in)
	if err != nil || len(got.Mining) != 1 || !reflect.DeepEqual(got.Actual.Ports, base.Actual.Ports) {
		t.Fatalf("超载后未保住主单：%v %+v", err, got.Mining)
	}
}

// TestDevelopPlanetRequiredOnly 合并工地前不重复扩采。获选后即使没有新矿种，也能按开启的最大化选项继续共采。
func TestDevelopPlanetRequiredOnly(t *testing.T) {
	in := miningPartialInput(60)
	in.Options.MaximizeMiningOutput = true
	in.Options.RequiredMiningOnly = true
	ctx := WithTemplateCache(t.Context())
	first, err := Generate(ctx, in)
	if err != nil || len(first.Mining) != 1 {
		t.Fatalf("候选工地提前扩采：%v %+v", err, first.Mining)
	}
	in.Options.RequiredMiningOnly = false
	in.Options.DevelopResources = &industryplan.MiningSettings{SpeedMultiplier: 3, MaximizeOutput: true}
	final, err := Generate(ctx, in)
	if err != nil || len(final.Mining) <= 1 || len(final.Mining) > industryplan.MaxOrdinaryMinersPerVein || final.Mining[1].ReserveStorage == 0 || !reflect.DeepEqual(first.Actual.Ports, final.Actual.Ports) {
		t.Fatalf("最终工地共采、仓储或交付不符：%v %+v", err, final.Mining)
	}
}

// TestDevelopPlanetFactory 无订单采矿合同的制造星也能开矿。额外矿路不可顶替原料进口。
func TestDevelopPlanetFactory(t *testing.T) {
	in := developmentMineInput()
	plan, err := quant.Solve(t.Context(), quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 30}}})
	if err != nil {
		t.Fatal(err)
	}
	in.Plan = industryplan.PlanetPlan{PlanetID: 101, Plan: plan, Ports: []industryplan.Port{
		{ItemID: 1001, Kind: "import", RatePerMinute: 30, PeerPlanetID: 102}, {ItemID: 1101, Kind: "delivery", RatePerMinute: 30},
	}}
	in.Options.Profile = "low"
	in.Options.DevelopResources = &industryplan.MiningSettings{FacilityID: 2316, FacilityMultiplier: 1.7}
	result, err := Generate(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if err := industryplan.CheckSiteWitness(in.Plan, result.Actual); err != nil {
		t.Fatal(err)
	}
	doc, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.ItemCounts[2316] == 0 || result.ItemCounts[2307] != 1 || len(result.Actual.Ports) != 2 {
		t.Fatalf("制造星的采矿或端口不符：%+v，%+v", result.Mining, result.Actual)
	}
	for _, row := range result.Mining {
		if row.ReserveStorage == 0 || row.FacilityID == 2316 && doc.Buildings[row.BuildingIndex].Parameters[329] != 17000 {
			t.Fatalf("额外采集的仓储或倍率错误：%+v", row)
		}
	}
}

// TestDevelopPlanetLiquid 硫酸液面没有离散矿点，验证一条岸线泵站和真实仓储带即可。
func TestDevelopPlanetLiquid(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	water := int64(1116)
	in := ProductionRequest{}
	in.Resources.Terrain.WaterItemID = &water
	in.Options.DevelopResources = &industryplan.MiningSettings{}
	req := Request{PlanetID: 101, TerrainKnown: true, wet: func(p Position) (bool, bool) { return math.Sin(p.Longitude) < 0, true }}
	exp := clusterMining{limit: 10}
	rows, err := exp.appendMiners(t.Context(), &req, in, nil, catalog)
	if err != nil || len(rows) != 1 || rows[0].FacilityID != 2306 || rows[0].ItemID != 1116 || rows[0].ReserveStorage == 0 || rows[0].RatePerMinute != 50 {
		t.Fatalf("硫酸泵未接入仓储：%v %+v", err, rows)
	}
	if _, err := Build(t.Context(), req); err != nil {
		t.Fatal(err)
	}
}
