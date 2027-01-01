package planet

// 文件职责：验证进口及玩家外供的独立交付库存；使用：原料直通和纯光子目标回归；边界：只报告实际塔槽容量，不把来源重复算成交付。

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
	"DysonSphereBox/helper/transport"
)

// TestReceivingSourceRolesAndCapacity 职责：分别配置进口和外供收货塔并核对真实库存；使用：独立交付/仓储回归；边界：同一物品混合来源仍保留各自远程角色。
func TestReceivingSourceRolesAndCapacity(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	capacity, err := transport.StationItemCapacity(2104)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		incoming  []industryplan.Port
		demand    []industryplan.Port
		wantModes map[int32]int
	}{
		{"import-delivery", []industryplan.Port{{ItemID: 1208, Kind: "import", PeerPlanetID: 102, RatePerMinute: 60}},
			[]industryplan.Port{{ItemID: 1208, Kind: "delivery", RatePerMinute: 60}}, map[int32]int{2: 1}},
		{"external-delivery", []industryplan.Port{{ItemID: 1208, Kind: "external", RatePerMinute: 60}},
			[]industryplan.Port{{ItemID: 1208, Kind: "delivery", RatePerMinute: 60}}, map[int32]int{0: 1}},
		{"import-storage", []industryplan.Port{{ItemID: 1208, Kind: "import", PeerPlanetID: 102, RatePerMinute: 60}},
			[]industryplan.Port{{ItemID: 1208, Kind: "storage", RatePerMinute: 60, StorageItems: capacity + 5000}}, map[int32]int{2: 2}},
		{"external-storage", []industryplan.Port{{ItemID: 1208, Kind: "external", RatePerMinute: 60}},
			[]industryplan.Port{{ItemID: 1208, Kind: "storage", RatePerMinute: 60, StorageItems: capacity + 5000}}, map[int32]int{0: 2}},
		{"mixed-delivery-and-storage", []industryplan.Port{{ItemID: 1208, Kind: "import", PeerPlanetID: 102, RatePerMinute: 30}, {ItemID: 1208, Kind: "external", RatePerMinute: 30}},
			[]industryplan.Port{{ItemID: 1208, Kind: "delivery", RatePerMinute: 20}, {ItemID: 1208, Kind: "storage", RatePerMinute: 40, StorageItems: capacity + 5000}}, map[int32]int{0: 1, 2: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := industryplan.PlanetPlan{PlanetID: 101, Ports: append(append([]industryplan.Port(nil), tc.incoming...), tc.demand...)}
			req, actual := Request{PlanetID: 101}, industryplan.PlanetActual{}
			if err := appendReceiving(context.Background(), &req, ProductionRequest{Plan: plan}, &actual, catalog); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(actual.Ports, plan.Ports) {
				t.Fatalf("独立收货能力没有逐项满足合同：%+v", actual.Ports)
			}
			built, err := Build(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := blueprint.Decode(built.Blueprint, true)
			if err != nil {
				t.Fatal(err)
			}
			modes, slots := map[int32]int{}, 0
			for _, b := range doc.Buildings {
				if b.ItemID != 2104 || b.Parameters[0] != 1208 || b.Parameters[1] != 0 {
					t.Fatal("直通交付必须具有实际且不额外向本地要货的物品库存槽")
				}
				modes[b.Parameters[2]]++
				slots += int(b.Parameters[3])
			}
			if !reflect.DeepEqual(modes, tc.wantModes) {
				t.Fatalf("来源的远程角色或塔数量不符：%v，期望 %v", modes, tc.wantModes)
			}
			stored := 0
			for _, p := range actual.Ports {
				stored += p.StorageItems
			}
			if stored > slots || slots != built.StationStorage[1208] {
				t.Fatalf("报告库存 %d，真实塔槽 %d，不能重复计算同一库存", stored, slots)
			}
			before := len(req.Objects)
			if err := appendReceiving(context.Background(), &req, ProductionRequest{Plan: plan}, &actual, catalog); err != nil || len(req.Objects) != before || !reflect.DeepEqual(actual.Ports, plan.Ports) {
				t.Fatalf("已满足的收货合同被重复建造或计数：%+v，%v", actual.Ports, err)
			}
		})
	}
}

// TestReceivingCreditsOnlyRemainingContract 职责：复用已验证的部分速率和库存；使用：制造与独立收货共同满足合同；边界：新增塔只承担尚未满足的容量。
func TestReceivingCreditsOnlyRemainingContract(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	capacity, _ := transport.StationItemCapacity(2104)
	for _, kind := range []string{"import", "external"} {
		t.Run(kind, func(t *testing.T) {
			remote := 0
			if kind == "import" {
				remote = 2
			}
			req := Request{PlanetID: 101, Objects: []Object{stationObject(0, Position{}, 1208, 0, remote, false)}}
			actual := industryplan.PlanetActual{Ports: []industryplan.Port{
				{ItemID: 1208, Kind: kind, RatePerMinute: 30},
				{ItemID: 1208, Kind: "storage", RatePerMinute: 30, StorageItems: capacity},
			}}
			plan := industryplan.PlanetPlan{PlanetID: 101, Ports: []industryplan.Port{
				{ItemID: 1208, Kind: kind, RatePerMinute: 60},
				{ItemID: 1208, Kind: "storage", RatePerMinute: 60, StorageItems: capacity + 5000},
			}}
			if err := appendReceiving(context.Background(), &req, ProductionRequest{Plan: plan}, &actual, catalog); err != nil {
				t.Fatal(err)
			}
			if len(req.Objects) != 2 || !reflect.DeepEqual(actual.Ports, plan.Ports) {
				t.Fatalf("已建库存没有抵扣，或合同被重复累加：塔 %d，端口 %+v", len(req.Objects), actual.Ports)
			}
			for _, object := range req.Objects {
				if object.Building.Parameters[1] != 0 {
					t.Fatal("纯收货库存没有本地来源，不应额外请求本地物料")
				}
			}
		})
	}
	req, actual := Request{PlanetID: 101}, industryplan.PlanetActual{}
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: 101, Ports: []industryplan.Port{
		{ItemID: 1208, Kind: "external", RatePerMinute: 30}, {ItemID: 1208, Kind: "delivery", RatePerMinute: 60},
	}}}
	if err := appendReceiving(context.Background(), &req, input, &actual, catalog); err != nil || len(req.Objects) != 0 || len(actual.Ports) != 0 {
		t.Fatalf("不足的来源被错误计为完整交付：%+v，%v", actual, err)
	}
}

// TestReceivingSharesStorageWithManufacturing 职责：验证本地制造和进口共同填入真实库存；使用：整星生成与严格解码；边界：六百分钟缓冲不能仅靠关闭本地物流的远程塔凑容量。
func TestReceivingSharesStorageWithManufacturing(t *testing.T) {
	plan, err := quant.Solve(context.Background(), quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 60}}})
	if err != nil {
		t.Fatal(err)
	}
	plan.Targets = nil
	plan.RawInputs = []quant.ItemRate{{ItemID: 1001, RatePerMinute: 60}, {ItemID: 1101, RatePerMinute: 10}}
	plan.Leftovers = []quant.ItemRate{{ItemID: 1101, RatePerMinute: 70}}
	plan.ExternalInputItemIDs = []int{1001, 1101}
	plan.FlowGraph = nil
	graph, err := quant.BuildFlowGraphContext(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.FlowGraph = &graph
	ports := []industryplan.Port{
		{ItemID: 1001, Kind: "external", RatePerMinute: 60},
		{ItemID: 1101, Kind: "import", PeerPlanetID: 102, RatePerMinute: 10},
		{ItemID: 1101, Kind: "storage", RatePerMinute: 70, StorageItems: 42000},
	}
	power := false
	result, err := Generate(context.Background(), ProductionRequest{
		Plan:      industryplan.PlanetPlan{PlanetID: 101, Plan: plan, Ports: ports},
		Resources: saveanalysis.PlanetResourceDetail{Planet: saveanalysis.PlanetResourceSummary{PlanetID: 101}, Terrain: dryTerrain()},
		Options:   ProductionOptions{Profile: "low", Setting: build.Setting{NeedPower: &power}},
	})
	if err != nil {
		t.Fatal(err)
	}
	document, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	if document.Summary.ItemCounts[2302] != 1 {
		t.Fatal("缺少真实本地制造设备")
	}
	supplyStorage, demandStorage := 0, 0
	for _, building := range document.Buildings {
		if building.ItemID != 2104 {
			continue
		}
		for slot := range 5 {
			base := slot * 6
			if building.Parameters[base] != 1101 {
				continue
			}
			switch building.Parameters[base+1] {
			case 1:
				supplyStorage += int(building.Parameters[base+3])
			case 2:
				if building.Parameters[base+2] != 2 {
					t.Fatal("共用库存丢失进口角色")
				}
				demandStorage += int(building.Parameters[base+3])
			}
		}
	}
	if supplyStorage == 0 || demandStorage == 0 || supplyStorage+demandStorage < 70*600 {
		t.Fatalf("六百分钟本地产物与进口没有共同可达的真实库存：供给槽%d，需求槽%d", supplyStorage, demandStorage)
	}
	paired := false
	for _, item := range result.LocalDroneItems {
		paired = paired || item == 1101
	}
	if !paired {
		t.Fatal("制造供给与新增库存没有不同实体之间的本地无人机供需")
	}
	for _, wanted := range ports {
		found := false
		for _, actual := range result.Actual.Ports {
			found = found || actual == wanted
		}
		if !found {
			t.Fatalf("缺少真实库存或进口回执：%+v", wanted)
		}
	}
}

// TestGenerateDirectPhotonDelivery 职责：让玩家外供光子及跨星进口都产生可交付整星蓝图；使用：纯原料目标完整入口回归；边界：外供光子不自动建造射线接收器。
func TestGenerateDirectPhotonDelivery(t *testing.T) {
	for _, kind := range []string{"external", "import"} {
		t.Run(kind, func(t *testing.T) {
			plan := quant.Result{PlanID: "photon-delivery", Targets: []quant.Target{{ItemID: 1208, RatePerMinute: 60}},
				RawInputs: []quant.ItemRate{{ItemID: 1208, RatePerMinute: 60}}, ExternalInputItemIDs: []int{1208}}
			graph, err := quant.BuildFlowGraphContext(context.Background(), plan)
			if err != nil {
				t.Fatal(err)
			}
			plan.FlowGraph = &graph
			ports := []industryplan.Port{{ItemID: 1208, Kind: kind, RatePerMinute: 60}, {ItemID: 1208, Kind: "delivery", RatePerMinute: 60}}
			remote := int32(0)
			if kind == "import" {
				remote, ports[0].PeerPlanetID = 2, 102
			}
			result, err := Generate(context.Background(), ProductionRequest{
				Plan:      industryplan.PlanetPlan{PlanetID: 101, Plan: plan, Ports: ports, WarpDistance: 60000},
				Resources: saveanalysis.PlanetResourceDetail{Planet: saveanalysis.PlanetResourceSummary{PlanetID: 101}, Terrain: dryTerrain()},
			})
			if err != nil {
				t.Fatalf("纯光子交付没有生成独立收货蓝图：%v", err)
			}
			doc, err := blueprint.Decode(result.Blueprint, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.Buildings) != 1 || doc.Buildings[0].ItemID != 2104 || doc.Buildings[0].Parameters[0] != 1208 || doc.Buildings[0].Parameters[2] != remote {
				t.Fatal("纯光子交付缺少正确来源的独立收货塔，或夹带了未经声明的生产设施")
			}
			if doc.Buildings[0].Parameters[324] != 60000 {
				t.Fatal("蓝图塔未采用与规划一致的曲速启用距离")
			}
			if !reflect.DeepEqual(result.Actual.Ports, ports) || result.StationStorage[1208] != int(doc.Buildings[0].Parameters[3]) {
				t.Fatalf("最终交付合同或实际库存不符：%+v", result.Actual.Ports)
			}
		})
	}
}

// TestPackedReceivingKeepsFullWarehousingAndWarpers 职责：核对大仓同塔独立槽的真实库存、角色和专组；
// 使用：纯进口精炼油与反物质工包；边界：没有改变货物流量或混入配送、供电、交付的塔。
func TestPackedReceivingKeepsFullWarehousingAndWarpers(t *testing.T) {
	const oil, antimatter = 1114, 1122
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	capacity, _ := transport.StationItemCapacity(2104)
	ports := []industryplan.Port{
		{ItemID: oil, Kind: "import", PeerPlanetID: 102, RatePerMinute: 100},
		{ItemID: oil, Kind: "storage", RatePerMinute: 100, StorageItems: 10*capacity + 1},
		{ItemID: antimatter, Kind: "import", PeerPlanetID: 103, RatePerMinute: 200},
		{ItemID: antimatter, Kind: "storage", RatePerMinute: 200, StorageItems: 19 * capacity},
	}
	req, actual := Request{PlanetID: 101}, industryplan.PlanetActual{}
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: 101, PackStorage: true, Ports: ports},
		Options: ProductionOptions{Setting: build.Setting{RequestStationWarpers: true}}}
	if err := appendReceiving(t.Context(), &req, input, &actual, catalog); err != nil {
		t.Fatal(err)
	}
	if len(req.Objects) != 19 || !reflect.DeepEqual(ports, actual.Ports) {
		t.Fatalf("11+19纯库存槽应实摆19塔，进口与库存合同不变：%d塔，%+v", len(req.Objects), actual.Ports)
	}
	for i := range req.Objects {
		configureRemoteGroup(&req.Objects[i].Building, 4)
	}
	result, err := Build(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	shared := 0
	for _, b := range doc.Buildings {
		p := b.Parameters
		if b.ItemID != 2104 || p[6] != 1210 || p[8] != 2 || p[9] != 100 || p[332] != 4 || p[334] != 4 {
			t.Fatalf("共塔后丢失原版专组或翘曲器补给：建筑 %d", b.Index)
		}
		kinds := map[int32]bool{}
		for slot := range 5 {
			j := slot * 6
			if p[j] != oil && p[j] != antimatter {
				continue
			}
			if kinds[p[j]] || p[j+1] != 0 || p[j+2] != 2 || p[j+3] != int32(capacity) {
				t.Fatalf("库存槽重复或物品的纯远程需求合同被修改：%d/%d", b.Index, slot)
			}
			kinds[p[j]] = true
		}
		if len(kinds) == 2 {
			shared++
		}
	}
	if shared != 11 || result.StationStorage[oil] != 11*capacity || result.StationStorage[antimatter] != 19*capacity {
		t.Fatalf("蓝图的单品实装库容量不符：有%d座共塔，实装%v", shared, result.StationStorage)
	}
}

// TestPackedReceivingLargeContractStopsAtFirstMissingSite 职责：验证无塔位时不会先展开大合同；
// 使用：集中进口仓早退回归；边界：用足够暴露逐塔分配、但回归时也不会耗尽内存的规模。
func TestPackedReceivingLargeContractStopsAtFirstMissingSite(t *testing.T) {
	const slotsNeeded = 1 << 16
	receipts := []warehouseReceipt{{item: 1114, slots: slotsNeeded}, {item: 1122, slots: slotsNeeded}}
	allocs := testing.AllocsPerRun(1, func() {
		req, actual := Request{}, industryplan.PlanetActual{}
		calls := 0
		err := appendPackedReceiving(t.Context(), &req, ProductionRequest{}, &actual, func(context.Context) (Position, bool) {
			calls++
			return Position{}, false
		}, receipts, 5, 4)
		var site *industryplan.StorageSiteError
		if !errors.As(err, &site) || site.ItemID != 1114 || site.MissingStations != slotsNeeded {
			t.Fatalf("大仓应报告完整的缺槽数与合同顺序中的第一个物品：%v", err)
		}
		if calls != 1 || len(req.Objects) != 0 || len(actual.Ports) != 0 {
			t.Fatalf("首次落位失败后仍尝试建塔或登记合同：查位 %d 次，塔 %d，回执 %d", calls, len(req.Objects), len(actual.Ports))
		}
	})
	if allocs > 32 {
		t.Fatalf("无塔位时分配次数随合同塔数膨胀：%.0f", allocs)
	}
}

// TestPackedReceivingReportsMissingSlotsAfterPlacement 职责：核对部分落位后的回执与缺槽；
// 使用：跨越塔尾再回到塔首的配槽回归；边界：整仓缺三座时每种货只缺两槽，按合同顺序处理并列。
func TestPackedReceivingReportsMissingSlotsAfterPlacement(t *testing.T) {
	receipts := []warehouseReceipt{
		{item: 1114, slots: 3, ports: []industryplan.Port{{ItemID: 1114, Kind: "storage"}}},
		{item: 1122, slots: 3},
		{item: 1101, slots: 2},
	}
	req, actual := Request{}, industryplan.PlanetActual{}
	input := ProductionRequest{Options: ProductionOptions{Setting: build.Setting{RequestStationWarpers: true}}}
	calls := 0
	err := appendPackedReceiving(t.Context(), &req, input, &actual, func(context.Context) (Position, bool) {
		calls++
		return Position{Longitude: float64(calls)}, calls == 1
	}, receipts, 3, 2)
	var site *industryplan.StorageSiteError
	if !errors.As(err, &site) || site.ItemID != 1114 || site.MissingStations != 2 ||
		!strings.Contains(err.Error(), "缺少 3 座可施工塔位") {
		t.Fatalf("部分布塔后应按实际前缀计算缺槽：%v", err)
	}
	if calls != 2 || len(req.Objects) != 1 || len(actual.Ports) != 0 {
		t.Fatalf("部分布塔不可登记完整合同：查位 %d 次，塔 %d，回执 %d", calls, len(req.Objects), len(actual.Ports))
	}
	object := req.Objects[0]
	p := object.Building.Parameters
	if object.First.Longitude != 1 || p[0] != 1114 || p[6] != 1210 || p[12] != 1122 || p[18] != 0 || p[24] != 0 {
		t.Fatalf("已建塔未按原轮转顺序落位或保留翘曲器槽：%v", p[:30])
	}
}
