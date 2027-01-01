package industryplan

import "testing"

func TestRetainedSourceRepairUsesExactPrefixAndKeepsFallback(t *testing.T) {
	const coal, stone = 1006, 1005
	var h retainedSourceRepairs
	base := assignment{retainedWorksites: true, sourceLimits: map[resourceSite]float64{{901, coal}: 7830}}
	prior := Result{Actuals: map[int64]PlanetActual{204: {ConnectedMining: map[int]float64{coal: 4950}}}}
	issue := &SourcePlacementError{ItemID: coal, AvailableRatePerMinute: 4320}
	var book Result
	for _, id := range []int64{204, 901, 2302, 6005} {
		book.Planets = append(book.Planets, PlanetPlan{PlanetID: id, Mines: []Mine{{ItemID: stone, FacilityID: 2316, Kind: "solid", RatePerMinute: 720}, {ItemID: coal, FacilityID: 2316, Kind: "solid", RatePerMinute: 5700}}})
		if _, ok := h.offer(base, book, prior, id, issue, nil); ok {
			t.Fatal("first occurrence should use its own repair")
		}
	}
	book.Planets[0].Mines[0].RatePerMinute = 721
	if _, ok := h.offer(base, book, prior, 204, issue, nil); ok {
		t.Fatal("different mining prefix")
	}
	book.Planets[0].Mines[0].RatePerMinute = 720
	book.Planets[0].Ports = []Port{{ItemID: coal, Kind: "export"}}
	if _, ok := h.offer(base, book, prior, 204, issue, nil); ok {
		t.Fatal("different source outlet")
	}
	book.Planets[0].Ports = nil
	trial, ok := h.offer(base, book, prior, 204, issue, nil)
	if !ok || trial.sourceLimits[resourceSite{204, coal}] != 4950 || trial.sourceLimits[resourceSite{6005, coal}] != 4320 || len(base.sourceLimits) != 1 {
		t.Fatalf("restricted trial=%v original=%v", trial.sourceLimits, base.sourceLimits)
	}
	if _, ok := h.offer(base, book, prior, 204, issue, nil); ok {
		t.Fatal("one grouped trial per solve")
	}
}
