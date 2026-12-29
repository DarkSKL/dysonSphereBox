package build

// 文件职责：验证受限传送带在两条不等长的直线之间能沿原角点跨越已有地面带。
// 使用：按生产接头实际方向和旋转方向复核。边界：不移动原始端点，不放宽转角和逐段高度限制。

import "testing"

// TestConveyorGradeShortCorner 职责：单侧只有半格时，在相邻长直段分担爬升。
// 使用：同时覆盖先短后长、先长后短和两个主轴。边界：不能用斜切或原地升降补偿可用距离。
func TestConveyorGradeShortCorner(t *testing.T) {
	for _, rotate := range []bool{false, true} {
		for _, reverse := range []bool{false, true} {
			at := func(x, y, z float64) vector {
				if rotate {
					return vector{y, x, z}
				}
				return vector{x, y, z}
			}
			a, c := at(2.5, 1, 0), at(2, 5, 0)
			if reverse {
				a, c = c, a
			}
			source, target := conveyorTestBelt(a), conveyorTestBelt(c)
			index := &denseRoutePortIndex{planned: true, disableVerticalBelts: true}
			x := &conveyorOccupancy{geometry: index, bins: map[[3]int]*conveyorJunction{}}
			x.register(conveyorLine(at(1.5, 3, 0), at(3, 3, 0)))
			index.crossings = x
			env := transportEnvironment{minimum: at(2, 1, 0), maximum: at(2.5, 5, .5), densePorts: index, disableVerticalBelts: true}
			route := &transportRoute{start: source, end: target, from: &transportRow{}, to: &transportRow{}}
			path := append([]vector{a}, env.tryConveyorAisle(route)...)
			if len(path) < 3 || path[len(path)-1] != c || source.output != nil || target.input != nil || x.cost(path) >= conveyorCrossCost {
				t.Fatalf("未利用可用的分层通道 %v", path)
			}
			turns := 0
			crest := false
			for i := 1; i < len(path); i++ {
				p, q := path[i-1], path[i]
				if !conveyorGradeOK(p, q) || (p.x == q.x) == (p.y == q.y) || q.z < 0 || q.z > .5 {
					t.Fatalf("跨越接头不连续 %v", path)
				}
				if i > 1 && (path[i-2].x == p.x) != (p.x == q.x) {
					turns++
				}
				crest = crest || q.z == .5
			}
			if !crest || turns != 1 {
				t.Fatalf("增加了不必要的折角 %v", path)
			}
		}
	}
}
