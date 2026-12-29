package build

// 文件职责：核对压缩坐标边界、精确回退和分页后备缓存；边界：静态缓存不表示路径可通。

import (
	"math"
	"testing"
)

// TestFractionalEdgesExact 验证半格内的正负坐标无碰撞，非半格浮点值走独立键。
func TestFractionalEdgesExact(t *testing.T) {
	var edges denseFractionalEdges
	points := []vector{{}, {x: -1024, y: -1024, z: -64}, {x: 1023.5, y: 1023.5, z: 63.5}, {x: -.5}, {x: .5}, {y: .5}, {z: .5}, {x: math.Nextafter(.5, 1)}, {y: 1024}, {z: 64}}
	for i, p := range points {
		pair := [2]vector{p, {x: 1}}
		key, half, _, exists := edges.lookup(pair)
		if exists || half != (i < 7) {
			t.Fatalf("边 %v 重复或落入错误的精度表", pair)
		}
		edges.store(pair, key, half, i%2 == 0)
	}
	for i, p := range points {
		if _, _, clear, exists := edges.lookup([2]vector{p, {x: 1}}); !exists || clear != (i%2 == 0) {
			t.Fatalf("坐标 %v 的静态结论错误", p)
		}
	}
}

// TestBeltSpanFallback 验证按需分配及达到页数上限时已有缓存仍可使用。
func TestBeltSpanFallback(t *testing.T) {
	cache := denseBeltSpanCache{pages: make([]*denseBeltSpanPage, 2)}
	first := cache.beltSpanEntry(0, 1, 2)
	first.token = 33
	if cache.recent != nil {
		t.Fatal("未超额时分配了后备缓存")
	}
	cache.allocated = denseBeltSpanMaxPages
	second := cache.beltSpanEntry(denseBeltSpanPageCells, 1, 4)
	second.token = 45
	if cache.recent == nil || cache.beltSpanEntry(0, 1, 2).token != 33 || cache.beltSpanEntry(denseBeltSpanPageCells, 1, 4).token != 45 {
		t.Fatal("分页与后备缓存的版本混用")
	}
}
