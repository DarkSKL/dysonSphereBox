package build

// 文件职责：验证普通端口遇到横跨首个升柱的既有带时，能用单一轴向的连续坡道。
// 使用：单测实际出口枚举。边界：只检查原有邻格与本轮高度，未授权额外端点。
import "testing"

// TestConveyorMergeRamp 职责：首段横跨另一条带时，沿整数轴连续抬升并保留候选上限。
// 使用：同时覆盖负向供料和旋转后的机排。边界：不得放大高度、重合、同时跨越 XY 两轴。
func TestConveyorMergeRamp(t *testing.T) {
	for _, swap := range []bool{false, true} {
		at := func(x, y, z float64) vector {
			if swap {
				return vector{y, x, z}
			}
			return vector{x, y, z}
		}
		source, target := conveyorTestBelt(at(4.5, 4, 0)), conveyorTestBelt(at(2, 8, 0))
		source.input = conveyorTestBelt(at(5.5, 4, 0))
		index := &denseRoutePortIndex{}
		c := &conveyorOccupancy{geometry: index, bins: map[[3]int]*conveyorJunction{}}
		c.register(conveyorLine(at(3, 4, 1), at(6, 4, 1)))
		index.crossings = c
		env := transportEnvironment{maximum: vector{10, 10, 4}, densePorts: index, blocked: map[vector]bool{}}
		for _, limit := range []float64{1, 2} {
			n, ramps := 0, 0
			for _, portal := range env.densePortals(source, source, target, at(-1, 0, 0), true, false, limit) {
				if portal.height > limit {
					t.Fatal("超出本轮高度")
				}
				if portal.height != 2 {
					continue
				}
				n++
				for i, p := range portal.points {
					if i > 0 && p.x != portal.points[i-1].x && p.y != portal.points[i-1].y {
						t.Fatal("端口跨平面斜接")
					}
				}
				if len(portal.points) == 4 && portal.points[1] == at(4, 4, 0) && portal.points[2].z == 1 && c.cost(portal.points) == 0 {
					ramps++
				}
			}
			if n > 2 || limit == 2 && ramps == 0 {
				t.Fatalf("端口计数异常 n=%d ramps=%d", n, ramps)
			}
		}
	}
}
