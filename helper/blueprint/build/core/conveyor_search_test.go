package build

// 文件职责：用独立的节点松弛和原始连续折线复算验证有向路径搜索。
// 使用：同坐标不同来向、重复出口、分数接驳、已有合流、取消与障碍组合；边界：小网格对照完整状态空间，不依赖生产搜索的启发式和状态编码。

import (
	"context"
	"math"
	"math/rand"
	"slices"
	"testing"
)

// TestConveyorDirectedGoal 职责：同一出口必须按实际来向比较不同后缀。使用：同时核对入口、出口与回溯；边界：位置相同且略便宜的反向出口不应吞掉平顺连接。
func TestConveyorDirectedGoal(t *testing.T) {
	env := transportEnvironment{maximum: vector{3, 3, 0}}
	start, end := vector{}, vector{3, 3, 0}
	intent := &conveyorIntent{suffixes: [][]vector{{end, {2, 3, 0}}, {end, {3, 4, 0}}}}
	intent.entry.follow([]vector{{-1, 0, 0}, start})
	goals := []transportDestination{{point: end, cost: 1, length: 1}, {point: end, cost: 1.125, length: 1}}
	want := []vector{{}, {1, 0, 0}, {2, 0, 0}, {3, 0, 0}, {3, 1, 0}, {3, 2, 0}, {3, 3, 0}}
	for range 4 {
		path, index, steps := env.findTransportDestinationPathWithSuffix(t.Context(), start, goals, nil, nil, intent)
		if index != 1 || !slices.Equal(path, want) || steps <= 0 {
			t.Fatalf("后缀选择或入口方向失效 %v %d %d", path, index, steps)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	path, index, steps := env.findTransportDestinationPathWithSuffix(ctx, start, goals, nil, nil, intent)
	if path != nil || index != -1 || steps != 0 {
		t.Fatal("取消后未清空结果", path, index, steps)
	}
}

// conveyorReferenceCost 职责：不合并任何不同来向，仅对相同点和相同连续历史作松弛。使用：核对实际可达最小代价；边界：整数步固定原始六方向，保留所有合法后缀。
func conveyorReferenceCost(env *transportEnvironment, start vector, goals []transportDestination, intent *conveyorIntent) float64 {
	type state struct {
		p vector
		b conveyorBearing
	}
	initial := state{start, intent.entry}
	distance := map[state]float64{initial: 0}
	queue := []state{initial}
	best := math.Inf(1)
	for i := 0; i < len(queue); i++ {
		from := queue[i]
		cost := distance[from]
		if cost >= best {
			continue
		}
		for j, g := range goals {
			if from.p == g.point {
				end := from.b
				extra := end.follow(intent.suffixes[j])
				best = min(best, cost+g.cost+float64(extra)/8)
			}
		}
		for _, d := range transportNeighborOffsets {
			p := vector{from.p.x + d.x, from.p.y + d.y, from.p.z + d.z}
			if p.x < 0 || p.x > env.maximum.x || p.y < 0 || p.y > env.maximum.y || p.z < 0 || p.z > env.maximum.z || env.blocked[p] {
				continue
			}
			to := state{p, from.b}
			next := cost + env.transportStepCost(from.p, p) + float64(to.b.advance(from.p, p, nil))/8
			old, known := distance[to]
			if next < best && (!known || next < old) {
				distance[to] = next
				queue = append(queue, to)
			}
		}
	}
	return best
}

// TestConveyorDestinationExhaustive 职责：检查有向启发式与状态剪枝的组合。使用：覆盖可达、封闭、分数入口和不同高度；边界：基准独立计算最小代价，不规定等价路线形状。
func TestConveyorDestinationExhaustive(t *testing.T) {
	r := rand.New(rand.NewSource(17291))
	env := transportEnvironment{maximum: vector{3, 3, 1}}
	start := vector{}
	for trial := 0; trial < 180; trial++ {
		env.blocked = map[vector]bool{}
		for x := 0.; x <= 3; x++ {
			for y := 0.; y <= 3; y++ {
				for z := 0.; z <= 1; z++ {
					p := vector{x, y, z}
					if p != start && r.Intn(5) < 2 {
						env.blocked[p] = true
					}
				}
			}
		}
		intent := &conveyorIntent{}
		intent.entry.follow([]vector{{-1, -1, 0}, {-.5, 0, .5}, start})
		if trial%2 == 0 {
			intent.entry = conveyorBearing{}
		}
		var goals []transportDestination
		for i := 0; i < 3; i++ {
			point := vector{3, float64(r.Intn(4)), float64(r.Intn(2))}
			if i == 2 {
				point = goals[0].point
			}
			suffix := []vector{point, {point.x + float64(r.Intn(3)-1)*.5, point.y + float64(r.Intn(3)-1)*.5, point.z + float64(r.Intn(3)-1)*.5}}
			intent.suffixes = append(intent.suffixes, suffix)
			goals = append(goals, transportDestination{point: point, cost: env.transportPathCost(suffix), length: 1})
		}
		want := conveyorReferenceCost(&env, start, goals, intent)
		points, selected, _ := env.findTransportDestinationPathWithSuffix(t.Context(), start, goals, nil, nil, intent)
		if math.IsInf(want, 1) {
			if selected != -1 || len(points) > 0 {
				t.Fatalf("第%d轮封闭域返回路径 %v", trial, points)
			}
			continue
		}
		if selected < 0 || len(points) == 0 || points[0] != start || points[len(points)-1] != goals[selected].point {
			t.Fatalf("第%d轮丢失路径", trial)
		}
		chain := append(points, intent.suffixes[selected][1:]...)
		bearing := intent.entry
		got := env.transportPathCost(chain) + float64(bearing.follow(chain))/8
		if math.Abs(got-want) > 1e-9 {
			t.Fatalf("第%d轮 实际 %.8f 参考 %.8f %v", trial, got, want, chain)
		}
	}
}

// TestConveyorMergeOrientation 职责：合流时优先选择不需要回头的真实下游。使用：排除已满的中间节点且保留原尾链索引；边界：禁止穿过已占用的旧轨。
func TestConveyorMergeOrientation(t *testing.T) {
	ctx := ProductionPackingOptions{ConveyorPlan: 1}.apply(t.Context())
	source := conveyorTestBelt(vector{0, 1, 0})
	tail := []*placed{
		conveyorTestBelt(vector{3, 1, 0}), conveyorTestBelt(vector{2, 1, 0}),
		conveyorTestBelt(vector{2, 2, 0}), conveyorTestBelt(vector{3, 2, 0}),
	}
	env := transportEnvironment{maximum: vector{4, 3, 1}, blocked: map[vector]bool{}}
	for i, p := range tail {
		env.blocked[p.a] = true
		if i > 0 {
			tail[i-1].output = p
		}
	}
	incoming := map[*placed]int{tail[1]: 3, tail[2]: 3}
	path, index, _ := env.findTransportMergePath(ctx, vector{1, 1, 0}, tail, source, tail[3], incoming)
	if index != 3 || len(path) == 0 || path[len(path)-1] != tail[3].a {
		t.Fatalf("合流方向或索引错误 %d %v", index, path)
	}
	for _, p := range path[:len(path)-1] {
		if env.blocked[p] {
			t.Fatal("穿过旧轨", p)
		}
	}
}

// TestConveyorPortalCeiling 职责：验证分层上界只来源于两个不同的已核验出口。使用：对同一点多次降低成本并让第三点换位；边界：候选的实际入围顺序仍由原有排序器决定。
func TestConveyorPortalCeiling(t *testing.T) {
	var limit densePortalCeiling
	a, b, c := vector{}, vector{x: 1}, vector{y: 1}
	limit.accept(a, 5)
	limit.accept(a, 4)
	if limit.high != 0 {
		t.Fatal("重复落点产生了错误的第二出口")
	}
	limit.accept(b, 8)
	limit.accept(b, 2)
	if limit.high != 4 || limit.low != 2 {
		t.Fatal("原有端口降价后没有换位")
	}
	limit.accept(c, 2)
	limit.accept(a, 3)
	if limit.high != 2 || limit.low != 2 || limit.first == limit.second {
		t.Fatal("等价出口未能分别计入")
	}
}
