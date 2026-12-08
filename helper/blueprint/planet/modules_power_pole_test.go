package planet

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
)

// TestRepairProjectedStoragePole 核对真实碰撞对、供电条件与物料连接边界。
func TestRepairProjectedStoragePole(t *testing.T) {
	ctx := t.Context()
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	lat, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	pole := Position{Latitude: float64(70 * lat)}
	lon, _ := geometry.PasteLongitudeStep32(geometry.Radians(pole.Latitude), geometry.Vanilla200)
	box := pole
	box.Longitude += 1.467 * float64(lon)
	box.Latitude += .5 * float64(lat)
	makeObject := func(index int32, item, model int16, at Position) Object {
		return Object{First: at, Second: at, Module: "直连制造模块 32", Building: blueprint.Building{Index: index, ItemID: item, ModelIndex: model, InputObjIdx: -1, OutputObjIdx: -1}}
	}
	local := Request{PlanetID: 6005, Objects: []Object{makeObject(11, 2101, 51, box), makeObject(17, 2201, 44, pole)}}
	before := slices.Clone(local.Objects)
	var hit buildcore.PlanetStaticConflict
	if _, err := buildPlanet(buildcore.WithPlanetStaticConflict(ctx, &hit), local, false); err == nil || !hit.Found {
		t.Fatalf("真实终检没有报告试件中的撞对：%+v / %v", hit, err)
	}
	empty := newObstacleIndex(nil)
	if repaired := repairProjectedStoragePole(ctx, local, local, hit, empty, catalog, false); repaired != nil {
		t.Fatal("没有完整电网检查的合同不应移动电杆")
	}
	req := local
	req.projectedPoleRepair = true
	repaired := repairProjectedStoragePole(ctx, req, local, hit, empty, catalog, false)
	if len(repaired) != 2 || !reflect.DeepEqual(repaired[0], before[0]) || !reflect.DeepEqual(repaired[1].Building, before[1].Building) || repaired[1].First == pole || !reflect.DeepEqual(local.Objects, before) {
		t.Fatalf("修复必须仅移动副本中的电杆：%+v", repaired)
	}
	power := industryplan.PlanetPlan{Power: &industryplan.PowerPlan{ExternalGridMW: 40}}
	_, originalErr := Build(ctx, req)
	for i := 0; i < 2; i++ {
		_, rejected, err := buildProductionGeometry(ctx, req, power, catalog)
		var collision *storagePolePlacementFailure
		if err == nil || originalErr == nil || err.Error() != originalErr.Error() || !reflect.DeepEqual(rejected.Objects, before) ||
			!errors.As(err, &collision) || collision.module != before[1].Module || collision.at != pole || !shouldRetryManufacturingPlacement(err) {
			t.Fatal("无法接电时应原样保留几何诊断和输入，重复尝试不能改动原图")
		}
	}
	req.externalGrid = true
	out, fixed, err := buildProductionGeometry(ctx, req, power, catalog)
	if err != nil || out.Blueprint == "" || fixed.Objects[1].First == pole || !reflect.DeepEqual(fixed.Objects[0], before[0]) {
		t.Fatalf("终检后的移杆必须联网并正常重编：%+v", err)
	}
	again, unchanged, err := buildProductionGeometry(ctx, fixed, power, catalog)
	if err != nil || again.Blueprint != out.Blueprint || !reflect.DeepEqual(unchanged.Objects, fixed.Objects) {
		t.Fatal("已消除碰撞的整星重复终检不应再次移动或新增杆")
	}
	local.Objects[0].Building.OutputObjIdx = 17
	if repaired := repairProjectedStoragePole(ctx, req, local, hit, empty, catalog, false); repaired != nil {
		t.Fatal("被其他建筑连接的电杆不应移动")
	}
}

// TestStoragePoleRelocationSkipsOnlyFailedModulePose 验证偏好和证书都不能强制复用已碰撞的位置，其他工区仍能走原路径。
func TestStoragePoleRelocationSkipsOnlyFailedModulePose(t *testing.T) {
	ctx := t.Context()
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	segments, _ := geometry.LongitudeSegmentsAtGrid(30, geometry.Vanilla200)
	at := Position{Latitude: float64(30 * step)}
	const failed = "直连制造模块 32"
	doc := blueprint.Document{Areas: []blueprint.Area{{Index: 0, ParentIndex: -1, AreaSegments: int16(segments)}},
		Buildings: []blueprint.Building{{ItemID: 2201, ModelIndex: 44, InputObjIdx: -1, OutputObjIdx: -1}}}
	projected, err := ProjectDocument(ctx, doc, at, failed)
	if err != nil || len(projected) != 1 {
		t.Fatalf("测试工区缺少实际杆体：%v", err)
	}
	position := projected[0].First
	req := Request{PlanetID: 1103, avoidFinalPole: &storagePolePlacementFailure{module: failed, at: position}}
	for _, module := range []string{failed, "直连制造模块 31"} {
		for _, cursor := range []moduleSiteCursor{{preferred: &at}, {placedAt: at, certified: true, outOfOrder: true}} {
			got, err := placeManufacturingTemplate(ctx, req, doc, 30, build.DensityLatitudeOption{Value: "equator"}, module, &cursor, newObstacleIndex(nil), catalog)
			if err != nil || len(got) != 1 || (got[0].First == position) != (module != failed) {
				t.Fatalf("工区 %q 原证书选择错误：%+v / %v", module, got, err)
			}
		}
	}
}

// TestRepairProjectedStoragePoleNoSiteCertificate 防止把已移动电杆的模板落点当成未改动模板的证明。
func TestRepairProjectedStoragePoleNoSiteCertificate(t *testing.T) {
	ctx := t.Context()
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	segments, _ := geometry.LongitudeSegmentsAtGrid(70, geometry.Vanilla200)
	preferred := Position{Latitude: float64(70 * step)}
	doc := blueprint.Document{
		Areas: []blueprint.Area{{Index: 0, ParentIndex: -1, AreaSegments: int16(segments)}},
		Buildings: []blueprint.Building{
			{ItemID: 2201, ModelIndex: 44, InputObjIdx: -1, OutputObjIdx: -1},
			{Index: 1, ItemID: 2101, ModelIndex: 51, InputObjIdx: -1, OutputObjIdx: -1, LocalOffset: blueprint.Point{X: 1.467, Y: .5}, LocalOffset2: blueprint.Point{X: 1.467, Y: .5}},
		},
	}
	var cache offAnchorProofs
	cursor := &moduleSiteCursor{preferred: &preferred, offAnchor: offAnchorScope{&cache, "固定档", 2}}
	req := Request{PlanetID: 6005, projectedPoleRepair: true}
	got, err := placeManufacturingTemplate(ctx, req, doc, 0, build.DensityLatitudeOption{Value: "equator"}, "测试工区", cursor, newObstacleIndex(nil), catalog)
	if err != nil || len(got) != 2 || !cursor.shiftedPole || cursor.placedAt != preferred || len(cache.keys) != 0 {
		t.Fatalf("原位置应以移杆通过，但不能写原模板凭证：移动=%v 凭证=%d 错误=%v", cursor.shiftedPole, len(cache.keys), err)
	}
}
