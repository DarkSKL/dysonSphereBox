package build

// 文件职责：对照逐点回溯父链的球面投影，验证解析复用。
// 使用：覆盖正负纬度、双端点、父链错误、切平面及重复初始化；边界：不依赖成品图或外部环境。

import (
	"math"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint"
	geo "DysonSphereBox/helper/blueprint/build/geometry"
)

// pastePointReference 职责：由叶向根逐个重建起点后直接计算世界位置；使用：有效样例的独立对照；边界：不使用被测解析框架。
func pastePointReference(t *testing.T, e *surfaceEncoding, area int8, x blueprint.Point) vector {
	t.Helper()
	step, err := geo.LatitudeStep32(geo.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	latitude, longitude := float32(e.plan.AnchorLatitudeGrid)*float32(step), float32(0)
	east := func(lat float32) float32 {
		v, err := geo.PasteLongitudeStep32(geo.Radians(lat), geo.Vanilla200)
		if err != nil {
			t.Fatal(err)
		}
		return float32(v)
	}
	var path []blueprint.Area
	for int(area) != e.plan.PrimaryAreaIndex {
		a := e.areas[area]
		path = append(path, a)
		area = a.ParentIndex
	}
	for i := len(path) - 1; i >= 0; i-- {
		a := path[i]
		longitude += float32(a.TropicAnchor) * east(latitude)
		latitude += float32(a.AnchorLocalOffsetY) * float32(step)
		longitude -= float32(a.AnchorLocalOffsetX) * east(latitude)
	}
	longitude += x.X * east(latitude)
	latitude += x.Y * float32(step)
	w, err := geo.SurfaceToWorld32(geo.SurfacePosition{Frame: geo.PlanetWorldFrame(), Longitude: geo.Radians(longitude), Latitude: geo.Radians(latitude), Height: geo.HeightLayers(x.Z)})
	if err != nil {
		t.Fatal(err)
	}
	return vector{float64(w.X), float64(w.Y), float64(w.Z)}
}

// TestPasteProjectionBothEnds 职责：逐实体逐端点复核区域投影的运算次序；使用：单区及双向多级父链；边界：浮点结果要求完全相等。
func TestPasteProjectionBothEnds(t *testing.T) {
	for _, n := range []int{1, 3, 5} {
		root := min(1, n-1)
		e := &surfaceEncoding{areas: make([]blueprint.Area, n), plan: &SurfacePlan{GridSegment: 200, PrimaryAreaIndex: root}}
		for i := range e.areas {
			parent, dy := i-1, 17
			if i < root {
				parent, dy = i+1, -29
			}
			e.areas[i] = blueprint.Area{ParentIndex: int8(parent), TropicAnchor: int16(i*3 + 5), AnchorLocalOffsetX: int16(i + 2), AnchorLocalOffsetY: int16(dy)}
		}
		records := make([]blueprint.Building, n*17)
		for i := range records {
			a := float32(i) * .125
			records[i] = blueprint.Building{AreaIndex: int8(n - 1 - i%n), LocalOffset: blueprint.Point{X: a, Y: -a, Z: .25}, LocalOffset2: blueprint.Point{X: a + 3, Y: a, Z: 1}}
		}
		for _, anchor := range []int{-95, 0, 83} {
			e.plan.AnchorLatitudeGrid = anchor
			var reused *pasteProjection
			for _, secondary := range []bool{true, false} {
				positions, err := e.surfaceWorldPositionsFor(records, secondary)
				if err != nil {
					t.Fatal(err)
				}
				for i, r := range records {
					x := r.LocalOffset
					if secondary {
						x = r.LocalOffset2
					}
					want := pastePointReference(t, e, r.AreaIndex, x)
					got, err := fixedPastePoint(&reused, e, r.AreaIndex, x)
					if err != nil || got != want || positions[i] != want {
						t.Fatalf("区域%d 锚点%d 建筑%d 端点%t：%v / %v，期望%v，%v", n, anchor, i, secondary, got, positions[i], want, err)
					}
				}
			}
		}
	}
}

// TestPasteProjectionResetAndErrors 职责：确认不跨落点沿用框架，且无效父链先于实体检查；使用：同一暂存重置；边界：失败不发布半成品。
func TestPasteProjectionResetAndErrors(t *testing.T) {
	var scope pasteProjection
	storage := make([]pasteAreaFrame, 1)
	e := &surfaceEncoding{planar: true}
	if err := scope.init(e, storage); err != nil {
		t.Fatal(err)
	}
	if _, err := scope.at(1, blueprint.Point{}); err == nil {
		t.Fatal("切平面接受了多区域")
	}
	if _, err := scope.at(0, blueprint.Point{}); err != nil {
		t.Fatal(err)
	}
	e = &surfaceEncoding{plan: &SurfacePlan{GridSegment: 200}, areas: []blueprint.Area{{}}}
	for _, anchor := range []int{75, -72} {
		e.plan.AnchorLatitudeGrid = anchor
		if err := scope.init(e, storage); err != nil {
			t.Fatal(err)
		}
		got, err := scope.at(0, blueprint.Point{})
		if err != nil || got != pastePointReference(t, e, 0, blueprint.Point{}) {
			t.Fatal("重置后仍使用过期的坐标框架", got, err)
		}
	}
	if _, err := scope.at(0, blueprint.Point{X: float32(math.NaN())}); err == nil {
		t.Fatal("无效浮点未被拒绝")
	}
	for _, a := range []int8{-1, 1} {
		if _, err := scope.at(a, blueprint.Point{}); err == nil {
			t.Fatal("非法区域未被拒绝", a)
		}
	}
	var held *pasteProjection
	e.areas = append(e.areas, blueprint.Area{ParentIndex: 1})
	if _, err := fixedPastePoint(&held, e, -1, blueprint.Point{}); err == nil || !strings.Contains(err.Error(), "父链") || held != nil {
		t.Fatal("错误次序或失败发布", err)
	}
	e.plan.GridSegment = 199
	if _, err := e.surfaceWorldPositionsFor(nil, false); err == nil || !strings.Contains(err.Error(), "200") {
		t.Fatal("不支持的网格未被先拒绝", err)
	}
}
