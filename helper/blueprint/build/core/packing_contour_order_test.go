package build

// 文件职责：核对密铺轮廓分组与原比较排序的完整序列。
// 使用：同时覆盖重复分类、未知种类和大轮廓；边界：测试不更改碰撞定义。

import (
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

// TestDenseContourOrderMatchesStable 职责：以固定种子验证稳定排列；使用：每项含原始位置以检查同类顺序；边界：不假定初始轮廓已经分组。
func TestDenseContourOrderMatchesStable(t *testing.T) {
	classes := []string{"static", "inserter", "port", "dense-node", "power", "belt", "splitter-selection", "dense-monitor-arm", ""}
	weights := map[string]int{"static": -4, "inserter": -3, "port": -2, "dense-node": -1}
	rng := rand.New(rand.NewSource(102))
	for n := 0; n <= 256; n++ {
		size := n
		if n == 256 {
			size = 4096
		}
		a, b := make([]packingShape, size), make([]packingShape, size)
		for i := range a {
			a[i].kind = classes[rng.Intn(len(classes))]
			a[i].low[0] = float64(i)
		}
		copy(b, a)
		sort.SliceStable(a, func(i, j int) bool { return weights[a[i].kind] < weights[a[j].kind] })
		orderDenseContour(b)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("数量 %d 顺序不同", size)
		}
		orderDenseContour(b)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("数量 %d 重排不稳定", size)
		}
	}
}
