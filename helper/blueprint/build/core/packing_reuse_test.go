package build

// 文件职责：核对压缩候选顺序、空间桶和分数端点的隔离。
// 使用：以逐项排序、原哈希桶和新索引相互对照。边界：不以运行时间作为通过条件。

import (
	"DysonSphereBox/helper/blueprint/build/placement"
	"slices"
	"testing"
)

// TestCompactContourBuckets 职责：逐桶对照登记顺序和移动检测。使用：普通、密铺和负坐标。边界：追加实体后须回退到当前哈希表。
func TestCompactContourBuckets(t *testing.T) {
	var edges compactEdgeScratch
	contours := make([]packingContour, 3)
	for j := range contours {
		for i := -11; i <= 11; i++ {
			a := placement.Vector{float64(i), .5, float64(j - 1)}
			b := a.Add(placement.Vector{.5, 0, 0})
			contours[j].shapes = append(contours[j].shapes, beltPackingShape(a, b))
		}
	}
	small := edges.edges(contours[:1], 2, 8)
	if len(small) != 2 {
		t.Fatal("重复边缘去重有误")
	}
	saved := slices.Clone(small)
	out := edges.edges(contours, 0, 8)
	if !slices.Equal(small, saved) || len(out) != 8 || !slices.IsSorted(out) || out[0] != (-11.-.23)/planarGridLength || out[7] != (11.5+.23)/planarGridLength {
		t.Fatal("边缘复用改变了前次结果或边界", saved, small, out)
	}
	for _, dense := range []bool{false, true} {
		a, b := &packingIndex{dense: dense}, &packingIndex{dense: dense}
		for _, c := range contours {
			a.register(c, 0, 0)
			b.register(c, 0, 0)
		}
		b.compactRegisteredCells()
		if b.compactCells == nil {
			t.Fatal("缺少紧凑桶")
		}
		for k, v := range a.cells {
			if !slices.Equal(v, b.compactCells.indices(k[0], k[1], k[2])) {
				t.Fatal("索引变化", k)
			}
		}
		for x := -20; x <= 20; x++ {
			for y := -12; y <= 12; y++ {
				dx, dy := float64(x)/4, float64(y)/4
				if a.fits(t.Context(), contours[0], dx, dy) != b.fits(t.Context(), contours[0], dx, dy) {
					t.Fatal("姿态碰撞判断变化", dense, dx, dy)
				}
			}
		}
		b.register(contours[0], 0, 0)
		if b.compactCells != nil {
			t.Fatal("追加登记没有清除旧桶")
		}
	}
}

// TestFractionalEdgeReuse 职责：检查回收后内容和索引身份没有跨候选泄漏。使用：同时填满半格和不规则坐标表。边界：不要求池每次复用同一分配。
func TestFractionalEdgeReuse(t *testing.T) {
	var a denseFractionalEdges
	for i := 0; i < 500; i++ {
		for _, y := range []float64{0.5, 0.51} {
			p := [2]vector{{x: float64(i), y: y}, {x: float64(i + 1), y: y}}
			k, half, _, ok := a.lookup(p)
			if ok {
				t.Fatal("相邻坐标错误命中")
			}
			a.store(p, k, half, i%2 == 0)
		}
	}
	first, second := a.half, a.other
	a.release()
	if a.half != nil || a.other != nil || len(first) != 0 || len(second) != 0 {
		t.Fatal("归还时遗漏旧条目")
	}
	a.acquire()
	defer a.release()
	if len(a.half)+len(a.other) != 0 {
		t.Fatal("借到其它候选的静态判定")
	}
}

// TestColliderTemplates 职责：检查目录模板按实物及模型成对命中。使用：错误组合与正确组合交替。边界：验证两次独立目录读取都保持原始几何。
func TestColliderTemplates(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var cache colliderTemplates
	a, err := cache.get(catalog, 2001, 35)
	if err != nil || len(a) == 0 {
		t.Fatal(err)
	}
	if _, err = cache.get(catalog, 2002, 35); err == nil {
		t.Fatal("错误模型命中旧模板")
	}
	b, err := cache.get(catalog, 2001, 35)
	if err != nil || &a[0] != &b[0] || len(cache) != 1 {
		t.Fatal("同级模板未复用")
	}
}
