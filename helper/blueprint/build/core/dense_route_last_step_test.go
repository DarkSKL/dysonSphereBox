package build

// 文件职责：复验同高直段内接的方向、物理距离、占位与后缀复用边界。
// 使用：主路线尚未登记时构造两种真实方向及保护反例。边界：不依赖机器、物料或布局编号。

import (
	"slices"
	"testing"
)

// TestDenseJoinInsideLastStep 职责：确认只消去未建主路超出分数接头的一截。
// 使用：同向前进、正交拐弯及垂直接桩共用一套断言。边界：实际端带、既有合流邻居和调用方切片均不改变。
func TestDenseJoinInsideLastStep(t *testing.T) {
	for _, points := range [][]vector{
		{{5, 0, 1}, {4, 0, 1}, {3, 0, 1}, {3 + 2./7, 0, 1}, {3 + 2./7, 0, 5. / 14}},
		{{4, 9, 1}, {5, 9, 1}, {6, 9, 1}, {5.57459, 9, 1}, {5.57459, 9.85555, 1}},
		{{7, 27, .5}, {7, 28, .5}, {7, 29, .5}, {7, 28.57459, .5}, {6.14445, 28.57459, .5}},
	} {
		original := slices.Clone(points)
		env := transportEnvironment{densePorts: &denseRoutePortIndex{}}
		start, end := conveyorTestBelt(points[0]), conveyorTestBelt(points[4])
		neighbour := conveyorTestBelt(vector{end.a.x + 1, end.a.y, end.a.z})
		end.output = neighbour
		got := env.denseJoinInsideLastStep(points, 2, start, end)
		want := []vector{points[0], points[1], points[3], points[4]}
		if !slices.Equal(got, want) || !slices.Equal(original, points) || end.output != neighbour || start.output != nil || end.input != nil {
			t.Fatalf("分数端口接入或保持实体关系失败 %v → %v", original, got)
		}
	}
}

// TestDenseJoinInsideLastStepGuards 职责：拦截过短、越界、来向错误、交叉、占位或坡度不合法的新路线。
// 使用：每次只改变一个约束。边界：不放宽原有主路条件，未通过时仍把旧路线交给原验证流程。
func TestDenseJoinInsideLastStepGuards(t *testing.T) {
	points := []vector{{0, 0, .5}, {1, 0, .5}, {2, 0, .5}, {1.5, 0, .5}, {1.5, 1, .5}}
	for _, reason := range []string{"首段", "末段", "过短", "超长", "错层", "偏轴", "同向", "越过来点", "末端反走", "前段反走", "占格", "穿带", "半层预留", "禁垂直"} {
		t.Run(reason, func(t *testing.T) {
			p := slices.Clone(points)
			env := transportEnvironment{densePorts: &denseRoutePortIndex{}}
			other := conveyorTestBelt(vector{1.25, -.5, .5})
			pivot := 2
			switch reason {
			case "首段":
				pivot = 1
			case "末段":
				pivot = 3
			case "过短":
				p[3].x = 1.1
			case "超长":
				p[2].x, p[3].x = 4, 3
			case "错层":
				p[2].z = 1
			case "偏轴":
				p[3].y = .001
			case "同向":
				p[3].x = 2.5
			case "越过来点":
				p[3].x = .5
			case "末端反走":
				p[4] = vector{.5, 0, .5}
			case "前段反走":
				p[0].x = 2.5
			case "占格":
				env.reserved = map[vector]map[*placed]bool{beltCell(p[3]): {other: true}}
			case "穿带":
				other.output = conveyorTestBelt(vector{1.25, .5, .5})
				env.densePorts.crossings = &conveyorOccupancy{}
				env.densePorts.crossings.add(other)
			case "半层预留":
				env.reserveTransportSpan(other.a, vector{1.25, .5, .5}, other)
			case "禁垂直":
				env.disableVerticalBelts, env.densePorts.disableVerticalBelts = true, true
				p[4] = vector{1.5, 0, 0}
			}
			want := slices.Clone(p)
			got := env.denseJoinInsideLastStep(p, pivot, conveyorTestBelt(p[0]), conveyorTestBelt(p[4]))
			if !slices.Equal(got, want) || !slices.Equal(p, want) {
				t.Fatalf("忽略方向、长度或实体约束 %v → %v", want, got)
			}
		})
	}
}
