package build

// 文件职责：证明连续纬度复验没有串用坐标或占位，并以分模型的独立索引对照重叠检查。
// 使用：校验混合运输档位、重复测量、稀疏编号及取消。边界：不用耗时作为正确性断言。

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestRangeProjectionIsolation 职责：对照每次全新投影的双端位置。使用：在不同锚点间反复切换。边界：恢复快照后不得保留缓冲引用。
func TestRangeProjectionIsolation(t *testing.T) {
	e := &surfaceEncoding{areas: []blueprint.Area{{ParentIndex: -1, AreaSegments: 200}}, plan: &SurfacePlan{GridSegment: 200}}
	records := make([]blueprint.Building, 150)
	for i := range records {
		point := blueprint.Point{X: float32(i%10) + .25, Y: float32(i / 10), Z: float32(i % 4)}
		records[i] = blueprint.Building{Index: int32(2 * i), ItemID: 2001, ModelIndex: 35, LocalOffset: point, LocalOffset2: point, InputObjIdx: -1, OutputObjIdx: -1}
		if i%8 == 0 {
			records[i].LocalOffset2.X += .5
		}
	}
	var storage surfaceRangeBuffers
	for _, anchor := range []int{-123, 54, 0, 51, -98, 54} {
		e.plan.AnchorLatitudeGrid = anchor
		first, err := e.surfaceWorldPositionsFor(records, false)
		if err != nil {
			t.Fatal(err)
		}
		second, err := e.surfaceWorldPositionsFor(records, true)
		if err != nil {
			t.Fatal(err)
		}
		restore, err := e.beginRangePositions(records, &storage)
		if err != nil {
			t.Fatal(err)
		}
		a, err := e.surfaceWorldPositions(records)
		if err != nil || !slices.Equal(a, first) {
			t.Fatalf("纬格 %d 的首端不符 %v", anchor, err)
		}
		b, err := e.surfaceSecondPositions(records)
		if err != nil || !slices.Equal(b, second) {
			t.Fatalf("纬格 %d 的尾端不符 %v", anchor, err)
		}
		inner, err := e.beginPositionSnapshot(records)
		if err != nil {
			t.Fatal(err)
		}
		inner()
		if e.rangeBuffers(records) != &storage || e.rangeBuffers(slices.Clone(records)) != nil {
			t.Fatal("缓冲泄漏到其他记录或嵌套读取清除了外层")
		}
		if err := e.validateDenseBeltNodes(t.Context(), records); err != nil {
			t.Fatal(err)
		}
		restore()
		if e.positionSnapshot != nil || e.rangeBuffers(records) != nil {
			t.Fatal("测量结束后未清空锚点")
		}
	}
}

// TestDenseNodeTableMatchesIndependentIndex 职责：与按完整位置键和模型分组的映射逐项比对。使用：交替复用大小不同的索引。边界：包含同桶异型号、两通道以及被清空的历史记录。
func TestDenseNodeTableMatchesIndependentIndex(t *testing.T) {
	rng := rand.New(rand.NewPCG(998, 82))
	var got denseNodeTable
	for _, n := range []int{1, 9, 150, 4096, 2, 0, 19, 2048, 7} {
		got.reset(n)
		want := map[[2]uint64]int{}
		records := make([]blueprint.Building, n)
		for i := range records {
			model := rng.IntN(3) + 35
			records[i].ModelIndex = int16(model)
			for j := 0; j < 2; j++ {
				key := uint64(rng.IntN(19))<<42 | uint64(rng.IntN(5)) | uint64(j)<<63
				k := [2]uint64{key, uint64(model)}
				a, ok := got.replace(records, key, i)
				b, found := want[k]
				if a != b || ok != found {
					t.Fatalf("数目 %d 序号 %d 模型 %d，前次记录不符", n, i, model)
				}
				want[k] = i
			}
		}
	}
}

// TestMixedDenseBeltsDoNotMaskMerge 职责：异档带不得遮蔽同档重合。使用：以实际校验器验证三条重叠带的顺序。边界：取消仍需及时返回。
func TestMixedDenseBeltsDoNotMaskMerge(t *testing.T) {
	e := newPlanarRuleEncoding()
	records := []blueprint.Building{{Index: 1, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: -1}, {Index: 4, ItemID: 2002, ModelIndex: 36, InputObjIdx: -1, OutputObjIdx: -1}, {Index: 7, ItemID: 2002, ModelIndex: 36, InputObjIdx: -1, OutputObjIdx: -1}}
	if err := e.validateDenseBeltNodes(t.Context(), records[:2]); err != nil {
		t.Fatal(err)
	}
	var invalid *blueprint.Error
	if err := e.validateDenseBeltNodes(t.Context(), records); !errors.As(err, &invalid) || invalid.Code != "GEN_E_DENSITY_MERGE" {
		t.Fatalf("异型号遮蔽了后两条同级带的重合 %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := e.validateDenseBeltNodes(ctx, records); !errors.As(err, &invalid) || invalid.Code != "GEN_E_TIMEOUT" {
		t.Fatalf("取消未生效 %v", err)
	}
}
