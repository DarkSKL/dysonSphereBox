package industryplan

import (
	"context"
	"testing"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
)

func TestRetainedMiningCapacity(t *testing.T) {
	const ore = 1006
	res := Resource{ItemID: ore, Kind: "solid", Source: "saved", Count: 2}
	mine := Mine{ItemID: ore, Kind: "solid", Source: "saved", FacilityID: 2301, SpeedMultiplier: 1.5, FacilityMultiplier: 1}
	req := Request{Mining: MiningSettings{FacilityID: 2301, SpeedMultiplier: 1.5, FacilityMultiplier: 1, CoveredVeins: 2}}
	previous := &Result{
		Verified: true, miningSnapshotID: "snap",
		Planets: []PlanetPlan{{PlanetID: 101, Mines: []Mine{mine}}, {PlanetID: 102, Mines: []Mine{mine}}, {PlanetID: 103}},
		Actuals: map[int64]PlanetActual{101: {ConnectedMining: map[int]float64{ore: 120}}, 102: {ConnectedMining: map[int]float64{ore: 135}}},
	}
	planets := map[int64]Planet{101: {ID: 101, Buildable: true}, 102: {ID: 102, Buildable: true}, 103: {ID: 103, Buildable: true}}
	world := World{
		SnapshotID: "snap",
		CachedResources: func(id int64) ([]Resource, bool, bool) {
			switch id {
			case 101:
				return []Resource{res}, true, true
			case 102:
				return nil, false, true
			default:
				t.Fatalf("unexpected cached star %d", id)
				return nil, false, false
			}
		},
		ResolveResources: func(_ context.Context, id int64) ([]Resource, bool, error) {
			if id != 102 {
				t.Fatalf("unexpected resolved star %d", id)
			}
			return []Resource{res}, true, nil
		},
	}
	retained, err := prepareRetainedMining(context.Background(), req, world, previous, planets)
	if err != nil {
		t.Fatal(err)
	}
	if capacity, _, _ := siteResourceCapacity(retained, 101, res, 120); capacity != 120 {
		t.Fatalf("retained capacity = %g, want 120", capacity)
	}
	if capacity, _, _ := siteResourceCapacity(req, 101, res, 120); capacity != 90 {
		t.Fatalf("ordinary capacity = %g, want 90", capacity)
	}
	base := quant.Result{RawInputs: []quant.ItemRate{{ItemID: ore, RatePerMinute: 250}}}
	if gaps := miningSupplyGaps(retained, base, planets, []int64{101, 102}); len(gaps) != 0 {
		t.Fatalf("retained aggregate rejected two physically connected sources: %+v", gaps)
	}
	withShared := allowSharedMining(retained, base, planets, []int64{101, 102}, func(context.Context, PlanetPlan) (PlanetActual, error) {
		return PlanetActual{}, nil
	})
	if !withShared.sharedMiningItems[ore] || len(withShared.retainedMiningCapacity) != 2 {
		t.Fatal("ordinary fallback lost its co-mining option or retained capacity was discarded")
	}
	catalog, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	c := energyCandidateForTest(t, retained, map[int64]float64{101: 0, 102: 0})
	c.req = retained
	for id, site := range c.world {
		site.planet = planets[id]
	}
	key := resourceSite{101, ore}
	c.sourceLimits = map[resourceSite]float64{key: 110}
	c.excludedSources = map[resourceSite]bool{{102, ore}: true}
	if available, _, _ := c.availableFuelRaw(ore, catalog); available != 110 {
		t.Fatalf("usable fuel raw = %g, want 110", available)
	}
	if got := c.miningContribution(c.world[101], ore, 0, 140); got != 110 {
		t.Fatalf("local contribution = %g, want 110", got)
	}
	if got := c.useResource(c.world[101], ore, 140, map[int64]float64{}, []int64{101, 102}, nil); got != 110 {
		t.Fatalf("assigned mining = %g, want 110", got)
	}
	depleted := 0.0
	res.RemainingItems = &depleted
	if capacity, _, _ := siteResourceCapacity(retained, 101, res, 120); capacity != 0 {
		t.Fatalf("depleted capacity = %g, want zero", capacity)
	}
	world.SnapshotID = "different"
	other, err := prepareRetainedMining(context.Background(), req, world, previous, planets)
	if err != nil || len(other.retainedMiningCapacity) != 0 {
		t.Fatalf("different snapshot admitted capacity: %v, %v", other.retainedMiningCapacity, err)
	}
	world.SnapshotID = "snap"
	req.Mining.SpeedMultiplier = 2
	other, err = prepareRetainedMining(context.Background(), req, world, previous, planets)
	if err != nil || len(other.retainedMiningCapacity) != 0 {
		t.Fatalf("different multiplier admitted capacity: %v, %v", other.retainedMiningCapacity, err)
	}
}
