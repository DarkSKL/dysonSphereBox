package build

// 文件职责：核对受限带的主路接驳来向，防止坡道借高度差沿原轴立即反走。
// 使用：覆盖首末端、半格接头和同一目标的备选后缀。边界：无有向前驱时不强加限制，已有合流保留原规则。

import "testing"

// TestConveyorGradeJoinDirections 职责：区分实际折返、正交转角和连续缓坡。
// 使用：覆盖两个平面主轴、部分反走及双端相接。边界：后缀按目标索引独立核验，不把某一个方向的拒绝扩散到邻道。
func TestConveyorGradeJoinDirections(t *testing.T) {
	for _, rotate := range []bool{false, true} {
		at := func(x, y, z float64) vector {
			if rotate {
				return vector{y, x, z}
			}
			return vector{x, y, z}
		}
		a, b := at(1.5, 1, 0), at(2, 1, 0)
		reverse, corner, forward := at(1, 1, .5), at(2, 2, .5), at(3, 1, .5)
		intent := &conveyorIntent{prefix: []vector{a, b}, suffixes: [][]vector{{b, reverse}, {b, corner}, {b, forward}}}
		if !intent.gradeStartReturns(b, reverse) || intent.gradeStartReturns(b, corner) || intent.gradeStartReturns(b, forward) || intent.gradeStartReturns(a, reverse) {
			t.Fatalf("首段未按实际来向判定 %v", intent.prefix)
		}
		for _, prior := range []*transportPathNode{nil, {point: a}} {
			current := &transportPathNode{point: b, parent: prior}
			if !intent.gradeExitReturns(current, 0) || intent.gradeExitReturns(current, 1) || intent.gradeExitReturns(current, 2) || intent.gradeExitReturns(current, -1) || intent.gradeExitReturns(current, 3) {
				t.Fatalf("同格接头未独立判定 %v", intent.suffixes)
			}
		}
		intent.tail = []*placed{conveyorTestBelt(b)}
		if intent.gradeExitReturns(&transportPathNode{point: b}, 0) {
			t.Fatal("已登记合流尾链不得复用私有接头限制")
		}
	}
}

// TestConveyorGradeJoinSearch 职责：主路首步不能立即沿原来向的反方向起坡。
// 使用：开放一侧供绕行。边界：不固定额外开销、网格搜索顺序或最终坐标列表。
func TestConveyorGradeJoinSearch(t *testing.T) {
	env := transportEnvironment{disableVerticalBelts: true, maximum: vector{3, 2, 1}}
	a, b, c := vector{1, 1, 0}, vector{2, 1, 0}, vector{1, 1, .5}
	intent := &conveyorIntent{prefix: []vector{a, b}}
	intent.entry.follow(intent.prefix)
	path, index, _ := env.findTransportDestinationPathWithSuffix(t.Context(), b, []transportDestination{{point: c}}, nil, nil, intent)
	if index != 0 || len(path) < 3 || path[0] != b || path[len(path)-1] != c || gradeJoinReturns(a, b, path[1]) {
		t.Fatalf("受限路径未避开直接回头 %v", path)
	}
	for i := 1; i < len(path); i++ {
		if !conveyorGradeOK(path[i-1], path[i]) {
			t.Fatalf("绕行超过坡度 %v", path)
		}
	}
}

// TestConveyorGradeDockTangents 职责：验证周期主路的真实入端和出端都不会用半层折返。
// 使用：一侧封闭后逼迫搜索换轴。边界：多上游不猜测来向，关闭限制时没有附加的坡口限制。
func TestConveyorGradeDockTangents(t *testing.T) {
	a, b, c, d := conveyorTestBelt(vector{1, 0, 0}), conveyorTestBelt(vector{0, 0, 0}), conveyorTestBelt(vector{3, 0, 0}), conveyorTestBelt(vector{2, 0, 0})
	c.output = d
	index := &denseRoutePortIndex{previous: map[*placed][]*placed{b: {a}}}
	env := transportEnvironment{disableVerticalBelts: true, densePorts: index}
	back := []vector{b.a, {1, 0, .5}, {2, 0, .5}, c.a}
	if !env.gradeDockReturns(back, b, nil) || !env.gradeDockReturns(back, nil, c) {
		t.Fatal("缺少首末端反走检测")
	}
	detour := []vector{b.a, {0, 1, .5}, {1, 1, .5}, {2, 1, .5}, {3, 1, .5}, c.a}
	if env.gradeDockReturns(detour, b, c) {
		t.Fatal("保留了入端切向的绕行不应被拒绝")
	}
	index.previous[b] = append(index.previous[b], d)
	if env.gradeDockReturns(back, b, nil) {
		t.Fatal("多上游不得猜测来向")
	}
	env.disableVerticalBelts = false
	if env.gradeDockReturns(back, b, c) {
		t.Fatal("普通模式意外启用了坡口规则")
	}
}

// TestConveyorGradeFractionalReturn 职责：检查带有小幅横移的半格接驳，首尾钩挂之外也要检查路径内部。
// 使用：对照两度内外的横移和高度相反的坡段。边界：多路径折角、单段、关闭选项时不适用。
func TestConveyorGradeFractionalReturn(t *testing.T) {
	env := transportEnvironment{disableVerticalBelts: true}
	a, b := vector{-.5, 0, 0}, vector{0, 0, .25}
	for _, test := range []struct {
		delta float64
		want  bool
	}{
		{0, true}, {.03, true}, {.04, false}, {-.03, true}, {-.04, false},
	} {
		c := vector{-1, test.delta, .75}
		v := []vector{{-1, 0, 0}, a, b, c, {-2, test.delta, .75}}
		if gradeJoinReturns(a, b, c) != test.want || env.gradeDockReturns(v, nil, nil) != test.want {
			t.Errorf("分数接头判定错误 %v", v)
		}
		if env.gradeDockReturns(v[1:3], nil, nil) {
			t.Fatal("单段不能判断反走")
		}
		open := transportEnvironment{}
		if open.gradeDockReturns(v, nil, nil) {
			t.Fatal("关闭选项后不能添加坡道限制")
		}
	}
}
