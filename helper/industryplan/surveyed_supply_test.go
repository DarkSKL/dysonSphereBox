package industryplan

import "testing"

// TestSurveyedSourceAllocationPrefersRealSupplyAndCanExtend 验证新增需求仍可使用其它矿区，受限者须遵从实物容量。
func TestSurveyedSourceAllocationPrefersRealSupplyAndCanExtend(t *testing.T) {
	c := energyCandidateForTest(t, Request{}, map[int64]float64{101: 0, 102: 0})
	for _, s := range c.world {
		s.planet.Resources = []Resource{{ItemID: 1001, Kind: "solid", Count: 100, Source: "saved"}}
	}
	c.surveyedMining = map[int]map[int64]float64{1001: {101: 20}}
	c.sourceLimits = map[resourceSite]float64{{101, 1001}: 20}
	c.world[102].balance[1001] = -55
	c.allocate(1001, true, false, false)
	sites := []PlanetPlan{c.world[101].plan, c.world[102].plan}
	r := surveyedMineRates(Result{Planets: sites})[1001]
	if r[101] != 20 || r[102] != 35 || len(c.result.External) > 0 || c.world[102].balance[1001] != 0 {
		t.Fatalf("实采/新增/交付失配 %+v %+v %+v", r, c.result.External, c.world[102].balance)
	}
	if len(c.result.Routes) != 1 || c.result.Routes[0].RatePerMinute != 20 || c.result.Routes[0].VesselPowerMW <= 0 {
		t.Fatalf("实运缺失 %+v", c.result.Routes)
	}
}
