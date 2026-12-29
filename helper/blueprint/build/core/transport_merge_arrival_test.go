package build

// 文件职责：复核合流前缀成本下界。
// 使用：对比同一已有尾链上的两个实际接头及可回撤极限。边界：复用现行接驳检查，不调大路径搜索预算。

import (
	"context"
	"testing"
)

// TestConveyorMergePrefixSelection 职责：验证第二个入口可以在原前缀较贵时通过更早的合流获胜。
// 使用：两个接头均从整格短带起步，同侧合流后分别仅需 0.65 和 0.5 格。边界：已建尾链保持原方向，搜索不得修改实体。
func TestConveyorMergePrefixSelection(t *testing.T) {
	ctx := context.WithValue(t.Context(), productionPackingKey{}, conveyorLayout(conveyorByLink))
	source := conveyorTestBelt(vector{2, 2, 0})
	var tail []*placed
	for _, point := range []vector{{2, 2.65, 0}, {2, 4, 0}, {3, 3.25, 0}, {2.5, 2, 0}, {4, 2, 0}} {
		tail = append(tail, conveyorTestBelt(point))
	}
	index := &denseRoutePortIndex{
		planned: true, nodes: map[[3]int][]*placed{}, previous: map[*placed][]*placed{},
		registered: map[*placed]bool{}, beltCells: map[[3]int][]int{}, beltEdges: map[[2]*placed]bool{},
	}
	index.crossings = &conveyorOccupancy{geometry: index}
	index.addNode(source)
	incoming := map[*placed]int{}
	for i, node := range tail {
		if i+1 < len(tail) {
			node.output = tail[i+1]
			index.previous[node.output] = []*placed{node}
			incoming[node.output] = 1
			if !index.spanClear(node.a, node.output.a) {
				t.Fatal("旧尾带段不可用", i)
			}
		}
		if !index.nodeClear(node.a, nil) {
			t.Fatal("旧尾节点不可用", i)
		}
		index.addNode(node)
	}
	env := transportEnvironment{
		marginalBelts: true, densePorts: index, minimum: vector{2, 2, 0}, maximum: vector{4, 4, 0},
		blocked: map[vector]bool{{2, 2, 0}: true, {2, 4, 0}: true, {4, 2, 0}: true, {3, 3, 0}: true},
	}
	route := &transportRoute{start: source, end: tail[4], from: &transportRow{}, to: &transportRow{}}
	points, at, _, _, _ := env.findDenseTransportPathPrimary(ctx, route, tail, incoming, vector{x: 1})
	if at != 3 || len(points) != 1 || points[0] != tail[3].a || tail[3].output != tail[4] || source.output != nil {
		t.Fatalf("期望接入半格处且不改写原链，实际锚点 %d，路径 %v", at, points)
	}
}

// TestConveyorMergePrefixBound 职责：限定可撤末段和严格支配边界。使用：直接调用普通与侧向接驳的共享判定。边界：无尾或单节合流不放宽，同价保留。
func TestConveyorMergePrefixBound(t *testing.T) {
	env := transportEnvironment{}
	tail := []*placed{conveyorTestBelt(vector{0, .5, 0}), conveyorTestBelt(vector{0, 1, 0})}
	var points []vector
	for i := 0; i <= mergeApproachSkip+2; i++ {
		points = append(points, vector{x: float64(i)})
	}
	over := func(n int, anchors []*placed, best float64) bool {
		return env.densePrefixDominated(points[:n], anchors, env.transportPathCost(points[:n]), best)
	}
	last := len(points) - 1
	if over(last, tail, .5) || !over(last, tail, .49) || !over(last+1, tail, .5) {
		t.Fatal("撤回边界或严格下界错误")
	}
	if !over(2, nil, .5) || !over(2, tail[:1], .5) || over(2, nil, 1) {
		t.Fatal("不可改接的原前缀改变了严格支配判定")
	}
}
