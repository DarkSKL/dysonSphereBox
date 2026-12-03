package build

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

func TestDEAreaFrameIDs(t *testing.T) {
	const maxArea = math.MaxInt8
	if len(surfaceAreaFrameIDs) != maxArea+1 {
		t.Fatalf("正建筑区编号的数量为 %d", len(surfaceAreaFrameIDs))
	}
	encoding := &surfaceEncoding{
		plan:  &SurfacePlan{GridSegment: 200},
		areas: make([]blueprint.Area, maxArea+1),
	}
	var records []blueprint.Building
	for area := range surfaceAreaFrameIDs {
		if got, want := surfaceAreaFrameIDs[area], fmt.Sprintf("area/%d", area); got != want {
			t.Fatalf("区域 %d 框架名 %q，期望 %q", area, got, want)
		}
		encoding.areas[area].Index = int8(area)
		records = append(records, blueprint.Building{
			AreaIndex:    int8(area),
			LocalOffset:  blueprint.Point{X: 0.5, Y: 1},
			LocalOffset2: blueprint.Point{X: -0.5, Z: 1},
		})
	}
	for _, secondary := range []bool{false, true} {
		positions, err := encoding.surfaceWorldPositionsFor(records, secondary)
		if err != nil || len(positions) != len(records) {
			t.Fatalf("投影失败（第二端=%t）：%d，%v", secondary, len(positions), err)
		}
		for i, point := range positions {
			want := positions[0]
			if math.Float64bits(point.x) != math.Float64bits(want.x) ||
				math.Float64bits(point.y) != math.Float64bits(want.y) ||
				math.Float64bits(point.z) != math.Float64bits(want.z) {
				t.Fatalf("区域 %d 同原点投影不同：%v，%v", i, point, want)
			}
		}
	}
}

func TestDEAreaValidationOrder(t *testing.T) {
	encoding := &surfaceEncoding{
		plan:  &SurfacePlan{GridSegment: 200},
		areas: []blueprint.Area{{ParentIndex: -1}, {Index: 1, ParentIndex: 0}},
	}
	const invalidArea = "建筑区域索引无效"
	for index := math.MinInt8; index < 0; index++ {
		positions, err := encoding.surfaceWorldPositionsFor([]blueprint.Building{{AreaIndex: int8(index)}}, false)
		var issue *blueprint.Error
		if positions != nil || !errors.As(err, &issue) || issue.Code != "GEN_E_SURFACE" || issue.Message != invalidArea {
			t.Fatalf("负区域 %d 没有得到原区域错误：%v，%v", index, positions, err)
		}
	}
	badArea := blueprint.Building{AreaIndex: 2}
	badOffset := blueprint.Building{LocalOffset2: blueprint.Point{X: float32(math.NaN())}}
	check := func(records []blueprint.Building, message string) {
		t.Helper()
		positions, err := encoding.surfaceWorldPositionsFor(records, true)
		var issue *blueprint.Error
		if positions != nil || !errors.As(err, &issue) || issue.Code != "GEN_E_SURFACE" || issue.Message != message {
			t.Fatalf("区域错误顺序不符：%v，%v，预期 %s", positions, err, message)
		}
	}
	_, offsetErr := encoding.surfaceWorldPositionsFor([]blueprint.Building{badOffset}, true)
	var issue *blueprint.Error
	if !errors.As(offsetErr, &issue) || issue.Message == invalidArea {
		t.Fatalf("未得到独立的坐标错误：%v", offsetErr)
	}
	check([]blueprint.Building{badOffset, badArea}, issue.Message)
	check([]blueprint.Building{badArea, badOffset}, invalidArea)
	encoding.areas[1].ParentIndex = 1
	check([]blueprint.Building{badArea, badOffset}, "区域父链未朝主区域收敛")
}
