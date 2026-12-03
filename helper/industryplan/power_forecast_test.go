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
