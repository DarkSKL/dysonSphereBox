package industryplan

import (
	"math"
	"slices"
	"testing"
)

// TestVerifiedLayoutMatchesPowerEstimate 仅名义用电变化不应重建；改矿、改港、失去供电余量均恢复实际核验。
func TestVerifiedLayoutMatchesPowerEstimate(t *testing.T) {
	ports := []Port{{ItemID: 1001, Kind: "export", PeerPlanetID: 5105, RatePerMinute: 12300}}
	old := verifiedLayout{site: PlanetPlan{PlanetID: 1103, Ports: ports, Power: &PowerPlan{FacilityID: 2210, FuelItemID: 1803, Count: 29, FuelRatePerMinute: 17.4, PowerMW: 2088, RequiredMW: 1998.127}},
		actual: PlanetActual{Ports: ports, Power: &PowerPlan{FacilityID: 2210, FuelItemID: 1803, Count: 29, FuelRatePerMinute: 17.4, PowerMW: 2088, RequiredMW: 1893.399}}}
	for _, tc := range []struct {
		name string
		edit func(*PlanetPlan, *PlanetActual)
		want bool
	}{
		{"仅下降名义负荷", func(*PlanetPlan, *PlanetActual) {}, true},
		{"超过实际额定功率", func(next *PlanetPlan, _ *PlanetActual) { next.Power.RequiredMW = 2100 }, false},
		{"非有限估值", func(next *PlanetPlan, _ *PlanetActual) { next.Power.RequiredMW = math.NaN() }, false},
		{"实际旧网不足", func(_ *PlanetPlan, actual *PlanetActual) { actual.Power.RequiredMW = 2100 }, false},
		{"改点供货", func(next *PlanetPlan, _ *PlanetActual) { next.Ports[0].PeerPlanetID = 702 }, false},
		{"改矿区", func(next *PlanetPlan, _ *PlanetActual) { next.Mines = []Mine{{ItemID: 1001, RatePerMinute: 12329.46}} }, false},
		{"旧端口实物不足", func(_ *PlanetPlan, actual *PlanetActual) { actual.Ports[0].RatePerMinute = 12300 - 1 }, false},
		{"改燃料", func(next *PlanetPlan, _ *PlanetActual) { next.Power.FuelRatePerMinute = 18 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, actual := old.site, old.actual
			planned, grid := *next.Power, *actual.Power
			next.Power, actual.Power = &planned, &grid
			next.Ports, actual.Ports = slices.Clone(next.Ports), slices.Clone(actual.Ports)
			planned.RequiredMW = 1986.529
			tc.edit(&next, &actual)
			prior := verifiedLayout{site: old.site, actual: actual}
			if got := prior.matches(next); got != tc.want || prior.matches(next) != got || old.site.Power.RequiredMW != 1998.127 || old.actual.Ports[0].RatePerMinute != 12300 {
				t.Fatalf("复用结论为 %v，预期 %v，或重复核对改了原凭证", got, tc.want)
			}
		})
	}
}
