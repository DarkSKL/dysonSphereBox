package build

// 文件职责：按原始完整记录的比较器复核局部试算顺序。
// 使用：核心回归测试。边界：同时覆盖入带、出带、等距和非整数坐标，不要求候选先通过合法域校验。

import (
	"math"
	"sort"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestNativeTrialStableOrder 职责：验证缓存位移后保留实际端点和并列次序。
// 使用：对照逐次重算旧比较器。边界：俯仰和连接不参与端点排序。
func TestNativeTrialStableOrder(t *testing.T) {
	origin := blueprint.Building{LocalOffset: blueprint.Point{X: 26.5, Y: 1.75, Z: 0.005}, LocalOffset2: blueprint.Point{X: 28.125, Y: 1.75, Z: 1.25}}
	trial := func(r blueprint.Building) nativeInserterTrial {
		return nativeInserterTrial{nativeInserterEndpoints: nativeInserterEndpoints{r.LocalOffset, r.LocalOffset2, r.Yaw, r.Yaw2}}
	}
	for _, output := range []bool{false, true} {
		var old []blueprint.Building
		var next []nativeInserterTrial
		for i := 0; i < 149; i++ {
			r := origin
			r.Yaw, r.Yaw2 = float32(i), float32(i+90)
			r.LocalOffset.X += float32(i%5-2) / 32
			r.LocalOffset.Z += float32(i%3-1) / 8
			r.LocalOffset2.Y += float32(i%7-3) / 32
			r.LocalOffset2.Z += float32(i%3-1) / 10
			old = append(old, r)
			next = append(next, trial(r))
		}
		distance := func(c blueprint.Building) float64 {
			p, q := c.LocalOffset, origin.LocalOffset
			if output {
				p, q = c.LocalOffset2, origin.LocalOffset2
			}
			return math.Pow(float64(p.X-q.X), 2) + math.Pow(float64(p.Y-q.Y), 2) + math.Pow(float64(p.Z-q.Z), 2)
		}
		sort.SliceStable(old, func(i, j int) bool { return distance(old[i]) < distance(old[j]) })
		rankNativeInserterTrials(next, trial(origin), output)
		for i, r := range old {
			if next[i].nativeInserterEndpoints != trial(r).nativeInserterEndpoints || next[i].distance != distance(r) {
				t.Fatalf("输出端=%v 排名=%d 端点或排序距离不同", output, i)
			}
		}
	}
}
