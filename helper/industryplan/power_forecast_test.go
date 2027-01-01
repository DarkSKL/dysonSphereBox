package industryplan

import (
	"math"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestFactoryDroneRelayForecast 核对装船前的中转只消耗同星供给，不能重复计算进口或派船负荷。
func TestFactoryDroneRelayForecast(t *testing.T) {
	site := &location{plan: PlanetPlan{
		Plan: quant.Result{Productions: []quant.Production{{
			Inputs:  []quant.ItemRate{{ItemID: 1001, RatePerMinute: 60}},
			Outputs: []quant.ItemRate{{ItemID: 1101, RatePerMinute: 60}},
		}}},
		Mines: []Mine{{ItemID: 1001, RatePerMinute: 100}},
		Ports: []Port{
			{Kind: "export", ItemID: 1001, RatePerMinute: 100},
			{Kind: "export", ItemID: 1101, RatePerMinute: 60},
			{Kind: "export", ItemID: 1102, RatePerMinute: 50},
			{Kind: "import", ItemID: 1102, RatePerMinute: 50},
		},
	}}
	const cargo = 70
	old := estimatedFactoryDronePower(site, cargo, false)
	forecast := estimatedFactoryDronePower(site, cargo, true)
	if old <= 0 || math.Abs(forecast/old-160.0/60) > 1e-9 {
		t.Fatalf("原预测 %g，本地货量应从 60 到 160，实际预测 %g", old, forecast)
	}
}

// TestMineRelayForecastUsesSharedSourceBays 核对多目的地共占该矿种的船位，配套塔可直发的货物及人工运输不增加派机预算。
func TestMineRelayForecastUsesSharedSourceBays(t *testing.T) {
	const siteID int64 = 17
	site := &location{planet: Planet{ID: siteID}, plan: PlanetPlan{Mines: []Mine{
		{ItemID: 1006, FacilityID: 2316, Count: 2, RatePerMinute: 80},
		{ItemID: 1001, FacilityID: 2316, Count: 1, RatePerMinute: 70},
	}}}
	c := candidate{ids: []int64{siteID}, world: map[int64]*location{siteID: site}, estimateExportRelay: true,
		req: Request{ConstructionDroneCargo: 70, Logistics: LogisticsSettings{VesselsPerStation: 10}}, result: Result{Routes: []Route{
			{FromPlanetID: siteID, ToPlanetID: 21, ItemID: 1006, VesselLoad: 10, RatePerMinute: 50},
			{FromPlanetID: siteID, ToPlanetID: 22, ItemID: 1006, VesselLoad: 11, RatePerMinute: 40},
			{FromPlanetID: siteID, ToPlanetID: 22, ItemID: 1001, VesselLoad: 10, RatePerMinute: 70},
			{FromPlanetID: siteID, ToPlanetID: 23, ItemID: 1001, RatePerMinute: 500},
		}}}
	if got, want := c.mineRelayPower()[siteID], forecastDroneMW(site.planet, 80, 70); math.Abs(got-want) > 1e-9 {
		t.Fatalf("矿塔中转预估 %g MW，应为 %g MW", got, want)
	}
	site.plan.Plan.Productions = []quant.Production{{MachineCount: 1}}
	if c.mineRelayPower()[siteID] != 0 {
		t.Fatal("重复加入了制造星的本地配送")
	}
}

// TestMineRelayUnequalOutputs 复现退出档 1703 的三台矿机。船时合计小于三塔总船位，但一条高产支路要借塔。
func TestMineRelayUnequalOutputs(t *testing.T) {
	const id int64 = 1703
	site := &location{planet: Planet{ID: id}, plan: PlanetPlan{Mines: []Mine{
		{ItemID: 1006, FacilityID: 2316, Count: 3, RatePerMinute: 2790},
	}}}
	c := candidate{estimateExportRelay: true, ids: []int64{id}, world: map[int64]*location{id: site},
		req:    Request{ConstructionBeltLevel: 1, ConstructionDroneCargo: 70, Mining: MiningSettings{MaximizeOutput: true}, Logistics: LogisticsSettings{VesselsPerStation: 10}},
		result: Result{Routes: []Route{{FromPlanetID: id, ItemID: 1006, RatePerMinute: 2790, VesselLoad: 26.779076560950983}}}}
	if got := c.mineRelayPower()[id]; got != forecastDroneMW(site.planet, 2790, 70) {
		t.Fatalf("最高产三带矿塔的预计船时超过 10，应预留中转电量，实际 %g MW", got)
	}
	c.result.Routes[0].VesselLoad = 25
	if got := c.mineRelayPower()[id]; got != 0 {
		t.Fatalf("最高产支路亦有充足船位时不应预留中转，得到 %g MW", got)
	}
}
