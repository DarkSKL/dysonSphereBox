package placement

// 文件职责：逐个原型核对预计算的包围半径与原始碰撞盒。使用：空间索引回归。边界：错配物品不使用同模型的数据。

import (
	"math"
	"testing"
)

// TestCatalogColliderRadii 逐位比较与原三维和水平距离的计算结果，覆盖目录的全部物品/模型组合。
func TestCatalogColliderRadii(t *testing.T) {
	catalog, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for model, row := range catalog.models {
		for _, item := range row.Items {
			var space, ground float64
			boxes, _ := catalog.Shapes(int16(item), int16(model))
			for _, box := range boxes {
				p, e := box.Position, box.Extents
				mag := func(v [3]float32) float64 {
					return math.Sqrt(float64(v[0])*float64(v[0]) + float64(v[1])*float64(v[1]) + float64(v[2])*float64(v[2]))
				}
				space = max(space, mag(p)+mag(e))
				ground = max(ground, math.Hypot(float64(p[0]), float64(p[2]))+math.Hypot(float64(e[0]), float64(e[2])))
			}
			s, g := catalog.ColliderRadii(int16(item), int16(model))
			if math.Float64bits(s) != math.Float64bits(space) || math.Float64bits(g) != math.Float64bits(ground) {
				t.Fatalf("物品 %d 模型 %d 半径发生变化", item, model)
			}
		}
		if s, g := catalog.ColliderRadii(-1, int16(model)); s != 0 || g != 0 {
			t.Fatal("错配物品仍返回半径", model)
		}
	}
}
