package industryplan

import (
	"context"
	"errors"
	"math"
	"testing"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
)

// TestFuelCountIncludesRealFeedLoad 核对一级燃料爪和共用塔的临界功率，不采用固定预留量。
func TestFuelCountIncludesRealFeedLoad(t *testing.T) {
	data, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		load float64
		want int
	}{{71.921, 1}, {71.923, 2}, {575.795, 8}, {575.797, 9}} {
		c := candidate{req: Request{ConstructionInserterLevel: 1}}
		got, err := c.sourceFor(&location{}, EnergyChoice{FacilityID: 2210, FuelItemID: 1803}, tc.load, data)
		if err != nil || got.Count != tc.want {
			t.Fatalf("基础用电 %.3f MW，得到 %d 台人造恒星，期望 %d：%v", tc.load, got.Count, tc.want, err)
		}
		arms, towers := FuelFeedMinimum(data, got.Count, got.FuelRatePerMinute/float64(got.Count), 1)
		if got.PowerMW < tc.load+arms+float64(towers)*fuelFeedTowerMW(data) {
			t.Fatalf("机组没有覆盖其分拣器/塔：%+v", got)
		}
	}
	arms, towers := FuelFeedMinimum(data, 9, 90, 1)
	if math.Abs(arms-.162) > 1e-9 || towers != 3 {
		t.Fatalf("九台的一级燃料带每组至多四台：%.6f MW，%d 塔", arms, towers)
	}
}

// TestSinglePlanetSmelterPowerIncludesInserters 核对同一批熔炉选用不同分拣器时，首次报价即覆盖必装设备并扣足燃料。
func TestSinglePlanetSmelterPowerIncludesInserters(t *testing.T) {
	for _, tc := range []struct{ level, generators int }{{1, 1}, {3, 2}} {
		choice := EnergyChoice{Mode: "fixed", FacilityID: 2211, FuelItemID: 1802}
		req := Request{EnablePower: true, EnableFuel: true, ConstructionInserterLevel: tc.level,
			Quant: quant.Request{Dataset: "Vanilla"}, Energy: EnergySettings{Default: choice}}
		c := energyCandidateForTest(t, req, map[int64]float64{101: 0})
		site := c.world[101]
		site.plan.Plan = quant.Result{MachineCount: 30, Productions: []quant.Production{
			{RecipeID: 1, MachineID: 2302, MachineCount: 30, PowerMW: 10.8},
		}}
		if err := c.planEnergy(); err != nil {
			t.Fatal(err)
		}
		power := site.plan.Power
		fuel := 1.5 * float64(tc.generators)
		if power == nil || power.Count != tc.generators || power.RequiredMW > power.PowerMW ||
			len(c.result.EnergyNeeds) != 1 || c.result.EnergyNeeds[0] != (quant.ItemRate{ItemID: 1802, RatePerMinute: fuel}) || site.balance[1802] != -fuel {
			t.Fatalf("%d 级分拣器：机组 %+v，燃料目标 %+v，工地净额 %v", tc.level, power, c.result.EnergyNeeds, site.balance)
		}
	}
}

// TestSinglePlanetShippingQuoteKeepsOriginal 报价为厂内运输增发电，电厂占地受限时同星可恢复原报价。
func TestSinglePlanetShippingQuoteKeepsOriginal(t *testing.T) {
	req := Request{EnablePower: true, EnableFuel: true, Quant: quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 1800}}},
		ConstructionInserterLevel: 3, ConstructionBeltLevel: 3, ConstructionDroneCargo: 25,
		Energy: EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2204, FuelItemID: 1006}}}
	world := World{Planets: []Planet{{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true,
		Resources: []Resource{{ItemID: 1001, Kind: "solid", Count: 1000}, {ItemID: 1006, Kind: "solid", Count: 1000}}}}}
	var quotes []PowerPlan
	result, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		if !site.SinglePlanet || site.PlanetID != 101 || site.Power == nil || site.Power.FuelItemID != 1006 {
			t.Fatalf("单星工地或指定煤电改变：%+v", site.Power)
		}
		quotes = append(quotes, *site.Power)
		if len(quotes) == 1 {
			return PlanetActual{}, &PowerSiteError{FacilityID: 2204, Placed: site.Power.Count - 1, Err: errors.New("本星燃料机组用地有限")}
		}
		return PlanetActual{Ports: site.Ports, Power: site.Power}, nil
	}, nil)
	if err != nil || !result.Verified || len(quotes) != 2 || quotes[1].Count >= quotes[0].Count ||
		quotes[1].FuelRatePerMinute >= quotes[0].FuelRatePerMinute || len(result.AchievedTargets) != 1 || result.AchievedTargets[0].RatePerMinute != 1800 {
		t.Fatalf("同星燃料机组候选 %+v，交付 %+v，状态 %s，错误 %v", quotes, result.AchievedTargets, result.Status, err)
	}
}

// TestMiningOnlyCountsTowersAndLargeMinerSetting 核对没有制造行的矿星也保留已规划矿塔，且大矿倍率使用实装平方律。
func TestMiningOnlyCountsTowersAndLargeMinerSetting(t *testing.T) {
	data, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	site := &location{plan: PlanetPlan{Mines: []Mine{{FacilityID: 2316, FacilityMultiplier: 2, Count: 3}}}}
	req := Request{ConstructionInserterLevel: 1, ConstructionBeltLevel: 1}
	got := powerDemand(data, site) + estimatedFactoryEquipmentMW(t.Context(), data, req, site, 0)
	if want := 3 * (2.94*4 + .06); math.Abs(got-want) > 1e-9 {
		t.Fatalf("大矿机和专属矿塔预计 %.6f MW，期望 %.6f MW", got, want)
	}
}

// TestMiningCountCannotExceedPhysicalOutlets 以 2302 的 7560 煤合同重现不能仅按矿点计六台矿机。
func TestMiningCountCannotExceedPhysicalOutlets(t *testing.T) {
	for _, tc := range []struct {
		maximize bool
		expected int
	}{{true, 7}, {false, 21}} {
		body := Planet{ID: 2302, Buildable: true, ResourcesKnown: true,
			Resources: []Resource{{ItemID: 1006, Kind: "solid", CapacityPerMinute: 9000, UnitRatePerMinute: 1260}}}
		site := &location{planet: body}
		c := candidate{req: Request{Mining: MiningSettings{FacilityID: 2316, SpeedMultiplier: 1.5, FacilityMultiplier: 1, MaximizeOutput: tc.maximize}},
			world: map[int64]*location{2302: site}, miningBeltLevel: 1}
		if supplied := c.useResource(site, 1006, 7560, map[int64]float64{}, []int64{2302}, nil); supplied != 7560 {
			t.Fatalf("限制单矿机流量不应减少已分配的合计矿量：%.3f", supplied)
		}
		if len(site.plan.Mines) != 1 || site.plan.Mines[0].Count != tc.expected {
			t.Fatalf("最大化=%t 矿机数量：%+v，期望 %d", tc.maximize, site.plan.Mines, tc.expected)
		}
	}
}
