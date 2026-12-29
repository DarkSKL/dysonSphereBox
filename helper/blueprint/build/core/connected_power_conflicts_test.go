package build

// 文件职责：按旧桶顺序独立重建供电互斥和覆盖关系。
// 使用：有界紧凑表与远距离散点均逐项对照。边界：不修改最终装配，也不以随机采样代替实际供电校验。

import (
	"math"
	"math/rand"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestPowerConflictRowsAndDomains 职责：核对两种索引的顺序、反向覆盖和回溯前后的存储隔离。使用：固定种子枚举候选。边界：含负坐标、同桶多塔、跨页和盒重叠。
func TestPowerConflictRowsAndDomains(t *testing.T) {
	for _, sparse := range []bool{false, true} {
		rng := rand.New(rand.NewSource(48197))
		solver := connectedPowerSolver{
			index:       &connectedPowerIndex{builder: &builder{}, coverRadius: 7},
			choiceCells: make(map[[2]int][]int), spacingSquared: 3.5 * 3.5, conflictRadius: 6,
		}
		cells := make(map[[2]int][]int)
		for i := range 520 {
			p := placement.Vector{rng.Float64()*30 - 15, rng.Float64(), rng.Float64()*28 - 14}
			if sparse && i == 0 {
				p[0] = 1e5
			}
			box := placement.Box{Center: p, HalfSize: placement.Vector{2, 1, 2}, Axes: [3]placement.Vector{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}
			low, high := box.Bounds()
			solver.choices = append(solver.choices, connectedPowerChoice{world: p, low: low, high: high, boxes: []placement.Box{box}})
			cell := connectedPowerObstacleCell(p[0], p[2])
			cells[cell] = append(cells[cell], i)
			key := connectedPowerCell(p[0], p[2])
			solver.choiceCells[key] = append(solver.choiceCells[key], i)
		}
		for i := range 26 {
			solver.domains = append(solver.domains, connectedPowerDomain{
				consumer: connectedPowerConsumer{world: solver.choices[i].world}, remaining: 1,
			})
		}
		if err := solver.shareGroundChoices(); err != nil {
			t.Fatal(err)
		}
		solver.indexPowerConflicts()
		if (solver.conflictGrid == nil) != sparse {
			t.Fatalf("供电互斥表回退不符，稀疏 %v", sparse)
		}
		for _, i := range rng.Perm(len(solver.choices)) {
			if err := solver.prepare(i); err != nil {
				t.Fatal(err)
			}
		}
		reverse := make([][]int, len(solver.choices))
		for i, d := range solver.domains {
			var want []int
			w := d.consumer.world
			lo, hi := connectedPowerCell(w[0]-7, w[2]-7), connectedPowerCell(w[0]+7, w[2]+7)
			for x := lo[0]; x <= hi[0]; x++ {
				for y := lo[1]; y <= hi[1]; y++ {
					for _, j := range solver.choiceCells[[2]int{x, y}] {
						delta := solver.choices[j].world.Sub(w)
						if delta.Dot(delta) <= math.Pow(7-1e-4, 2) {
							want = append(want, j)
							reverse[j] = append(reverse[j], i)
						}
					}
				}
			}
			if !slices.Equal(want, d.values) || d.remaining != len(want) {
				t.Fatalf("供电域 %d 顺序或剩余数量不同", i)
			}
		}
		for i, c := range solver.choices {
			if !slices.Equal(reverse[i], c.domains) {
				t.Fatalf("塔位 %d 反向域不同", i)
			}
			w := c.world
			lo, hi := connectedPowerObstacleCell(w[0]-6, w[2]-6), connectedPowerObstacleCell(w[0]+6, w[2]+6)
			var want []int
			for x := lo[0]; x <= hi[0]; x++ {
				for y := lo[1]; y <= hi[1]; y++ {
					for _, j := range cells[[2]int{x, y}] {
						other := solver.choices[j]
						d := w.Sub(other.world)
						if d.Dot(d) < solver.spacingSquared || c.boxes[0].Overlaps(other.boxes[0]) {
							want = append(want, j)
						}
					}
				}
			}
			if !slices.Equal(want, c.conflicts) {
				t.Fatalf("塔位 %d 互斥顺序不同", i)
			}
		}
	}
}
