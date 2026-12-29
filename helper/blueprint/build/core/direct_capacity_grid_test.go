package build

// 文件职责：核实整排直连的适用范围、几何起点与运输容量。
// 使用：组合单工序量化事实与已授权的球面窗口。边界：不以单元测试代替真实成图、满载运力和坡度复核。

import (
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// directCapacityInput 职责：构造单线外供输入。使用：选择窗口与排序测试。边界：装配能力沿用直连夹具，不增加用户授权。
func directCapacityInput(n int) *PreparedInput {
	b, p, r := reserveFixture(n)
	b.policy.density = densityDense
	i := supplyWindowInput()
	i.request.Mode = 1
	i.request.Plan.MachineCount = n
	i.request.Plan.RawInputs = []quant.ItemRate{{ItemID: 10, RatePerMinute: float64(n) * 60}}
	i.request.productions = []productionLine{p}
	i.policy = b.policy
	i.graph = &quant.FlowGraph{Edges: []quant.FlowEdge{{FlowKind: "external-input", ItemID: 10}, {FlowKind: "target-output", ItemID: 20}}}
	i.dataset = &quant.Dataset{RecipeByID: map[int]int{p.RecipeID: 0}, Recipes: []quant.Recipe{r}}
	i.geometry.Strategy = "native-window"
	return i
}

// TestDirectCapacityScope 职责：验证试装门槛。使用：覆盖两个科技档和首窗授权。边界：喷涂、分带、复合工序和其他选区不能误入。
func TestDirectCapacityScope(t *testing.T) {
	for _, off := range []bool{false, true} {
		input := directCapacityInput(1024)
		input.request.Setting.DisableVerticalBelts = off
		if !input.preferDirectCapacityGrid() || !input.PreferAdjacentWindow() {
			t.Fatal("整排工厂未优先已授权窗口", off)
		}
	}
	for name, mutate := range map[string]func(*PreparedInput){
		"配送":   func(i *PreparedInput) { i.request.Mode = 2 },
		"非密铺":  func(i *PreparedInput) { i.request.Density = densityStandard },
		"未授权":  func(i *PreparedInput) { i.request.SurfaceLayout.ExpandAdjacent = false },
		"平面":   func(i *PreparedInput) { i.request.SurfaceLayout.Mode = "planar" },
		"极边":   func(i *PreparedInput) { i.request.SurfaceLayout.LatitudeZone = "equator-north" },
		"单带":   func(i *PreparedInput) { i.request.Plan.RawInputs[0].RatePerMinute = 1800 },
		"多工序":  func(i *PreparedInput) { i.request.productions = append(i.request.productions, productionLine{}) },
		"多原料":  func(i *PreparedInput) { i.dataset.Recipes[0].Items = []int{10, 11} },
		"多出口":  func(i *PreparedInput) { i.dataset.Recipes[0].Results = []int{20, 21} },
		"分带":   func(i *PreparedInput) { i.policy.separateBelts = true },
		"混带":   func(i *PreparedInput) { i.request.Setting.UseMixed = true },
		"缓存":   func(i *PreparedInput) { i.request.Setting.EnableIntermediateBuffer = true },
		"监测":   func(i *PreparedInput) { i.request.Setting.EnableFlowMonitor = true },
		"喷涂":   func(i *PreparedInput) { i.request.productions[0].IncreasePoints = 1 },
		"副产物边": func(i *PreparedInput) { i.graph.Edges = append(i.graph.Edges, quant.FlowEdge{FlowKind: "leftover"}) },
		"数量冲突": func(i *PreparedInput) { i.request.productions[0].MachineCount++ },
		"缺规范图": func(i *PreparedInput) { i.graph = nil },
	} {
		t.Run(name, func(t *testing.T) {
			i := directCapacityInput(2048)
			mutate(i)
			if i.preferDirectCapacityGrid() {
				t.Fatal("误入整排布局")
			}
		})
	}
	if directCapacityInput(1023).preferDirectCapacityGrid() || (*PreparedInput)(nil).preferDirectCapacityGrid() {
		t.Fatal("不足规模或空输入不得触发")
	}
}

// TestDirectCapacityFallback 职责：验证候选独立及去重。使用：检查首项和原有顺序。边界：非原生窗口不得重新排序。
func TestDirectCapacityFallback(t *testing.T) {
	i := directCapacityInput(2048)
	old := []ConnectedCandidateSpec{{Street: true, Limit: 32}, {Limit: 64, DenseSpan: 18, DenseOrder: 1}, {Limit: 96, DenseSpan: 32, LegacyInputs: true}}
	copyOld := slices.Clone(old)
	got := i.firstDirectCapacityGrid(old)
	if len(got) != len(old)+1 || !slices.Equal(got[1:], copyOld) || !slices.Equal(old, copyOld) {
		t.Fatal("旧候选被覆盖或未保留原有顺序")
	}
	target := old[1]
	target.SerialInputs, target.DenseSpan = true, 0
	if got[0] != target || !slices.Equal(i.firstDirectCapacityGrid(got), got) {
		t.Fatal("新增规格超出整排需要，或被重复登记")
	}
	i.geometry.Strategy = "strict"
	if !slices.Equal(i.firstDirectCapacityGrid(old), old) {
		t.Fatal("未进入原生窗口时不得重排")
	}
}

// TestDirectCapacityGroups 职责：检查机组分带后的余量与守恒。使用：构造等额双端毛流。边界：普通候选仍最多增加一排。
func TestDirectCapacityGroups(t *testing.T) {
	for _, n := range []int{512, 1024, 2048} {
		b, p, r := reserveFixture(n)
		b.logistics.beltCapacity = exact.Int(1800)
		b.policy.density = densityDense
		p.facts.SingleMachineGrossOutputs[20] = exact.Int(60)
		old := make([]int, (n+29)/30)
		for index := range old {
			old[index] = min(30, n-30*index)
		}
		sample := slices.Clone(old)
		if seen := b.preferDirectBeltGroups(p, r, old); len(seen) > len(old)+1 {
			t.Fatal("新策略泄漏给普通回退")
		}
		b.policy.connectedRows.capacityGrid = true
		got := b.preferDirectBeltGroups(p, r, old)
		total := 0
		for _, k := range got {
			if k < 1 || k > 28 {
				t.Fatal("非空分组或余量错误", got)
			}
			total += k
		}
		if total != n || len(got) != (n+27)/28 || !slices.Equal(sample, old) {
			t.Fatal("机器数或源分组改变", n, got)
		}
	}
}

// TestDirectCapacityOrigins 职责：检查整组同向旋转及列引导。使用：混合单元和边缘窗口。边界：引导只提供候选，不能决定落地。
func TestDirectCapacityOrigins(t *testing.T) {
	units := []denseSpatialUnit{distributorGridTestCell(0), distributorGridTestCell(2)}
	source, target := units[1].entities[0], units[1].entities[1]
	before, after := source.a, target.a
	alignDirectCapacityGrid(append(units, denseSpatialUnit{}))
	if source.a != before || target.a != after || units[1].row.quarterTurns != 2 {
		t.Fatal("发现非生产单元仍有部分旋转")
	}
	alignDirectCapacityGrid(units)
	alignDirectCapacityGrid(units)
	if source.a != after || target.a != before || source.output != target || units[1].row.quarterTurns != 0 {
		t.Fatal("手性、前后关系或旋转幂等性错误")
	}
	b := &builder{polarFrame: &densePolarFrame{height: 40, segments: 200, start: -19}}
	parts := make([]polarUnitOccupancy, 8)
	for i := range parts {
		parts[i] = polarUnitOccupancy{unit: distributorGridTestCell(0), low: vector{}, high: vector{22, 12, 0}}
	}
	origins := b.directCapacityOrigins(parts)
	if len(origins) != len(parts) {
		t.Fatal("缺少列引导")
	}
	for i, p := range origins {
		if p.x < 0 || p.y < 0 || p.y+12 > 39 || i > 0 && p == origins[i-1] {
			t.Fatal("引导越过窗口或失效", origins)
		}
	}
	if origins[0].x >= origins[len(origins)-1].x {
		t.Fatal("未按负载拆列")
	}
	parts[0].unit = denseSpatialUnit{}
	if b.directCapacityOrigins(parts) != nil {
		t.Fatal("空单元不能参与引导")
	}
	b.polarFrame.height = 10
	if b.directCapacityOrigins(parts[1:]) != nil {
		t.Fatal("不可容纳的行径直铺开")
	}
}

// TestDirectCapacityArrival 职责：核对接驳冲突评估。使用：同高自穿及分层交叉。边界：自穿增加代价，不阻断唯一接头。
func TestDirectCapacityArrival(t *testing.T) {
	end := &transportPathNode{point: vector{2, 0, 0}, parent: &transportPathNode{point: vector{1, 0, 0}, parent: &transportPathNode{point: vector{0, 0, 0}}}}
	ports := &conveyorIntent{suffixes: [][]vector{{{2, 0, 0}, {3, 0, 0}}, {{2, 0, 0}, {1, 0, 0}}, {{2, 0, 0}, {2, 1, 0}, {.5, 1, 0}, {.5, -1, 0}}}}
	if ports.directCapacityArrival(end, 0) >= conveyorCrossCost || ports.directCapacityArrival(end, 1) < conveyorOverlapCost || ports.directCapacityArrival(end, 2) < conveyorOverlapCost {
		t.Fatal("正接、反接或穿越未区分")
	}
	layer := ports.suffixes[2]
	layer[2].z, layer[3].z = 1, 1
	if !conveyorSegmentClear(layer, vector{}, vector{x: 1}) {
		t.Fatal("分层交叉不应视为同高穿越")
	}
	env := &transportEnvironment{densePorts: &denseRoutePortIndex{boundary: &denseBoundaryLayout{}, crossings: &conveyorOccupancy{}}}
	if env.directCapacityObstacles() != nil {
		t.Fatal("回退规格误用整排占位")
	}
	env.densePorts.boundary.capacityGrid = true
	if env.directCapacityObstacles() != env.densePorts.crossings {
		t.Fatal("未使用当前真实占位")
	}
}
