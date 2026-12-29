package build

// 文件职责：独立枚举三维距离与占位盒，检验自适应二维互斥桶覆盖所有应冲突点对。
// 使用：覆盖地面倾斜方向、高而不对称的占位、负坐标和稀疏场景。边界：不改变任何电力判据。

import (
	"math"
	"math/rand/v2"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestConveyorPowerPlane 职责：用三维直接判定核对每个平面下的完整冲突集合。使用：三个主轴各取一次最窄方向。边界：精确供电搜索依旧按原候选和完整碰撞判定执行。
func TestConveyorPowerPlane(t *testing.T) {
	random := rand.New(rand.NewPCG(107, 215))
	for thin := range 3 {
		for _, sparse := range []bool{false, true} {
			s := connectedPowerSolver{index: &connectedPowerIndex{builder: &builder{}}, spacingSquared: 3.5 * 3.5}
			for n := range 224 {
				v := placement.Vector{random.Float64()*36 - 18, random.Float64()*36 - 18, random.Float64()*36 - 18}
				v[thin] *= .01
				if sparse && n == 0 {
					v[(thin+1)%3] = 2e5
				}
				offset := v
				offset[(thin+2)%3] += float64(n%7) - 3
				angle := random.Float64() * math.Pi
				x, y := math.Cos(angle), math.Sin(angle)
				box := placement.Box{Center: offset, HalfSize: placement.Vector{1.8, .8, 2.7}, Axes: [3]placement.Vector{{x, y, 0}, {-y, x, 0}, {0, 0, 1}}}
				lo, hi := box.Bounds()
				s.choices = append(s.choices, connectedPowerChoice{world: v, boxes: []placement.Box{box}, low: lo, high: hi})
			}
			s.chooseConflictPlane()
			if s.conflictPlane.x == thin || s.conflictPlane.y == thin || s.conflictPlane.x == s.conflictPlane.y {
				t.Fatalf("未按实际展开方向选择投影 %+v", s.conflictPlane)
			}
			s.indexPowerConflicts()
			for i := range s.choices {
				if err := s.prepare(i); err != nil {
					t.Fatal(err)
				}
				seen := make([]int, len(s.choices))
				a := &s.choices[i]
				for _, j := range a.conflicts {
					seen[j]++
				}
				for j, c := range s.choices {
					d := a.world.Sub(c.world)
					ok := d.Dot(d) < s.spacingSquared || a.boxes[0].Overlaps(c.boxes[0])
					if seen[j] > 1 || (seen[j] == 1) != ok {
						t.Fatalf("投影 %+v 在 %d/%d 漏计或重复", s.conflictPlane, i, j)
					}
				}
			}
		}
	}
}
