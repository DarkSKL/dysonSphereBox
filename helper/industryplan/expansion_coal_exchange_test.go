package industryplan

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"DysonSphereBox/helper/transport"
)

// TestProbeRetainedCoalExchange 只在矿序调整、原供方减额和另一个合法同域供方都通过后送联合候选。
func TestProbeRetainedCoalExchange(t *testing.T) {
	const source, donor, peer = 101, 102, 201
	const silicon = 1003
	mining := func(item int, rate float64) Mine {
		return Mine{ItemID: item, Kind: "solid", FacilityID: 2316, RatePerMinute: rate}
	}
	port := func(item int, kind string, id int64, rate float64) Port {
		return Port{ItemID: item, Kind: kind, PeerPlanetID: id, RatePerMinute: rate}
	}
	r := Route{FromPlanetID: source, ToPlanetID: peer, ItemID: silicon, RatePerMinute: 9990}
	base := Result{Verified: true, Planets: []PlanetPlan{
		{PlanetID: source, Mines: []Mine{mining(silicon, 9990), mining(coalItemID, 9720)}, Ports: []Port{port(silicon, "mining", 0, 9990), port(coalItemID, "mining", 0, 9720), port(silicon, "export", peer, 9990)}},
		{PlanetID: donor, Mines: []Mine{mining(silicon, 4495)}, Ports: []Port{port(silicon, "mining", 0, 4495)}},
		{PlanetID: peer},
	}, Routes: []Route{r}, Actuals: map[int64]PlanetActual{donor: {ConnectedMining: map[int]float64{silicon: 5400}}}}
	req := Request{ConstructionBeltLevel: 1, Mining: MiningSettings{FacilityID: 2316}, coalMiningUpper: map[int64]float64{source: 11340}}
	profile := transport.VesselProfile{Cargo: 600, CruiseSpeed: 1200, WarpDistance: 120000, WarpSpeed: 240000, TurnaroundSeconds: 10}
	ps := map[int64]Planet{source: {ID: source, Buildable: true}, donor: {ID: donor, Buildable: true, Position: [3]float64{12000}}, peer: {ID: peer, Buildable: true, Position: [3]float64{40000}}}
	var calls []int64
	world := World{CheckSourceSites: func(_ context.Context, p PlanetPlan) error {
		calls = append(calls, p.PlanetID)
		if p.PlanetID == source {
			if p.Mines[0].ItemID != coalItemID || p.Mines[0].RatePerMinute != 10800 {
				t.Fatalf("coal alternative=%+v", p)
			}
			if p.Mines[1].RatePerMinute == 9990 {
				return &SourcePlacementError{ItemID: silicon, AvailableRatePerMinute: 9720}
			}
			if p.Mines[1].RatePerMinute != 9720 || p.Ports[2].RatePerMinute != 9720 {
				t.Fatalf("source displaced a different amount")
			}
			return nil
		}
		if p.PlanetID != donor || p.Mines[0].RatePerMinute != 4765 || p.Ports[1] != port(silicon, "export", peer, 270) {
			return fmt.Errorf("incorrect alternate supply")
		}
		return nil
	}}
	before := assignment{retainedWorksites: true, preferredMiningRoutes: map[int][]Route{silicon: {r}}}
	miss := &SourcePlacementError{ItemID: coalItemID, AvailableRatePerMinute: 9720}
	after, ok := probeRetainedCoalExchange(t.Context(), req, profile, world, before, base, ps, source, miss)
	if !ok || !slices.Equal(calls, []int64{source, source, donor}) || !after.coalFirstSites[source] {
		t.Fatalf("candidate=%+v calls=%v", after, calls)
	}
	if after.sourceLimits[resourceSite{source, silicon}] != 9720 || after.sourceLimits[resourceSite{source, coalItemID}] != 10800 ||
		after.sourceLimits[resourceSite{donor, silicon}] != 4765 ||
		after.preferredMiningRoutes[silicon][0].RatePerMinute != 9720 || after.preferredMiningRoutes[silicon][1].FromPlanetID != donor ||
		base.Planets[0].Mines[0].RatePerMinute != 9990 || before.preferredMiningRoutes[silicon][0] != r {
		t.Fatalf("mine limits, route conservation or fallback changed")
	}
	world.RemoteRules = func(from, to, item int64) (bool, bool) { return false, true }
	if rejected, ok := probeRetainedCoalExchange(t.Context(), req, profile, world, before, base, ps, source, miss); ok || rejected.coalFirstSites[source] {
		t.Fatal("cannot publish a banned replacement route")
	}
}
