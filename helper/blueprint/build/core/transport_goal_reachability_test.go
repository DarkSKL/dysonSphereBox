package build

// 文件职责：验证联合反向检查只剪掉无解搜索；使用：小图穷举对照及真实主路寻路；边界：预算耗尽和取消均不能误报封闭。

import (
	"context"
	"math/rand/v2"
	"testing"
)

// TestTransportReverseAgainstFloodFill 职责：对照无启发式的正向遍历；使用：固定种子取多组障碍与目标；边界：小图应能给出确定结论，包括起点在占位内的情况。
func TestTransportReverseAgainstFloodFill(t *testing.T) {
	rng := rand.New(rand.NewPCG(46, 907))
	start := vector{}
	high := vector{12, 12, 2}
	for sample := 0; sample < 256; sample++ {
		env := transportEnvironment{maximum: high, blocked: make(map[vector]bool)}
		for x := 0; x <= int(high.x); x++ {
			for y := 0; y <= int(high.y); y++ {
				for z := 0; z <= int(high.z); z++ {
					env.blocked[vector{float64(x), float64(y), float64(z)}] = rng.IntN(100) < 30+sample%60
				}
			}
		}
		goals := []vector{{12, 12, 2}, {11, 8, 1}, {8, 9, 0}}
		for _, v := range goals {
			delete(env.blocked, v)
		}
		allowed := func(v vector) bool {
			return v == start || v.x >= 0 && v.y >= 0 && v.z >= 0 && v.x <= high.x && v.y <= high.y && v.z <= high.z && !env.blocked[v]
		}
		queue := []vector{start}
		seen := map[vector]bool{start: true}
		for i := 0; i < len(queue); i++ {
			for _, delta := range transportNeighborOffsets {
				next := vector{queue[i].x + delta.x, queue[i].y + delta.y, queue[i].z + delta.z}
				if allowed(next) && !seen[next] {
					seen[next] = true
					queue = append(queue, next)
				}
			}
		}
		reaches := false
		for _, goal := range goals {
			reaches = reaches || seen[goal]
		}
		forward := newTransportSearchIndex(start, vector{}, high)
		_, slot := forward.lookup(start)
		forward.store(start, slot, &transportPathNode{point: start})
		if closed := env.transportGoalsDisconnected(t.Context(), goals, nil, nil, allowed, &forward, nil); closed == reaches {
			t.Fatalf("第 %d 组正向可达 %t，反向判定封闭 %t", sample, reaches, closed)
		}
	}
}

// TestTransportReverseUnknown 职责：保护未获完整证明的分支；使用：检查超界、分数格、取消及正向边界；边界：未判封闭只允许继续搜索。
func TestTransportReverseUnknown(t *testing.T) {
	env := transportEnvironment{}
	forward := newTransportSearchIndex(vector{}, vector{}, vector{100, 100, 0})
	never := func(vector) bool { return false }
	open := func(v vector) bool { return v.z == 0 }
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if env.transportGoalsDisconnected(t.Context(), []vector{{0.5, 1, 0}}, nil, nil, never, &forward, nil) ||
		env.transportGoalsDisconnected(t.Context(), []vector{{1, 1, 0}}, nil, nil, open, &forward, nil) ||
		env.transportGoalsDisconnected(cancelled, []vector{{1, 1, 0}}, nil, nil, never, &forward, nil) {
		t.Fatal("不确定时误报不可达")
	}
	goal := vector{4, 5, 0}
	_, slot := forward.lookup(goal)
	forward.store(goal, slot, &transportPathNode{point: goal})
	if env.transportGoalsDisconnected(t.Context(), []vector{{1, 1, 0}, goal}, nil, nil, never, &forward, nil) {
		t.Fatal("正向已到达其中一个目标")
	}
}

// TestTransportReverseWall 职责：检查带净空和真实主路触发点；使用：同一墙体封闭及开口两次搜索；边界：可达时必须完整绕行，不接受截断线路。
func TestTransportReverseWall(t *testing.T) {
	for _, gap := range []bool{false, true} {
		env := transportEnvironment{maximum: vector{49, 39, 0}, densePorts: &denseRoutePortIndex{}, blocked: make(map[vector]bool)}
		for y := 0; y < 40; y++ {
			if !gap || y < 39 {
				env.blocked[vector{44, float64(y), 0}] = true
			}
		}
		goal := vector{49, 0, 0}
		path, selected, steps := env.findTransportDestinationPathWeighted(t.Context(), vector{}, []transportDestination{{point: goal}}, nil, nil, 1)
		if !gap && (steps != transportReverseTrigger || selected != -1 || len(path) != 0) {
			t.Fatalf("封闭区域展开 %d，目标 %d，路线长度 %d", steps, selected, len(path))
		}
		if gap && (steps <= transportReverseTrigger || selected != 0 || len(path) != 128 || path[len(path)-1] != goal) {
			t.Fatalf("开口绕行展开 %d，目标 %d，路线长度 %d", steps, selected, len(path))
		}
	}
}
