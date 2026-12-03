package industryplan

// 职责：核对优先保留旧矿路不破坏新合同守恒、星球选择和物流规则。
// 使用：充分开发分工回归；边界：仅运行候选分配与真实航次估算。

import (
	"math"
	"testing"
)

// TestSurveyedMiningRoutesOnlyVerifiedMines 排除非获选星球、轨道采集和超出原采出量的航线。
func TestSurveyedMiningRoutesOnlyVerifiedMines(t *testing.T) {
	book := Result{
		Planets: []PlanetPlan{
			{PlanetID: 101, Mines: []Mine{{ItemID: 1006, Kind: "solid", RatePerMinute: 60}, {ItemID: 1007, Kind: "orbital", RatePerMinute: 500}}},
			{PlanetID: 102}, {PlanetID: 103},
		},
		Routes: []Route{
			{FromPlanetID: 101, ToPlanetID: 999, ItemID: 1006, RatePerMinute: 500},
			{FromPlanetID: 101, ToPlanetID: 102, ItemID: 1007, RatePerMinute: 500},
			{FromPlanetID: 101, ToPlanetID: 102, ItemID: 1006, RatePerMinute: 35},
			{FromPlanetID: 101, ToPlanetID: 103, ItemID: 1006, RatePerMinute: 75},
		},
	}
	if routes := surveyedMiningRoutes(book); len(routes) != 0 {
		t.Fatalf("未核验结果被当作前档实物：%+v", routes)
	}
	book.Verified = true
	routes := surveyedMiningRoutes(book)
	if len(routes) != 1 || len(routes[1006]) != 2 || routes[1006][0].RatePerMinute != 35 || routes[1006][1].RatePerMinute != 25 {
		t.Fatalf("旧矿源按类别、星球及采出量过滤失败：%+v", routes)
	}
	if book.Routes[3].RatePerMinute != 75 {
		t.Fatal("改写了前档原始航线")
	}
}

// TestMiningRouteReservationKeepsNormalFallback 用同一新合同对比航线保留、船时重算和禁止配对后的普通补缺。
func TestMiningRouteReservationKeepsNormalFallback(t *testing.T) {
	const coal = 1006
	prepare := func() *candidate {
		plan := Request{}
		c := energyCandidateForTest(t, plan, map[int64]float64{101: 0, 102: 0, 103: 0, 104: 0})
		c.ids = []int64{101, 102, 103, 104}
		for _, id := range c.ids {
			c.world[id].planet.StarID = 1
			c.world[id].planet.Position = [3]float64{float64(id-100) * 10000, 0, 0}
		}
		c.world[101].planet.Position[0] = 25000
		c.world[101].plan.Mines = []Mine{{ItemID: 1001, RatePerMinute: 30}}
		c.world[102].planet.Position[0] = 55000
		for _, id := range []int64{101, 102} {
			c.world[id].planet.Resources = []Resource{{ItemID: coal, Kind: "solid", Source: "saved", CapacityPerMinute: 200, UnitRatePerMinute: 30}}
		}
		c.sourceLimits = map[resourceSite]float64{{planetID: 101, itemID: coal}: 60, {planetID: 102, itemID: coal}: 150}
		c.surveyedMining = map[int]map[int64]float64{coal: {101: 60, 102: 150}}
		c.world[103].balance[coal] = -90
		c.world[104].balance[coal] = -75
		return c
	}
	routes := map[int][]Route{coal: {
		{FromPlanetID: 101, ToPlanetID: 104, ItemID: coal, RatePerMinute: 60, VesselPowerMW: 999, VesselLoad: 999},
		{FromPlanetID: 102, ToPlanetID: 103, ItemID: coal, RatePerMinute: 90, VesselPowerMW: 999, VesselLoad: 999},
	}}
	flow := func(c *candidate, from, to int64) float64 {
		var total float64
		for _, route := range c.result.Routes {
			if route.FromPlanetID == from && route.ToPlanetID == to {
				total += route.RatePerMinute
			}
		}
		return total
	}
	retained := prepare()
	retained.preferredMiningRoutes = routes
	retained.allocate(coal, true, false, false)
	if flow(retained, 101, 104) != 60 || flow(retained, 102, 103) != 90 || flow(retained, 102, 104) != 15 {
		t.Fatalf("未优先保留原航线或剩余缺口未普通补足：%+v", retained.result.Routes)
	}
	for _, r := range retained.result.Routes {
		if r.VesselLoad <= 0 || r.VesselLoad >= 999 || r.VesselPowerMW >= 999 || r.VesselPowerMW <= 0 {
			t.Fatalf("本档船时和实耗估算未独立重算：%+v", r)
		}
	}
	banned := prepare()
	banned.preferredMiningRoutes = routes
	banned.remoteRules = func(from, to, item int64) (bool, bool) { return true, from == 101 && to == 104 }
	banned.allocate(coal, true, false, false)
	if flow(banned, 101, 104) != 0 || flow(banned, 102, 104) != 60 || len(banned.result.External) != 1 || banned.result.External[0].Kind != "resource-shortfall" || math.Abs(banned.result.External[0].RatePerMinute-15) > 1e-6 {
		t.Fatalf("受禁止航线绕过新约束：%+v", banned.result.Routes)
	}
	ordinary := prepare()
	ordinary.remoteRules = banned.remoteRules
	ordinary.allocate(coal, true, false, false)
	if flow(ordinary, 101, 103) != 60 || len(ordinary.result.External) != 0 || ordinary.world[104].balance[coal] != 0 {
		t.Fatalf("无优先航线的普通候选改变：%+v", ordinary.result.Routes)
	}
}
