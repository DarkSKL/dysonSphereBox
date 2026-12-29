package build

// 文件职责：验证长路线反向检查只排除可证明不连通的情形。
// 使用：超出小队列的大墙、变更的临时占位、起点豁免和多终点；边界：任何预算耗尽或开口恢复都应回到正向求解。

import (
	"context"
	"math/rand/v2"
	"testing"
)

// TestTransportLongClosedRegion 职责：以大于1024格的封闭区验证第二次探测与复用；使用：位置和端点权限可变；边界：撤销墙格后必须再次找到完整线路。
func TestTransportLongClosedRegion(t *testing.T) {
	e := transportEnvironment{maximum: vector{119, 79, 0}, densePorts: &denseRoutePortIndex{}, blocked: make(map[vector]bool), goalProofMemo: &transportGoalProofMemo{}}
	for y := 0; y < 80; y++ {
		e.setTransportCellBlocked(vector{80, float64(y), 0}, true)
	}
	goal := vector{119, 0, 0}
	targets := []transportDestination{{point: goal}, {point: vector{119, 5, 0}}}
	path, selected, steps := e.findTransportDestinationPathWeighted(t.Context(), vector{}, targets, nil, nil, 1)
	if len(path) != 0 || selected != -1 || steps != transportReverseRetry || e.goalProofMemo.closed == nil {
		t.Fatal("未穷尽大区域", len(path), selected, steps)
	}
	start := vector{1, 0, 0}
	if !e.reusesClosedDomain(start, []vector{goal}, nil, nil) {
		t.Fatal("同一封闭区域未复用")
	}
	if e.reusesClosedDomain(vector{81, 0, 0}, []vector{goal}, nil, nil) ||
		e.reusesClosedDomain(vector{80, 0, 0}, []vector{goal}, nil, nil) ||
		e.reusesClosedDomain(start, []vector{goal, {12, 2, 0}}, nil, nil) ||
		e.reusesClosedDomain(start, []vector{goal}, &placed{}, nil) {
		t.Fatal("未处理起点、边界、目标集合或端口变化")
	}
	e.version++
	if e.reusesClosedDomain(start, []vector{goal}, nil, nil) {
		t.Fatal("跨占位版本使用了证明")
	}
	e.version--
	_, selected, steps = e.findTransportDestinationPathWeighted(t.Context(), start, targets[:1], nil, nil, 1)
	if steps != 0 || selected != -1 {
		t.Fatal("应在校验封闭性后直接返回")
	}
	e.removeTransportCellBlock(vector{80, 79, 0})
	if e.reusesClosedDomain(start, []vector{goal}, nil, nil) {
		t.Fatal("墙体拆除后误用旧证明")
	}
	path, selected, steps = e.findTransportDestinationPathWeighted(t.Context(), start, targets[:1], nil, nil, 1)
	if selected != 0 || len(path) != 277 || path[len(path)-1] != goal || steps <= 0 {
		t.Fatal("未沿远端开口通过", selected, len(path), steps)
	}
}

// TestTransportLongReverseUnknown 职责：确认超出新预算、取消和分数格不阻断原搜索；使用：不设界的平面；边界：未知状态不能生成封闭证明。
func TestTransportLongReverseUnknown(t *testing.T) {
	env := transportEnvironment{goalProofMemo: &transportGoalProofMemo{}}
	forward := newTransportSearchIndex(vector{}, vector{}, vector{10, 10, 0})
	anyPlane := func(v vector) bool { return v.z == 0 }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if env.wideTransportGoalsDisconnected(t.Context(), []vector{{}}, nil, nil, anyPlane, &forward, nil) ||
		env.wideTransportGoalsDisconnected(t.Context(), []vector{{1.5, 0, 0}}, nil, nil, anyPlane, &forward, nil) ||
		env.wideTransportGoalsDisconnected(ctx, []vector{{}}, nil, nil, anyPlane, &forward, nil) || env.goalProofMemo.closed != nil {
		t.Fatal("未知的连通性不能证明封闭")
	}
}

// TestTransportRegionChangingPrefixes 职责：对照逐格正向遍历核验动态占位下的否定证明；使用：随机切换起点与前缀格；边界：拒绝新目标、起点豁免及新开放路径。
func TestTransportRegionChangingPrefixes(t *testing.T) {
	rng := rand.New(rand.NewPCG(1357, 311))
	const w, h = 32, 18
	hits := 0
	for sample := range 256 {
		env := transportEnvironment{maximum: vector{w - 1, h - 1, 0}, blocked: map[vector]bool{}, goalProofMemo: &transportGoalProofMemo{}}
		randomCell := func() vector { return vector{float64(rng.IntN(w)), float64(rng.IntN(h)), 0} }
		wall := 10 + rng.IntN(7)
		for y := 0; y < h; y++ {
			env.blocked[vector{float64(wall), float64(y), 0}] = true
		}
		for range 72 {
			env.blocked[randomCell()] = true
		}
		goal := vector{w - 1, h - 1, 0}
		delete(env.blocked, goal)
		start := vector{}
		allowed := func(v vector) bool {
			return v == start || v.x >= 0 && v.x < w && v.y >= 0 && v.y < h && v.z == 0 && !env.blocked[v]
		}
		forward := newTransportSearchIndex(start, vector{}, env.maximum)
		_, slot := forward.lookup(start)
		forward.store(start, slot, &transportPathNode{point: start})
		if !env.transportGoalsDisconnected(t.Context(), []vector{goal}, nil, nil, allowed, &forward, nil) {
			t.Fatal("完整墙体应判定不通")
		}
		for round := range 12 {
			start = randomCell()
			if round == 6 {
				delete(env.blocked, vector{float64(wall), float64(rng.IntN(h)), 0})
			}
			cell := randomCell()
			env.blocked[cell] = !env.blocked[cell]
			goals := []vector{goal}
			if round%3 == 0 {
				goals = append(goals, randomCell())
			}
			if !env.reusesClosedDomain(start, goals, nil, nil) {
				continue
			}
			hits++
			seen := map[vector]bool{start: true}
			q := []vector{start}
			for i := 0; i < len(q); i++ {
				for _, d := range transportNeighborOffsets {
					v := vector{q[i].x + d.x, q[i].y + d.y, q[i].z + d.z}
					if !seen[v] && allowed(v) {
						seen[v] = true
						q = append(q, v)
					}
				}
			}
			for _, g := range goals {
				if seen[g] {
					t.Fatalf("第%d轮%d次修改后仍有路径：%v到%v", sample, round, start, g)
				}
			}
		}
	}
	if hits < 100 {
		t.Fatal("复用路径的覆盖不足", hits)
	}
}
