package industryplan

import (
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

const consolidationCoal = 1006

func TestSourceConsolidationSharesRemainingCapacity(t *testing.T) {
	mine := func(rate, cap float64) []Mine {
		return []Mine{{ItemID: consolidationCoal, RatePerMinute: rate, ConnectedCapacityPerMinute: cap}}
	}
	world := World{Planets: []Planet{{ID: 1, Buildable: true}, {ID: 2, Buildable: true}, {ID: 3, Buildable: true}}}
	book := Result{Verified: true, CenterPlanetID: 3, Planets: []PlanetPlan{
		{PlanetID: 1, Mines: mine(70, 70)}, {PlanetID: 2, Mines: mine(75, 75)}, {PlanetID: 3, Mines: mine(50, 150)},
	}}
	got := sourceConsolidationCandidates(Request{}, world, book)
	if len(got) != 2 || got[0].PlanetID != 1 || got[1].PlanetID != 2 {
		t.Fatalf("两颗矿星应分别可替代：%+v", got)
	}
	if got := sourceConsolidationConnectedDrops(Request{}, world, book); !slices.Equal(got, []int64{1}) {
		t.Fatalf("已接矿源池也必须累计承接需求：%v", got)
	}
	if got := sourceConsolidationDrops(Request{}, world, book); !slices.Equal(got, []int64{1}) {
		t.Fatalf("不能给两颗撤站重复分配100剩余矿量：%v", got)
	}
}

func TestSourceConsolidationUsesKnownUndevelopedVeinsAndProtectsRoles(t *testing.T) {
	known := func(id int64) ([]Resource, bool, bool) {
		if id == 3 {
			return []Resource{{ItemID: 1006, Kind: "solid", Count: 10, Source: "saved"}}, true, true
		}
		return nil, false, false
	}
	world := World{CachedResources: known, Planets: []Planet{{ID: 1, Buildable: true}, {ID: 2, Buildable: true}, {ID: 3, Buildable: true}, {ID: 4, Buildable: true}, {ID: 5, Buildable: true}, {ID: 6, Buildable: true}}}
	mine := []Mine{{ItemID: 1006, RatePerMinute: 55}}
	book := Result{Verified: true, CenterPlanetID: 3, Planets: []PlanetPlan{
		{PlanetID: 1, Mines: mine, Ports: []Port{{ItemID: 1006, Kind: "export", RatePerMinute: 55}}},
		{PlanetID: 2, Mines: mine, Power: &PowerPlan{FuelItemID: 1803}, Ports: []Port{{ItemID: 1803, Kind: "import", RatePerMinute: 3}}},
		{PlanetID: 3, Plan: quant.Result{MachineCount: 10}},
		{PlanetID: 4, Mines: mine, Ports: []Port{{ItemID: 1006, Kind: "storage", StorageItems: 20}}},
		{PlanetID: 5, Mines: mine, Ports: []Port{{ItemID: 1006, Kind: "export", RatePerMinute: 56}}},
		{PlanetID: 6, Mines: mine, Photons: &PhotonPlan{}},
	}}
	req := Request{Mining: MiningSettings{FacilityID: 2316, SpeedMultiplier: 1.5, FacilityMultiplier: 1}, Energy: EnergySettings{Overrides: []EnergyOverride{{PlanetID: 2}}}}
	if connected := sourceConsolidationConnectedDrops(req, world, book); len(connected) != 0 {
		t.Fatalf("尚未架设带口的矿不能进入已有带余量候选：%v", connected)
	}
	got := sourceConsolidationCandidates(req, world, book)
	if len(got) != 1 || got[0].PlanetID != 1 || got[0].ConnectedRatio != 0 || got[0].PotentialRatio < 1 {
		t.Fatalf("已知未开发矿应进入试排并保护其他工地职责：%+v", got)
	}
}

func TestSourceConsolidationCannotDropItsOwnReplacement(t *testing.T) {
	world := World{Planets: []Planet{{ID: 1, Buildable: true}, {ID: 2, Buildable: true}, {ID: 3, Buildable: true}}}
	book := Result{Verified: true, CenterPlanetID: 3, Planets: []PlanetPlan{
		{PlanetID: 1, Mines: []Mine{{ItemID: 1006, RatePerMinute: 60}}},
		{PlanetID: 2, Mines: []Mine{{ItemID: 1001, RatePerMinute: 100}}},
		{PlanetID: 3, Mines: []Mine{{ItemID: 1001, RatePerMinute: 100, ConnectedCapacityPerMinute: 250}}},
	}, Actuals: map[int64]PlanetActual{2: {ConnectedMining: map[int]float64{1006: 100}}}}
	if got := sourceConsolidationConnectedDrops(Request{}, world, book); !slices.Equal(got, []int64{1}) {
		t.Fatalf("已接矿源池也必须累计承接需求：%v", got)
	}
	if got := sourceConsolidationDrops(Request{}, world, book); !slices.Equal(got, []int64{1}) {
		t.Fatalf("第二次撤站不能移走第一站的唯一煤源：%v", got)
	}
	book.Verified = false
	if got := sourceConsolidationDrops(Request{}, world, book); len(got) != 0 {
		t.Fatalf("未验结果不是撤站基线：%v", got)
	}
}
