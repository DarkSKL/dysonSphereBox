package build

// 文件职责：覆盖共享塔口的监测入口识别。
// 使用：在核心生成器回归中验证聚合顺序；边界：使用可追溯的实体关系，实际净空由端到端测试验证。

import (
	"context"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// TestStationFlowMonitorRoutes 职责：确认已提交份额从物理塔口监测；使用：外供视图转换回归；边界：同物料的另一个真实口仍独立计量。
func TestStationFlowMonitorRoutes(t *testing.T) {
	const item = 1007
	tower := &placed{record: blueprint.Building{ItemID: 2103}}
	first := &placed{record: blueprint.Building{ItemID: 2002, Parameters: []int32{item}}}
	second := &placed{record: blueprint.Building{ItemID: 2002}}
	tail := &placed{record: blueprint.Building{ItemID: 2002}}
	other := &placed{record: blueprint.Building{ItemID: 2002, Parameters: []int32{item}}}
	first.output, second.output = second, tail
	edge := quant.FlowEdge{ItemID: item, FlowKind: "external-input"}
	physical := &transportRoute{edge: edge, start: first, path: []*placed{first, second}, boundary: tower, rate: 60}
	shares := []*transportRoute{
		{edge: edge, start: first, path: []*placed{first, second}, boundary: tower, rate: 20},
		{edge: edge, start: first, path: []*placed{first, second, tail}, boundary: tower, rate: 40},
	}
	independent := &transportRoute{edge: edge, start: other, path: []*placed{other}, boundary: tower, rate: 30}
	b := &builder{
		directBoundaryUnits: finalizationBoundaryMarker,
		transportRoutes:     append(shares, independent),
		denseMaterialNetworks: &denseMaterialNetworkPlan{
			committed: true,
			bindings: map[*transportRoute]denseMaterialNetworkBinding{
				shares[0]: {source: physical},
				shares[1]: {source: physical},
			},
		},
	}
	routes := b.denseBoundaryMonitorRoutes()
	if len(routes) != 2 {
		t.Fatalf("两个真实塔口应产生两条监测路线，得到 %d 条", len(routes))
	}
	shared, separate := routes[0], routes[1]
	if shared.boundary != first || shared.start != first || shared.rate != 60 || len(shared.path) != 2 || shared.path[1] != second {
		t.Fatal("共享塔口必须从完整物理供给的带头监测")
	}
	if separate.boundary != other || separate.rate != 30 || shares[0].boundary != tower || shares[0].rate != 20 || physical.boundary != tower {
		t.Fatal("独立塔口和规范份额必须保留原身份及流量")
	}
	hosts, err := boundaryFlowMonitorHosts(context.Background(), shared,
		map[*placed]bool{first: true, second: true},
		map[*placed]int{second: 2},
		map[*placed]map[int]bool{first: {item: true}, second: {item: true}},
	)
	if err != nil || len(hosts) != 1 || hosts[0] != first {
		t.Fatalf("只应允许在首个实际合流之前挂载监测器，得到 %d 个宿主，错误 %v", len(hosts), err)
	}
}
