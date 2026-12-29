package build

// 文件职责：为独占生产轨的可选接线区间建立实物编号与服务点回归。
// 使用：验证单点供料、端点压缩、输出清单与精确配额。边界：最终可达、取放和实际表面仍由装配及成图回归复核。

import (
	"context"
	"math"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// TestConveyorDockEndpoints 职责：复现两根同向平行外伸轨需要一前一后贴近接入的情形。使用：剪至分拣器宿主后同步生产行与端口。边界：不允许移除必留的分拣器宿主，亦不保留旧带头的物理引用。
func TestConveyorDockEndpoints(t *testing.T) {
	mk := func(x, y float64) *placed { p := &placed{a: vector{x: x, y: y}}; p.record.ItemID = 2001; return p }
	src := []*placed{mk(11, 7.5), mk(10, 7.5)}
	dst := []*placed{mk(12, 7), mk(11, 7), mk(10, 7), mk(9, 7), mk(8, 7)}
	src[1].output = src[0]
	src[1].record.OutputToSlot = 1
	src[0].record.Parameters = []int32{1301, 0}
	for i := 1; i < len(dst); i++ {
		dst[i-1].output = dst[i]
	}
	producer := &transportRow{line: &line{output: src, outputs: [][]*placed{src}}}
	consumer := &transportRow{line: &line{inputs: [][]*placed{dst}}, inputs: map[int]*placed{1301: dst[0]}, inputStubs: map[int][]*placed{1301: dst[:1]}}
	route := &transportRoute{edge: quant.FlowEdge{ItemID: 1301, FlowKind: "internal"}, from: producer, to: consumer, start: src[0], end: dst[0], path: src[:1:1], sharedPath: src[1:]}
	a := &westBoundaryRail{row: producer, route: route, track: src, input: -1, label: src[0], contact: src[1]}
	b := &westBoundaryRail{row: consumer, route: route, track: dst, input: 0, contact: dst[4]}
	var left, right [5]conveyorDock
	fixed := map[*placed]bool{src[1]: true, dst[3]: true, dst[4]: true}
	from := availableConveyorDocks(westBoundaryHead{head: src[0], inner: src[1]}, a, fixed, &left)
	to := availableConveyorDocks(westBoundaryHead{head: dst[0], inner: dst[1]}, b, fixed, &right)
	if len(from) != 2 || len(to) != 4 || from[1].port.inner != nil {
		t.Fatal("接入区间越过真实服务点或遗漏单点出口")
	}
	i, j := chooseConveyorDocks(from, to)
	if i != 1 || j < 2 || j > 3 {
		t.Fatalf("接入点仍保留可避免的绕行 %d %d", i, j)
	}
	removed := map[*placed]bool{}
	// 路径切片的底层数组可能来自源轨，成图试验中两者分别持有。这里也保留独立旧轨用于核对。
	route.path = slices.Clone(route.path)
	a.takeDock(i, removed)
	b.takeDock(j, removed)
	if len(removed) != i+j || !removed[src[0]] || removed[src[1]] || removed[dst[3]] || removed[dst[4]] {
		t.Fatal("删到了真实服务点")
	}
	if route.start != src[1] || route.path[0] != src[1] || len(route.sharedPath) != 0 || src[1].output != nil || src[1].record.OutputToSlot != 0 || len(src[1].record.Parameters) != 2 || len(producer.line.output) != 1 || producer.line.outputs[0][0] != src[1] {
		t.Fatal("输出带或物料标记仍指向旧带头")
	}
	if route.end != dst[j] || consumer.inputs[1301] != dst[j] || consumer.inputStubs[1301][0] != dst[j] || !slices.Equal(consumer.line.inputs[0], dst[j:]) {
		t.Fatal("消费端接头记录不一致")
	}
}

// TestConveyorCoProductGroups 职责：验证相同产能在不同拆排位置出现不同的余量分流。使用：六台机器的两种合法拆法。边界：不把估价写回精确配方或供需图。
func TestConveyorCoProductGroups(t *testing.T) {
	p := productionLine{Production: quant.Production{MachineCount: 6, Outputs: []quant.ItemRate{{ItemID: 2}}}, netOutputs: map[int]materialRate{2: exact.Frac(693, 2)}}
	g := &quant.FlowGraph{Edges: []quant.FlowEdge{{ItemID: 2, SourceNodeID: "A", FlowKind: "internal", RatePerMinute: 120}, {ItemID: 2, SourceNodeID: "A", FlowKind: "leftover", RatePerMinute: 226.5}}}
	for _, c := range []struct {
		counts []int
		want   float64
	}{{[]int{2, 2, 2}, .925}, {[]int{3, 3}, 0}} {
		got, err := coProductRowPressure(context.Background(), g, "A", p, 2, c.counts)
		if err != nil || math.Abs(got-c.want) > 1e-8 {
			t.Fatalf("组 %v 分流估算为 %g，%v", c.counts, got, err)
		}
	}
	if !exact.Equal(p.netOutputs[2], exact.Frac(693, 2)) {
		t.Fatal("试排修改生产事实")
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := coProductRowPressure(ctx, g, "A", p, 2, []int{3, 3}); err == nil {
		t.Fatal("取消未传递")
	}
}

// TestConveyorReversedInlet 职责：换端后从实际取料臂重新测量尾段。使用：先证明允许换向，再对已经换向的真实轨重新证明独占。
// 边界：原入口可被其他不参加当前寻路的物料组、标记或生产臂引用。不能提前释放任何一条仍有引用的带。
func TestConveyorReversedInlet(t *testing.T) {
	for _, condition := range []string{"unused", "referenced", "fixed", "marked", "shared", "host"} {
		t.Run(condition, func(t *testing.T) {
			b, r, track, arms := conveyorRailFixture(true)
			b.chooseWestBoundaryDirection(t.Context(), nil, 20)
			if r.end != track[3] || track[1].output != track[0] {
				t.Fatal("未建立反向的入口轨")
			}
			fixed := map[*placed]bool{track[1]: true, track[2]: true}
			removed := map[*placed]bool{}
			links := b.conveyorConnections([]*transportRoute{r}, false)
			switch condition {
			case "referenced":
				b.transportRoutes = append(b.transportRoutes, &transportRoute{end: track[0]})
			case "shared":
				b.transportRoutes = append(b.transportRoutes, &transportRoute{sharedPath: []*placed{track[0]}})
			case "fixed":
				fixed[track[0]] = true
			case "marked":
				track[0].record.Parameters = []int32{int32(r.edge.ItemID), 1}
			case "host":
				arm := b.make(2011, 0, 1, 0)
				arm.input, arm.output = track[0], arms[0].output
			}
			b.prepareWestBoundaryRails(links)
			if len(links) != 1 {
				t.Fatal("无关路线不应被纳入本轮")
			}
			ok := links[0].to.releaseInputTail(fixed, removed)
			if condition != "unused" {
				if ok || len(removed) > 0 || track[1].output != track[0] || len(r.to.line.inputs[0]) != 4 {
					t.Fatal("删除了受保护的旧入口")
				}
				return
			}
			if !ok || len(removed) != 1 || !removed[track[0]] || track[1].output != nil || track[1].record.OutputToSlot != 0 || !slices.Equal(r.to.line.inputs[0], []*placed{track[3], track[2], track[1]}) {
				t.Fatal("独占轨未收回至最后一处真实取料点")
			}
			if r.end != track[3] || arms[0].input != track[1] || arms[1].input != track[2] || len(track[3].record.Parameters) != 2 || track[2].productionRate == nil || links[0].to.releaseInputTail(fixed, removed) {
				t.Fatal("既有标注、取料点或二次执行有误")
			}
		})
	}
}
