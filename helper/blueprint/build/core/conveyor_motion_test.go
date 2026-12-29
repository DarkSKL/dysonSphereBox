package build

// 文件职责：核验真实带段与整数动作表使用相同定义，并证明启发下界和来向支配没有吞掉低价路径。
// 使用：与私有候选无关的纯几何测试；边界：用确定性小网格与连续分数位移，不含任何指定配方。

import (
	"math/rand"
	"testing"
)

// TestConveyorMotion 职责：逐项核对紧弯、折返、斜升和重复节点。使用：单位为平面格；边界：两整格的阈值应排除紧邻惩罚。
func TestConveyorMotion(t *testing.T) {
	cases := []struct {
		name string
		path []vector
		want conveyorMotion
	}{
		{"empty", nil, conveyorMotion{}},
		{"duplicate", []vector{{}, {1, 0, 0}, {1, 0, 0}, {2, 0, 0}}, conveyorMotion{}},
		{"smallAngle", []vector{{}, {1, .125, 0}, {2, .125, 0}}, conveyorMotion{}},
		{"diagonal", []vector{{}, {1, 1, 0}, {1, 2, 0}}, conveyorMotion{Turns: 1, eighths: 3}},
		{"acute", []vector{{}, {1, 0, 0}, {0, 1, 0}}, conveyorMotion{Turns: 1, eighths: 18}},
		{"tight", []vector{{}, {1, 0, 0}, {1, .25, 0}, {1, 1.5, 0}, {2, 1.5, 0}}, conveyorMotion{Turns: 2, TightTurns: 1, eighths: 24}},
		{"spaced", []vector{{}, {1, 0, 0}, {1, .25, 0}, {1, 2, 0}, {2, 2, 0}}, conveyorMotion{Turns: 2, eighths: 12}},
		{"return", []vector{{}, {1, 0, 0}, {1, 1, 0}, {0, 1, 0}}, conveyorMotion{Turns: 2, TightTurns: 1, NarrowReturns: 1, eighths: 24 + conveyorReturnExtra}},
		{"returnOverLift", []vector{{}, {1, 0, 0}, {1, 1, 0}, {1, 1, 1}, {1, 2, 1}, {0, 2, 1}}, conveyorMotion{Turns: 2, Lifts: 1, NarrowReturns: 1, eighths: 12 + 4 + conveyorReturnExtra}},
		{"roomy", []vector{{}, {1, 0, 0}, {1, 2.25, 0}, {0, 2.25, 0}}, conveyorMotion{Turns: 2, eighths: 12}},
		{"liftTurn", []vector{{}, {1, 0, 0}, {1, 0, 1}, {1, 0, 2}, {0, 0, 2}}, conveyorMotion{Turns: 1, Reversals: 1, Lifts: 1, eighths: 44}},
		{"crest", []vector{{}, {1, 0, .5}, {1, 0, .5}, {2, 0, 1}, {3, 0, 1}, {4, 0, 0}}, conveyorMotion{Lifts: 2, LiftReversals: 1, eighths: 16}},
		{"sag", []vector{{0, 0, 1}, {0, 0, 0}, {3.9, 0, 0}, {3.9, 0, 1}}, conveyorMotion{Lifts: 2, eighths: 24}},
		{"spacedFall", []vector{{0, 0, 1}, {0, 0, 0}, {4, 0, 0}, {4, 0, 1}}, conveyorMotion{Lifts: 2, eighths: 8}},
		{"bridge", []vector{{}, {0, 0, 1}, {2, 0, 1}, {2, 0, 0}}, conveyorMotion{Lifts: 2, eighths: 8}},
	}
	for _, c := range cases {
		got := measureConveyorMotion(c.path)
		if got != c.want || got.penalty() != float64(c.want.eighths)/8 {
			t.Fatalf("%s got %#v want %#v", c.name, got, c.want)
		}
	}
}

// TestConveyorMotionLattice 职责：连续验证整数状态表的每一条有向转移和各方向的运动下界。使用：覆盖对角前缀、上下层、包络外和包络内状态；边界：不依赖假定的状态个数。
func TestConveyorMotionLattice(t *testing.T) {
	var states conveyorStates
	ids := make([]uint16, len(conveyorGrid.positions))
	for i := range ids {
		ids[i] = uint16(i)
	}
	var entry conveyorBearing
	entry.follow([]vector{{}, {1, 0, .5}, {1.5, .5, .5}})
	ids = append(ids, states.register(entry))
	for _, id := range ids {
		for j, d := range transportNeighborOffsets {
			old := states.position(id).bearing
			move := states.move(id, j)
			next := old
			want := next.advance(vector{}, d, nil)
			if want != int(move.eighths) || states.position(move.next).bearing != next {
				t.Fatalf("有向转移不一致 %v %v", old, d)
			}
			for x := -2.; x <= 2; x++ {
				for y := -2.; y <= 2; y++ {
					for z := -1.; z <= 1; z++ {
						goal := vector{x, y, z}
						lower := conveyorMotionFloor(old, vector{}, goal, goal)
						if lower > float64(want)/8+conveyorMotionFloor(next, d, goal, goal) {
							t.Fatalf("下界不一致 %v %v %v", old, d, goal)
						}
					}
				}
			}
		}
	}
}

// TestConveyorMotionDominance 职责：用大量相同后缀逐对核对来向差额上界。使用：包含斜段和短于一格的接驳；边界：旧状态支配必须对真实后续也成立。
func TestConveyorMotionDominance(t *testing.T) {
	rng := rand.New(rand.NewSource(71093))
	var states conveyorStates
	for i, a := range conveyorGrid.positions {
		for j, b := range conveyorGrid.positions {
			bound := states.excess(uint16(i), uint16(j))
			for range 16 {
				path := [6]vector{}
				for k := 1; k < len(path); k++ {
					path[k] = vector{float64(rng.Intn(9)-4) / 4, float64(rng.Intn(9)-4) / 4, float64(rng.Intn(3) - 1)}
				}
				left, right := a.bearing, b.bearing
				if delta := float64(left.follow(path[:])-right.follow(path[:])) / 8; delta > bound {
					t.Fatalf("差额上界 %.3f 小于 %.3f %v %v %v", bound, delta, a.bearing, b.bearing, path)
				}
			}
		}
	}
}
