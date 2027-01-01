package industryplan

import (
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestFactoryConsolidationMovesOnlyWithdrawnBlocks(t *testing.T) {
	coal := Mine{ItemID: 1006, RatePerMinute: 90, ConnectedCapacityPerMinute: 90}
	iron := Mine{ItemID: 1001, RatePerMinute: 60, ConnectedCapacityPerMinute: 60}
	row := func(n int) quant.Production {
		return quant.Production{RecipeID: 17, MachineCount: n, Inputs: []quant.ItemRate{{ItemID: 1006, RatePerMinute: 50}}}
	}
	site := func(id int64, block string, n int, mines ...Mine) PlanetPlan {
		return PlanetPlan{PlanetID: id, BlockIDs: []string{block}, Plan: quant.Result{MachineCount: n, Productions: []quant.Production{row(n)}}, Mines: mines}
	}
	book := Result{Verified: true, CenterPlanetID: 3, Planets: []PlanetPlan{
		site(1, "move", 32, coal), site(2, "stays-near", 16, iron), site(3, "stays-large", 256, coal),
	}, Actuals: map[int64]PlanetActual{
		2: {ConnectedMining: map[int]float64{1001: 100}}, 3: {ConnectedMining: map[int]float64{1006: 100}},
	}}
	world := World{Planets: []Planet{
		{ID: 1, Buildable: true}, {ID: 2, Buildable: true, DrySurface: true},
		{ID: 3, Buildable: true, Resources: []Resource{{ItemID: 1006, Kind: "solid", CapacityPerMinute: 250, UnitRatePerMinute: 20}}},
		{ID: 99, Buildable: true, DrySurface: true},
	}}
	req := Request{DeliveryPlanetIDs: map[int]int64{6006: 2}}
	if got := factoryConsolidationCandidates(req, world, book, nil); !slices.Equal(got, []int64{1}) {
		t.Fatalf("只撤符合条件的制造矿星：%v", got)
	}
	p, ok := factoryConsolidationPolicy(t.Context(), req, world, book, []int64{1})
	if !ok || p.moves["move"] != 2 || p.moves["stays-near"] != 2 || p.moves["stays-large"] != 3 ||
		!slices.Equal(p.previousBlocks[2], []string{"stays-near", "move"}) || p.previousBlocks[1] != nil {
		t.Fatalf("不得改变未撤工序、工序前缀和已建域：%+v", p)
	}
	if _, ok = p.sourceLimits[resourceSite{planetID: 3, itemID: 1006}]; ok {
		t.Fatal("需允许原煤站接手撤站煤量")
	}
	if p.sourceLimits[resourceSite{planetID: 2, itemID: 1001}] != 100 {
		t.Fatalf("不应清除无关铁矿工程信息：%v", p.sourceLimits)
	}
	if len(book.Planets[1].BlockIDs) != 1 || book.Planets[0].BlockIDs[0] != "move" {
		t.Fatal("不得就地改写已验基线")
	}
	if _, ok = factoryConsolidationPolicy(t.Context(), req, world, book, []int64{2}); ok {
		t.Fatal("不得撤显式交付星")
	}
}

func TestFactoryConsolidationMixedSourcesShareCapacity(t *testing.T) {
	mine := []Mine{{ItemID: 1006, RatePerMinute: 90, ConnectedCapacityPerMinute: 90}}
	book := Result{Verified: true, CenterPlanetID: 3, Planets: []PlanetPlan{
		{PlanetID: 1, Mines: mine},
		{PlanetID: 2, Mines: mine, BlockIDs: []string{"move"}, Plan: quant.Result{MachineCount: 32, Productions: []quant.Production{{MachineCount: 32}}}},
		{PlanetID: 3, Mines: []Mine{{ItemID: 1006, RatePerMinute: 90, ConnectedCapacityPerMinute: 220}}},
	}}
	world := World{Planets: []Planet{{ID: 1, Buildable: true}, {ID: 2, Buildable: true}, {ID: 3, Buildable: true}}}
	if got := factoryConsolidationCandidates(Request{}, world, book, nil); !slices.Equal(got, []int64{2}) {
		t.Fatalf("混合站单独可试：%v", got)
	}
	if got := factoryConsolidationCandidates(Request{}, world, book, []int64{1}); len(got) != 0 {
		t.Fatalf("混合站与纯矿站不可共用同一130煤余量：%v", got)
	}
	if _, ok := factoryConsolidationPolicy(t.Context(), Request{}, world, book, []int64{1, 2}); ok {
		t.Fatal("不能尝试额定煤已不足的双撤")
	}
}
