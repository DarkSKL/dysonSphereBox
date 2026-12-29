package build

// 文件职责：核对多目标搜索复用存储和走廊势场的精确性。
// 使用：与无网格、无重用状态及独立松弛法对照。边界：测试只验证相同搜索规则，不扩大任何实际预算。

import (
	"context"
	"math"
	"math/rand"
	"slices"
	"testing"
)

// TestDestinationGridReplay 职责：对照同一动态占位的完整路径、终点及展开数。使用：覆盖撤销、端口豁免、多目标和单目标轮换。边界：同一轮分别构造稠密和稀疏查询，不共用暂存。
func TestDestinationGridReplay(t *testing.T) {
	rng := rand.New(rand.NewSource(3197))
	start := vector{-5, -4, 0}
	hi := vector{5, 4, 2}
	source, target, other := &placed{}, &placed{}, &placed{}
	env := transportEnvironment{
		minimum: start, maximum: hi, preferCorridor: true,
		densePorts: &denseRoutePortIndex{integerEdges: newDenseIntegerEdgeCache(start, hi)},
		blocked:    map[vector]bool{}, reserved: map[vector]map[*placed]bool{}, beltCorridors: map[[2]int]bool{},
	}
	sample := func() vector {
		return vector{float64(rng.Intn(11) - 5), float64(rng.Intn(9) - 4), float64(rng.Intn(3))}
	}
	for i := range 50 {
		env.reserved[sample()] = map[*placed]bool{[]*placed{source, target, other}[i%3]: true}
		env.blocked[sample()] = true
	}
	delete(env.reserved, start)
	env.buildTransportCellGrid()
	for trial := range 96 {
		if trial%4 == 0 {
			env.addTransportBeltColumn(beltColumn(sample()))
			env.advanceRouteOccupancy()
		}
		env.setTransportCellBlocked(sample(), trial%2 == 0)
		env.removeTransportCellBlock(sample())
		goals := make([]transportDestination, 1+trial%7)
		for i := range goals {
			goals[i] = transportDestination{point: sample(), cost: float64(i % 3), length: i % 3}
		}
		ref := transportEnvironment{minimum: start, maximum: hi, densePorts: &denseRoutePortIndex{}, blocked: env.blocked, reserved: env.reserved, beltCorridors: env.beltCorridors, preferCorridor: true, version: env.version, corridorPotential: env.corridorPotential}
		want, goal, steps := ref.findTransportDestinationPathWithSuffix(t.Context(), start, goals, source, target)
		got, selected, expanded := env.findTransportDestinationPathWithSuffix(t.Context(), start, goals, source, target)
		if !slices.Equal(want, got) || goal != selected || steps != expanded {
			t.Fatalf("第 %d 轮寻路与稀疏查询不同，终点 %d/%d，展开 %d/%d", trial, goal, selected, steps, expanded)
		}
	}
}

// TestCorridorFieldExactReuse 职责：逐格验证平面势场和退役数组重用。使用：从大到小和细长矩形交替，对照全图松弛结果。边界：带外及分数坐标无势能，取消不发布新表。
func TestCorridorFieldExactReuse(t *testing.T) {
	env := transportEnvironment{preferCorridor: true, minimum: vector{-7, -3, 0}, beltCorridors: map[[2]int]bool{}}
	for _, size := range [][2]int{{16, 13}, {1, 18}, {18, 1}, {1, 1}, {9, 7}, {13, 5}} {
		w, h := size[0], size[1]
		env.maximum = vector{float64(w - 8), float64(h - 4), 1}
		env.advanceRouteOccupancy()
		clear(env.beltCorridors)
		distance := make([]int, w*h)
		for i := range distance {
			distance[i] = math.MaxInt / 2
			env.beltCorridors[[2]int{i%w - 7, i/w - 3}] = i%5 < 3
		}
		distance[len(distance)-1] = 0
		env.prepareTransportHeuristic(t.Context(), env.maximum)
		field := env.corridorPotential
		if field == nil {
			t.Fatal("势场意外缺失")
		}
		for changed := true; changed; {
			changed = false
			for i := range distance {
				x, y := i%w, i/w
				for _, v := range [][2]int{{x - 1, y}, {x, y + 1}, {x + 1, y}, {x, y - 1}} {
					if v[0] < 0 || v[0] >= w || v[1] < 0 || v[1] >= h {
						continue
					}
					j := v[1]*w + v[0]
					cost := 5
					if i%5 < 3 && j%5 < 3 {
						cost = 4
					}
					if distance[j] > distance[i]+cost {
						distance[j] = distance[i] + cost
						changed = true
					}
				}
			}
		}
		for i, d := range distance {
			got, ok := field.distanceAt(vector{float64(i%w - 7), float64(i/w - 3), 0})
			if !ok || got != float64(d)/4 {
				t.Fatalf("%v 格 %d 期望 %v，得到 %v", size, i, float64(d)/4, got)
			}
		}
		for _, p := range []vector{{-8, -3, 0}, {-7, -4, 0}, {-6.5, -3, 0}, {float64(w - 7), -3, 0}, {-7, float64(h - 3), 0}} {
			if _, ok := field.distanceAt(p); ok {
				t.Fatalf("越界或分数位置 %v 返回势能", p)
			}
		}
		env.advanceRouteOccupancy()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		env.prepareTransportHeuristic(ctx, env.minimum)
		if env.corridorPotential != nil {
			t.Fatal("取消后发布了新势场")
		}
	}
}
