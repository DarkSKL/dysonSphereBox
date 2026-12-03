package planet

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

func TestCCLocalStorageCursorMatchesRescan(t *testing.T) {
	ctx := t.Context()
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	capacity, _ := transport.StationItemCapacity(2104)
	seed := Request{
		PlanetID:  101,
		Objects:   []Object{stationObject(7, Position{}, 1101, 1, 0, false)},
		Obstacles: []Obstacle{{Position: Position{Longitude: .15}, Radius: 16}},
		minerals:  []Obstacle{{Position: Position{Longitude: .28}, Radius: 8}},
	}
	seedActual := industryplan.PlanetActual{Ports: []industryplan.Port{
		{Kind: "storage", ItemID: 1101, RatePerMinute: 60, StorageItems: capacity},
		{Kind: "storage", ItemID: 1102, RatePerMinute: 30, StorageItems: capacity},
	}}
	incoming := []industryplan.Port{
		{Kind: "import", ItemID: 1208, PeerPlanetID: 201, RatePerMinute: 25},
		{Kind: "delivery", ItemID: 1208, RatePerMinute: 25},
	}
	storage := []industryplan.Port{
		{Kind: "storage", ItemID: 1101, RatePerMinute: 60, StorageItems: 3 * capacity},
		{Kind: "storage", ItemID: 1102, RatePerMinute: 30, StorageItems: 4 * capacity},
	}

	want, wantActual := seed, seedActual
	want.Objects = slices.Clone(seed.Objects)
	wantActual.Ports = slices.Clone(seedActual.Ports)
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: seed.PlanetID, Ports: incoming}}
	if err := appendReceiving(ctx, &want, input, &wantActual, catalog); err != nil {
		t.Fatal(err)
	}
	for i, port := range storage {
		for j := 0; j < i+2; j++ {
			// 原补仓路径每座塔从首行重建地图和扫描顺序。
			at, ok := want.standaloneSite(append(extendOccupancy(want, catalog), want.minerals...), catalog)
			if !ok {
				t.Fatalf("原路径缺少第 %d/%d 个补仓塔位", i, j)
			}
			want.Objects = append(want.Objects, stationObject(nextObjectIndex(want.Objects), at, port.ItemID, 2, 0, false))
		}
		addActualPort(&wantActual, port)
	}
	got, gotActual := seed, seedActual
	got.Objects = slices.Clone(seed.Objects)
	gotActual.Ports = slices.Clone(seedActual.Ports)
	input.Plan.Ports = append(slices.Clone(incoming), storage...)
	if err := appendReceiving(ctx, &got, input, &gotActual, catalog); err != nil {
		t.Fatal(err)
	}
	if len(got.Objects) != 7 || !reflect.DeepEqual(got.Objects, want.Objects) {
		t.Fatalf("进口后补仓的坐标、顺序、编号或塔参数不同：得到 %d 塔，需要 %d 塔", len(got.Objects), len(want.Objects))
	}
	if !reflect.DeepEqual(gotActual.Ports, wantActual.Ports) {
		t.Fatalf("补仓端口不同：得到 %+v，需要 %+v", gotActual.Ports, wantActual.Ports)
	}
}

func TestCCLocalStorageCursorExhaustion(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	req := Request{PlanetID: 101, groundPad: func(Position) bool { return false }}
	have := industryplan.Port{Kind: "storage", ItemID: 1101, RatePerMinute: 60, StorageItems: 10}
	want := have
	want.StorageItems++
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: req.PlanetID, Ports: []industryplan.Port{want}}}
	actual := industryplan.PlanetActual{Ports: []industryplan.Port{have}}
	if _, ok := req.standaloneSite(nil, catalog); ok {
		t.Fatal("原补仓路径意外找到塔位")
	}
	err = appendReceiving(t.Context(), &req, input, &actual, catalog)
	var site *Error
	if !errors.As(err, &site) || site.Code != "PLANET_STORAGE_SITE" || len(req.Objects) != 0 || actual.Ports[0] != have {
		t.Fatalf("没有塔位时应保持原错误和已交付数据：%v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := appendReceiving(ctx, &req, input, &actual, catalog); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后仍试图补仓：%v", err)
	}
}
