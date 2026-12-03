package build

import (
	"context"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestDensePackingBucketKeepsCollisionRules 职责：核对同桶分类查询的精确判定；边界：覆盖原先互略类别、未知类别和增量登记。
func TestDensePackingBucketKeepsCollisionRules(t *testing.T) {
	box := placement.Box{
		Center:   placement.Vector{-4, 0, 0},
		Axes:     [3]placement.Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}},
		HalfSize: placement.Vector{.8, .8, .8},
	}
	belt := beltPackingShape(placement.Vector{-4.5, 0, 0}, placement.Vector{-3.5, 0, 0})
	var packing packingIndex
	packing.dense = true
	fits := func(shape packingShape) bool {
		return packing.fits(t.Context(), packingContour{shapes: []packingShape{shape}}, 0, 0)
	}
	packing.addShape(belt)
	if !fits(belt) {
		t.Fatal("密铺带段沿用跨单元互略规则")
	}
	if fits(boxPackingShape("storage-roof", box)) {
		t.Fatal("储物设施顶面漏掉带段")
	}
	packing.addShape(boxPackingShape("port", box))
	if fits(belt) {
		t.Fatal("增量索引漏掉跨负坐标桶边界的端口")
	}
	if fits(boxPackingShape("unknown-test", box)) {
		t.Fatal("未知查询没有保留保守全类别规则")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if packing.fits(ctx, packingContour{shapes: []packingShape{belt}}, 10, 10) {
		t.Fatal("取消后的候选通过了空间检查")
	}
}
