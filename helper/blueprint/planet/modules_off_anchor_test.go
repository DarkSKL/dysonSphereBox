package planet

// 职责：对照存档同锚点的静态凭证与完整 Build，确保新占地仍严格核验。

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/geometry"
)

// TestOffAnchorProofRechecksPlacement 验证首次完整检查、重复检查、连接身份、地形和取消。
func TestOffAnchorProofRechecksPlacement(t *testing.T) {
	ctx := t.Context()
	const row = 30
	step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	segments, _ := geometry.LongitudeSegmentsAtGrid(row, geometry.Vanilla200)
	doc := blueprint.Document{Areas: []blueprint.Area{{Index: 0, ParentIndex: -1, AreaSegments: int16(segments)}},
		Buildings: []blueprint.Building{{ItemID: 2201, ModelIndex: 44, InputObjIdx: -1, OutputObjIdx: -1}}}
	at := Position{Latitude: float64(float32(row) * float32(step))}
	projected, err := ProjectDocument(ctx, doc, at, "验证工区")
	if err != nil {
		t.Fatal(err)
	}
	longitudeStep, _ := geometry.PasteLongitudeStep32(geometry.Radians(at.Latitude), geometry.Vanilla200)
	left := at
	left.Longitude -= 5 * float64(longitudeStep)
	priorColumn, err := ProjectDocument(ctx, doc, left, "验证工区")
	if err != nil {
		t.Fatal(err)
	}
	fastColumn, err := projectModuleAtLongitude(ctx, doc, at, longitudeStep, "验证工区", priorColumn)
	if err != nil || !reflect.DeepEqual(fastColumn, projected) {
		t.Fatalf("同纬快移与独立投影无法共享静态凭证：%v", err)
	}
	req := Request{PlanetID: 101, Objects: projected, groundPad: func(Position) bool { return true }}
	var cache offAnchorProofs
	scope := offAnchorScope{&cache, "同档快照", 45}
	if err := scope.verify(ctx, req, doc, at); err != nil || len(cache.keys) != 1 || cache.hits.Load() != 0 {
		t.Fatalf("首次完整验证失败：%v", err)
	}
	if err := scope.verify(ctx, req, doc, at); err != nil || cache.hits.Load() != 1 {
		t.Fatalf("同一个绝对锚点没有试用已有凭证：%v", err)
	}
	blocked := req
	blocked.Obstacles = []Obstacle{{Position: at, Radius: 1}}
	_, native := Build(ctx, blocked)
	cached := scope.verify(ctx, blocked, doc, at)
	if native == nil || cached == nil || cached.Error() != native.Error() {
		t.Fatalf("占地重新核验与完整原生检查不同：%v / %v", cached, native)
	}
	dry := req
	dry.groundPad = func(Position) bool { return false }
	_, native = Build(ctx, dry)
	cached = scope.verify(ctx, dry, doc, at)
	if native == nil || cached == nil || cached.Error() != native.Error() {
		t.Fatalf("地形重新核验与完整原生检查不同：%v / %v", cached, native)
	}
	invalid := doc
	invalid.Buildings = slices.Clone(invalid.Buildings)
	invalid.Buildings[0].OutputObjIdx = 99
	broken := req
	broken.Objects, err = ProjectDocument(ctx, invalid, at, "改动连接")
	if err != nil {
		t.Fatal(err)
	}
	if err := scope.verify(ctx, broken, invalid, at); err == nil || cache.hits.Load() != 3 {
		t.Fatal("改动连接的模板误用了旧原版凭证")
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := scope.verify(ctx, req, doc, at); !errors.Is(err, context.Canceled) || cache.hits.Load() != 3 {
		t.Fatal("取消时不应结果通过或增加命中")
	}
}
