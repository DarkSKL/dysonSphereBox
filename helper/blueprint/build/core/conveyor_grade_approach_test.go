package build

// 文件职责：保障受限坡道搜索中来向、半层、折回与取消的保守处理。
// 使用：在可穷举的小型通道中检查接入端筛选，和真实有向寻路交叉验证。
// 边界：拒绝只对当前端点生效，探测预算耗尽仍需交给主路。
import (
	"context"
	"testing"
)

// TestConveyorGradeApproach 职责：检查单侧开口和两个相同位置但后缀相反的接头。
// 使用：唯一接近方向不能被下一节立即折回，正交后缀仍可以接入。
// 边界：不在格网上的端头或超出探测预算的区域不能当作封闭。
func TestConveyorGradeApproach(t *testing.T) {
	for _, rev := range []bool{false, true} {
		at := func(x, y, z float64) vector {
			if rev {
				return vector{y, x, z}
			}
			return vector{x, y, z}
		}
		a, b, c := at(0, 0, 0), at(1, 0, .5), at(2, 0, 1)
		env := transportEnvironment{disableVerticalBelts: true, maximum: at(2, 2, 2)}
		passage := func(p vector) bool { return p == a || p == b || p == c }
		intent := &conveyorIntent{suffixes: [][]vector{{c, at(1.5, 0, 1)}, {c, at(2, 1, 1)}}}
		has := func(i int) bool { return env.gradeHasApproach(t.Context(), a, c, nil, nil, passage, intent, i) }
		if has(0) || !has(1) || has(0) {
			t.Fatalf("接头来向互相污染，交换坐标=%t", rev)
		}
		env.blocked = map[vector]bool{b: true}
		if has(1) {
			t.Fatal("半层已被占用")
		}
		env.blocked = nil
		intent.prefix = []vector{at(.5, 0, 0), a}
		if has(1) {
			t.Fatal("首步沿原轴折回")
		}
		intent.prefix = nil
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if env.gradeHasApproach(ctx, a, c, nil, nil, passage, intent, 1) {
			t.Fatal("取消未生效")
		}
		if !env.gradeHasApproach(t.Context(), a, at(2.1, 0, 1), nil, nil, passage, intent, 0) ||
			!env.gradeHasApproach(t.Context(), at(200, 0, 2), c, nil, nil, func(v vector) bool { return v.z >= 0 }, nil, 0) {
			t.Fatal("不确定的可达性被误报成封闭")
		}
	}
}

// TestConveyorGradeApproachKeepsDetour 职责：同一点的不同后继方向不能互相剪枝。
// 使用：两路从不同方向汇入目标，较早遇到的后继会造成反走。边界：只要求保留真实路径。
func TestConveyorGradeApproachKeepsDetour(t *testing.T) {
	// 左侧支路需要在同一列升层折回，而右侧能绕一圈通过。
	a, b, c, d, e, f := vector{1, 0, 0}, vector{2, 0, .5}, vector{1, 0, 1}, vector{2, 1, .5}, vector{1, 1, 1}, vector{0, 0, 1}
	env := transportEnvironment{disableVerticalBelts: true, maximum: vector{3, 2, 2}}
	nodes := map[vector]bool{a: true, b: true, c: true, d: true, e: true, f: true}
	inside := func(v vector) bool { return nodes[v] }
	if !env.gradeHasApproach(t.Context(), a, f, nil, nil, inside, nil, 0) {
		t.Fatal("先访问的后继遮挡了可行绕路")
	}
	delete(nodes, d)
	delete(nodes, e)
	if env.gradeHasApproach(t.Context(), a, f, nil, nil, inside, nil, 0) {
		t.Fatal("应拒绝仅靠原地折回才能通行的坡口")
	}
}
