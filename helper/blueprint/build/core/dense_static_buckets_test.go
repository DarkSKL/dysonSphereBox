package build

// 文件职责：以直接登记的哈希桶和逐盒窄相位复核紧凑静态索引。
// 使用：同时覆盖边界、负坐标、稀疏退路与擦顶曲率；边界：动态带、分流器许可和球面终检仍由实际管线核对。

import (
	"context"
	"math"
	"math/rand"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// staticTestIndex 职责：组合不同朝向和高度的碰撞盒并同时登记对照索引；使用：位置来自固定随机种子；边界：稀疏场景将最后一盒移到远处。
func staticTestIndex(t *testing.T, sparse bool) (*denseRoutePortIndex, map[[3]int][]int) {
	t.Helper()
	idx := &denseRoutePortIndex{}
	ref := map[[3]int][]int{}
	rng := rand.New(rand.NewSource(8914))
	for i := 0; i < 95; i++ {
		rad := rng.Float64() * 2 * math.Pi
		c, s := math.Cos(rad), math.Sin(rad)
		box := placement.Box{Center: placement.Vector{rng.Float64()*52 - 26, rng.Float64() * 6, rng.Float64()*44 - 22}, HalfSize: placement.Vector{.1 + rng.Float64()*2, .1 + rng.Float64(), .1 + rng.Float64()*1.9}, Axes: [3]placement.Vector{{c, 0, s}, {0, 1, 0}, {-s, 0, c}}}
		if sparse && i == 94 {
			box.Center[0] = 100000
		}
		shape := boxPackingShape("static", box)
		idx.boxes = append(idx.boxes, shape)
		idx.origins = append(idx.origins, box.Center)
		packingShapeCells(shape, func(cell [3]int) bool { ref[cell] = append(ref[cell], i); return true })
	}
	if err := idx.registerStaticBuckets(context.Background()); err != nil {
		t.Fatal(err)
	}
	if (idx.compact == nil) != sparse {
		t.Fatalf("没有覆盖期望的索引，稀疏=%v", sparse)
	}
	return idx, ref
}

// TestDenseStaticBucketOrder 职责：核对完整桶序及区域外查询；使用：小范围和大跨度分别比较；边界：取消后不得发布半成品。
func TestDenseStaticBucketOrder(t *testing.T) {
	for _, sparse := range []bool{false, true} {
		idx, ref := staticTestIndex(t, sparse)
		check := func(cell [3]int) {
			if !slices.Equal(idx.obstacles(cell), ref[cell]) {
				t.Fatalf("桶%v的登记顺序改变", cell)
			}
		}
		for k := range ref {
			check(k)
		}
		for x := -15; x <= 15; x++ {
			for y := -6; y <= 6; y++ {
				for z := -15; z <= 15; z++ {
					check([3]int{x, y, z})
				}
			}
		}
	}
	empty := &denseRouteStaticIndex{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := empty.registerStaticBuckets(ctx); err != context.Canceled || empty.compact != nil || empty.cells != nil {
		t.Fatal("取消后索引仍被写入")
	}
	if err := empty.registerStaticBuckets(context.Background()); err != nil || len(empty.obstacles([3]int{})) != 0 {
		t.Fatalf("空索引 %v", err)
	}
}

// TestDenseStaticSpanAgainstNarrowPhase 职责：独立计算原始静态盒碰撞；使用：平面跨度及曲率补偿分别复核；边界：保留原先的半径、长度和容差。
func TestDenseStaticSpanAgainstNarrowPhase(t *testing.T) {
	rng := rand.New(rand.NewSource(801))
	idx, ref := staticTestIndex(t, false)
	blocked := 0
	for i := 0; i < 12000; i++ {
		p := vector{x: rng.Float64()*46 - 23, y: rng.Float64()*38 - 19, z: rng.Float64() * 6}
		q := vector{x: p.x + rng.Float64()*2.2 - 1.1, y: p.y + rng.Float64()*2.2 - 1.1, z: p.z + rng.Float64() - .5}
		a, b := idx.world(p), idx.world(q)
		delta := a.Sub(b)
		d := delta.Dot(delta)
		clear := d >= denseRouteNodeClearance*denseRouteNodeClearance-1e-9 && d <= denseRouteMaximumSpan*denseRouteMaximumSpan+1e-9
		if clear {
			span := beltPackingShape(a, b)
			span.low[1] -= .5
			clear = packingShapeCells(span, func(k [3]int) bool {
				for _, n := range ref[k] {
					box := idx.boxes[n]
					if box.box.SegmentDistanceSquared(a, b) < .23*.23-1e-6 {
						return false
					}
					if math.Min(a[1], b[1]) > box.high[1] && box.box.SegmentDistanceSquared(denseRouteCurvedPoint(a, idx.origins[n]), denseRouteCurvedPoint(b, idx.origins[n])) < .23*.23-1e-6 {
						return false
					}
				}
				return true
			})
			if !clear {
				blocked++
			}
		}
		if got := idx.spanClear(p, q); got != clear {
			t.Fatalf("第%d条跨度与原窄相位不一致，实际=%v，预期=%v", i, got, clear)
		}
	}
	if blocked == 0 {
		t.Fatal("样本没有触发静态碰撞")
	}
}

// TestDenseStaticBucketRebuild 职责：覆盖复用静态索引时稀疏与连续布局的双向切换；使用：在相同对象上更换碰撞盒；边界：成功后只允许一个索引生效。
func TestDenseStaticBucketRebuild(t *testing.T) {
	first, cells := staticTestIndex(t, false)
	other, broad := staticTestIndex(t, true)
	var dst denseRoutePortIndex
	for _, step := range []struct {
		src *denseRoutePortIndex
		ref map[[3]int][]int
	}{{first, cells}, {other, broad}, {first, cells}} {
		dst.boxes = step.src.boxes
		if err := dst.registerStaticBuckets(context.Background()); err != nil {
			t.Fatal(err)
		}
		if (dst.cells == nil) == (dst.compact == nil) || (step.src.cells == nil) != (dst.cells == nil) {
			t.Fatal("空间桶类型不正确")
		}
		for cell, list := range step.ref {
			if !slices.Equal(dst.obstacles(cell), list) {
				t.Fatalf("重建后空间桶%v顺序不正确", cell)
			}
		}
	}
}
