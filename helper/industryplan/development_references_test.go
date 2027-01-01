package industryplan

import (
	"context"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestDevelopmentCannotInventWarehouseWhenOriginalWasDormant(t *testing.T) {
	off := false
	req := Request{CenterPlanetID: 101, StoragePlanetID: 102, EnableMining: &off,
		Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1114, RatePerMinute: 60}, {ItemID: 1120, RatePerMinute: 10}},
			Settings: quant.Settings{MineralizeList: map[string]bool{"原油": true}}},
	}
	req, profile, err := normalize(req)
	if err != nil {
		t.Fatal(err)
	}
	base, err := quant.Solve(t.Context(), req.Quant)
	if err != nil {
		t.Fatal(err)
	}
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{1000}},
		{ID: 103, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{2000}},
	}}
	prior := Result{Verified: true, CenterPlanetID: 101, Planets: []PlanetPlan{{PlanetID: 101}, {PlanetID: 103}}}
	seed := developmentSeed{request: req, base: base, profile: profile, planets: map[int64]Planet{101: world.Planets[0], 102: world.Planets[1], 103: world.Planets[2]}}
	validate := func(_ context.Context, p PlanetPlan) (PlanetActual, error) {
		return PlanetActual{Ports: p.Ports, Power: p.Power}, nil
	}
	run := func(s developmentSeed) Result {
		return s.tryWorksites(t.Context(), world, prior, []int64{103}, assignment{center: 101}, validate, func(Progress) {})
	}
	auto := seed
	auto.request.StoragePlanetID = 0
	if got := run(auto); !got.Verified || len(got.Planets) != 1 {
		t.Fatalf("对照必须在唯一在用星完成有余料的自动仓储：%+v", got)
	}
	if got := run(seed); got.Verified {
		t.Fatal("未施工的显式仓储星不能被换成自动新仓")
	}
}

func TestSinglePlanetStorageChecksActualContractRoles(t *testing.T) {
	req := Request{StoragePlanetID: 102}
	book := Result{Verified: true, Status: "ready", Planets: []PlanetPlan{{PlanetID: 101, Ports: []Port{{ItemID: 1101, Kind: "delivery", RatePerMinute: 30}}}}}
	if !singlePlanetDelivery(req, book, 101) {
		t.Fatal("不用仓库的普通单星底档仍可交付")
	}
	book.Planets[0].Ports = append(book.Planets[0].Ports, Port{ItemID: 1120, Kind: "storage", RatePerMinute: 5, StorageItems: 300})
	if singlePlanetDelivery(req, book, 101) {
		t.Fatal("摘要为零不能掩盖实际新余料仓位偏离指定星")
	}
}

func TestDevelopmentRejectsMissingFixedChargingSite(t *testing.T) {
	req := Request{CenterPlanetID: 101, EnablePower: true, Energy: EnergySettings{Overrides: []EnergyOverride{
		{PlanetID: 101, Choice: EnergyChoice{Mode: "fixed", FacilityID: 2209, ChargePlanetID: 102}},
	}}, Quant: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 30}}}}
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{{ItemID: 1001, Kind: "solid", Count: 30}}},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{1000}},
		{ID: 103, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{2000}},
	}}
	req, profile, err := normalize(req)
	if err != nil {
		t.Fatal(err)
	}
	base, err := quant.Solve(t.Context(), req.Quant)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟缩域候选遗漏在用固定电源的充电端，必须在实体派发前退回上一本。
	prior := Result{Verified: true, CenterPlanetID: 101, Planets: []PlanetPlan{{PlanetID: 101}, {PlanetID: 103}}}
	seed := developmentSeed{request: req, base: base, profile: profile, planets: map[int64]Planet{101: world.Planets[0], 102: world.Planets[1], 103: world.Planets[2]}}
	got := seed.tryWorksites(t.Context(), world, prior, []int64{103}, assignment{center: 101}, func(context.Context, PlanetPlan) (PlanetActual, error) {
		t.Fatal("缺少固定的充电端不能进入实体施工")
		return PlanetActual{}, nil
	}, func(Progress) {})
	if got.Verified {
		t.Fatal("不能把指定充电端移出后改成自动供电")
	}
}
