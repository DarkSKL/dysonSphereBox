package build

// 文件职责：复核可用陡坡的独立供货口在双折高架上的连续碰撞和替代路径。
// 使用：在两种主轴和首末两端构造相同的一层穿线。边界：原端点、已提交占位和原候选始终不变。

import (
	"math"
	"slices"
	"testing"
)

// TestConveyorGradeAisleRamp 职责：只有原坡穿带且替代坡更好时才选择主轴爬升。
// 使用：分别验证无冲突、短臂穿越和再遇交叉。边界：保持足够高度和轴向连续性，不凭代价放宽可建性。
func TestConveyorGradeAisleRamp(t *testing.T) {
	for _, vertical := range []bool{false, true} {
		for flags := 1; flags <= 3; flags++ {
			at := func(x, y, z float64) vector {
				if vertical {
					return vector{y, x, z}
				}
				return vector{x, y, z}
			}
			a, u, v, end := at(6, 1, 0), at(6, .5, 2), at(0, .5, 2), at(0, 1, 0)
			source, target := conveyorTestBelt(a), conveyorTestBelt(end)
			index := &denseRoutePortIndex{planned: true}
			occ := &conveyorOccupancy{geometry: index, bins: map[[3]int]*conveyorJunction{}}
			index.crossings = occ
			env := &transportEnvironment{densePorts: index, maximum: at(6, 2, 3)}
			path := []vector{a}
			for _, q := range []vector{u, v, end} {
				path = env.appendRailSegment(path, q)
			}
			before := slices.Clone(path)
			intent := env.conveyorEndpoints(source, target, nil)
			alt := func(cost float64) []vector {
				return env.aisleRampAlternative(source, target, path[1:], nil, intent, cost)
			}
			if alt(math.Inf(1)) != nil {
				t.Fatal("正常坡道不需改线")
			}
			if flags&1 != 0 {
				occ.register(conveyorLine(at(6, .6, 1), at(6, 1.4, 1)))
			}
			if flags&2 != 0 {
				occ.register(conveyorLine(at(0, .6, 1), at(0, 1.4, 1)))
			}
			expected := env.transportPathCost(path) + intent.complete(path, -1)
			if alt(0) != nil {
				t.Fatal("劣解覆盖了更好的首选")
			}
			oldLines := len(occ.lines)
			candidate := append([]vector{a}, alt(expected)...)
			if len(candidate) < 4 || candidate[len(candidate)-1] != end || occ.cost(candidate) >= conveyorCrossCost || len(occ.lines) != oldLines || !slices.Equal(path, before) {
				t.Fatalf("替代通道不成立 %v %d %v", vertical, flags, candidate)
			}
			for i, q := range candidate[1:] {
				p := candidate[i]
				if (p.x == q.x) == (p.y == q.y) || q.z < 0 || q.z > 2 {
					t.Fatalf("偏离原折线或高度 %+v", candidate)
				}
			}
			x := 1.
			if flags&1 != 0 {
				x = 5
			}
			occ.register(conveyorLine(at(x, 0, 1), at(x, 1, 1)))
			if alt(math.Inf(1)) != nil {
				t.Fatal("新爬坡穿带不应保留")
			}
		}
	}
}
