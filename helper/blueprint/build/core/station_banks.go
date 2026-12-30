package build

// 文件职责：装配普通单进单出物流塔的定长容量组。每组独立进料，同侧双排按毛流共享真实出货。
// 使用：塔候选短路径。边界：保留旧候选和既有物料终检，本模块不进行全场寻路或改变带档、产量、请求纬带。

import (
	"context"
	"math"
	"sort"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/contract"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// stationBanksKind 职责：标识固定容量组候选；使用：塔候选枚举及装配；边界：不参与其它候选的精修。
const stationBanksKind = "station-banks"

// stationBanksFieldKind 职责：按两侧可用宽度分配机器。使用：大型单工序熔炉。边界：和等长整塔分别验证，失败保留等长候选。
const stationBanksFieldKind = "station-banks-field"

// stationBankLayout 职责：绑定一座塔的进料类型、列距和分组。使用：单塔装配一次读取。边界：叠层进料不参与错位整排。
type stationBankLayout struct {
	// stacked 表示使用已验证的叠层进料端口。
	stacked bool
	// compact 表示采用相向的内收式机排。
	compact bool
	// fixedSides 保留已经按方向分配好的四条独立供料带。
	fixedSides bool
}

// stationBankRow 职责：绑定真实生产行的独立供料与出货份额；使用：组合与装配；边界：保留配置毛流的出货上限。
type stationBankRow struct {
	// row 绑定已拆分的机器数和配方槽。
	row *transportRow
	// input 与 output 保留本行的规范份额和真实路线身份。
	input, output *transportRoute
	// maximum 是本行所有机器的配置满负荷净出货上界。
	maximum materialRate
}

// stationBanksPlan 职责：区分单塔与独立整塔候选。使用：枚举和实际建造共用资格。边界：旧单塔资格优先保留。
func stationBanksPlan(input *PreparedInput) (int, bool) {
	req := input.request
	if input.graph == nil || input.policy.separateBelts || len(req.productions) != 1 || len(input.graph.Edges) != 2 ||
		req.Setting.UseMixed || req.Setting.EnableIntermediateBuffer || req.Setting.EnableFlowMonitor {
		return 0, false
	}
	if !stationCellSurfaceAvailable(input) && !singleBandStationField(input) {
		return 0, false
	}
	p := req.productions[0]
	recipe, err := datasetRecipeForProduction(input.dataset, p)
	if err != nil || (p.MachineType != 1 && p.MachineType != 2) || !densePairRecipe(p, recipe) || !densePairPortsSupported(p, recipe, req.Setting) || p.Capacity == nil {
		return 0, false
	}
	counts, err := layoutLineCounts(p, recipe, req.Setting, densityStandard)
	if err != nil || len(counts) < 2 {
		return 0, false
	}
	if len(counts) > 4 {
		return repeatedStationCount(input, recipe, len(counts))
	}
	if !stationCellSurfaceAvailable(input) {
		return 0, false
	}
	fullOutput := p.facts.ConfiguredGrossOutputs[recipe.Results[0]]
	if !exact.IsPositive(fullOutput) || p.MachineCount <= 0 {
		return 0, false
	}
	rows := make([]stationBankRow, len(counts))
	for i, count := range counts {
		rows[i].maximum = exact.MustQuo(exact.Mul(fullOutput, exact.Int(int64(count))), exact.Int(int64(p.MachineCount)))
	}
	capacity, err := transport.BeltCapacityRat(req.Setting.BeltLv)
	return 1, err == nil && len(pairStationBanks(rows, capacity)) <= 2
}

// pairStationBanks 职责：用最大组和最小组优先配对；使用：单塔支持的两个相对面；边界：每组至多两排，超容量保留独立输出。
func pairStationBanks(rows []stationBankRow, capacity materialRate) [][]stationBankRow {
	ordered := append([]stationBankRow(nil), rows...)
	sort.SliceStable(ordered, func(i, j int) bool { return exact.Cmp(ordered[i].maximum, ordered[j].maximum) > 0 })
	var banks [][]stationBankRow
	for len(ordered) > 0 {
		first, last := ordered[0], len(ordered)-1
		bank := []stationBankRow{first}
		if last > 0 && exact.Cmp(exact.Add(first.maximum, ordered[last].maximum), capacity) <= 0 {
			bank = append(bank, ordered[last])
			ordered = ordered[:last]
		}
		banks = append(banks, bank)
		ordered = ordered[1:]
	}
	return banks
}

// assembleStationBanks 职责：挂接专用普通塔几何并保留公共黑盒终检；使用：单候选装配入口；边界：失败由既有候选接续。
func (b *builder) assembleStationBanks(ctx context.Context, input *PreparedInput, config contract.StationConfig, kind string) error {
	stacked, field := kind == stationBanksStackInputsKind, kind == stationBanksFieldKind
	towers, eligible := 0, false
	if stacked {
		eligible = stationBankStackInputsEligible(input)
	} else {
		towers, eligible = stationBanksPlan(input)
	}
	if !eligible || field && (towers < 2 || !singleBandStationField(input)) {
		return &blueprint.Error{Code: "GEN_E_PORT_UNVERIFIED", Message: "当前请求不具备物流塔独立容量组资格"}
	}
	policy := *b.policy
	policy.groundRowGeometry = true
	policy.reserveStationCorners = field && input.request.Density == densityDense
	policy.records = recordStationBlackbox
	policy.logistics = logisticsFinalization{validateConnectedRoutes: true, validateSelfSprays: true, validateEdgeConservation: true}
	b.policy = &policy
	b.denseSpatial = true // 独立带可直达真实塔带头，碰撞规则仍按普通密度选择。
	// 固定端口终检按真实供需路线逐排验收。多塔依次提交各自的完整份额，跨塔不得借用料带。
	layout := stationBankLayout{stacked: stacked, compact: field || towers > 1 && b.policy.density == densityDense, fixedSides: field}
	routeBegin := 0
	b.directBoundaryUnits = func(ctx context.Context, rows []*transportRow) ([]denseSpatialUnit, error) {
		routes := b.transportRoutes[routeBegin:]
		routeBegin = len(b.transportRoutes)
		return b.buildStationBanks(ctx, rows, routes, config, layout)
	}
	if field {
		return b.assembleFittedBanks(ctx, input, config, towers)
	}
	if towers > 1 {
		return b.assembleRepeatedStation(ctx, input, config, towers)
	}
	var rows []*transportRow
	var err error
	if stacked {
		rows, err = b.planStationBankTransport(input, input.stationBanks.counts)
	} else {
		rows, err = b.planTransportRows(ctx, input.request, input.dataset)
	}
	if err != nil {
		return err
	}
	units, err := b.directBoundaryUnits(ctx, rows)
	if err != nil {
		return err
	}
	return b.placeStationCellOnSurface(ctx, input, units)
}

// buildStationBanks 职责：把已有分行和规范份额装成一个固定塔块；使用：普通单工序直连接驳；边界：不改变任何份额或机器数。
func (b *builder) buildStationBanks(ctx context.Context, rows []*transportRow, routes []*transportRoute, config contract.StationConfig, layout stationBankLayout) ([]denseSpatialUnit, error) {
	stacked, compact := layout.stacked, layout.compact
	capacity := b.logistics.beltCapacity
	if len(rows) == 0 || !stacked && len(rows) < 2 || len(rows) > 4 || len(routes) != 2*len(rows) {
		return nil, &blueprint.Error{Code: "GEN_E_PORT_UNVERIFIED", Message: "固定塔容量组仅接受每排独立的一进一出份额"}
	}
	inputItem, outputItem := rows[0].recipe.Items[0], rows[0].recipe.Results[0]
	inputs := make(map[*transportRow]*transportRoute, len(rows))
	for _, route := range routes {
		if route.from == nil && route.to != nil && route.edge.ItemID == inputItem && route.inputRole == recipeInputRole {
			if inputs[route.to] != nil {
				return nil, &blueprint.Error{Code: "GEN_E_PORT_UNVERIFIED", Message: "固定塔容量组不能合并独立输入份额"}
			}
			inputs[route.to] = route
		}
	}
	groups := make([]stationBankRow, 0, len(rows))
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		in := inputs[row]
		fullInput := exact.MustQuo(exact.Mul(row.info.facts.ConfiguredGrossInputs[inputItem], exact.Int(int64(row.count))), exact.Int(int64(row.info.MachineCount)))
		if in == nil || !exact.IsPositive(in.rate) || !exact.IsPositive(fullInput) || exact.Cmp(in.rate, fullInput) > 0 || !stacked && exact.Cmp(fullInput, capacity) > 0 || len(row.outputs) != 1 || row.outputs[0].edge.ItemID != outputItem {
			return nil, &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: "单个容量组没有独立且覆盖满负荷的物流塔进出"}
		}
		out := row.outputs[0]
		maximum, err := b.stationOutputMaximum(out)
		if err != nil {
			return nil, err
		}
		groups = append(groups, stationBankRow{row, in, out, maximum})
	}
	var banks [][]stationBankRow
	if layout.fixedSides {
		if len(groups) != 4 || exact.Cmp(exact.Add(groups[0].maximum, groups[1].maximum), capacity) > 0 || exact.Cmp(exact.Add(groups[2].maximum, groups[3].maximum), capacity) > 0 {
			return nil, &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: "外缘缩排后的同侧满负荷出料超过单带能力"}
		}
		banks = [][]stationBankRow{groups[:2], groups[2:]}
	} else {
		banks = pairStationBanks(groups, capacity)
	}
	if len(banks) > 2 {
		return nil, &blueprint.Error{Code: "GEN_I_DENSITY_EQUIVALENT", Message: "独立出口多于两面，保留通用塔候选"}
	}
	facts, err := loadAssemblyFacts()
	if err != nil {
		return nil, err
	}
	conf := facts.geometry[rows[0].info.MachineType]
	b.owner = -1
	begin := len(b.all)
	tower := b.createStation(vector{}, []stationItem{{id: inputItem}, {id: outputItem, provide: true}}, config)
	for slot := 0; slot < 12; slot++ {
		tower.record.Parameters[192+slot*4], tower.record.Parameters[193+slot*4] = 0, 0
	}
	if stacked {
		tower.record.Parameters[328] = int32(b.setting.StationInputPilerLevel)
	}
	for i, bank := range banks {
		if err := b.buildStationBank(bank, tower, conf, i*2, stacked, compact); err != nil {
			return nil, err
		}
	}
	return []denseSpatialUnit{{entities: b.all[begin:]}}, nil
}

// buildStationBank 职责：装一侧同料生产排及其向塔的短接；使用：单侧一排或共用中间出货带的两排；边界：北侧、南侧原料永远物理分离。
func (b *builder) buildStationBank(bank []stationBankRow, tower *placed, conf geometry, turns int, stacked, compact bool) error {
	begin := len(b.all)
	row := bank[0].row
	rail, err := b.stationRailGeometry(row.info.MachineType, conf, compact)
	if err != nil {
		return err
	}
	outer := denseStationOuter(vector{}, 10)
	step := b.standardTrackStep()
	outputSlots, counts := []int{0}, []int{row.count}
	if len(bank) == 2 {
		slot := 2
		if rail.halfGrid {
			// 半格机距下采用相邻的两个真实出口，避免相邻两列在同一带点交叠。
			slot = 1
		}
		outputSlots, counts = append(outputSlots, slot), append(counts, bank[1].row.count)
	}
	b.owner = -1
	product, productAnchors := rail.track(b, int(conf.Start), outer.x, 0, step, outputSlots, counts)
	reverse(product)
	for side, group := range bank {
		r := group.row
		north := side == 1
		machineY, feedY, slot := -(conf.Top + 1), -(conf.Top + conf.Bottom + 2), 9
		if north {
			machineY, feedY, slot = conf.Bottom+1, conf.Bottom+conf.Top+2, 11
		}
		machineY -= math.Copysign(rail.inset, machineY)
		feedY -= math.Copysign(2*rail.inset, feedY)
		feed, feedAnchors := rail.track(b, int(conf.Start), outer.x, feedY, step, []int{1}, []int{r.count})
		machineStart := len(b.all)
		b.owner = r.owner
		l := &line{recipe: r.recipe, info: r.info, inputs: [][]*placed{feed}, outputs: [][]*placed{product}, output: product}
		for i := 0; i < r.count; i++ {
			machine := b.make(r.info.MachineID, outer.x+math.Floor(conf.Left+conf.Start)+rail.column(i), machineY, 0)
			if len(bank) == 2 {
				machine.densityPattern = "paired-rows"
			} else if r.count == 1 {
				machine.densityPattern = "single-machine"
			} else {
				machine.densityPattern = "single-row"
			}
			machine.record.RecipeID, machine.record.Yaw, machine.record.Yaw2 = int16(r.info.RecipeID), conf.Yaw, conf.Yaw
			machine.record.InputToSlot = 0
			machine.record.Parameters = []int32{int32(max(0, r.info.ProductionMode))}
			l.machines = append(l.machines, machine)
			input := b.addMachineInserterArm(machine, feedAnchors[0][i], machineInserterPort{top: north, reach: 1}, conf, 1, false, 0)
			output := b.addMachineInserterArm(machine, productAnchors[side][i], machineInserterPort{top: !north, reach: 1}, conf, outputSlots[side], true, 0)
			// 产生带点时已按半格内收，分拣器外端必须落在对应真实带点的中心线上。
			input.a.y, output.b.y = feedAnchors[0][i].a.y, productAnchors[side][i].a.y
		}
		l.all = append([]*placed(nil), b.all[machineStart:]...)
		if err := validateLineMachineInserters(l, b.setting); err != nil {
			return err
		}
		r.line, r.inputs[r.recipe.Items[0]] = l, feed[0]
		b.machineLines = append(b.machineLines, l)
		b.owner = -1
		slotOuter := denseStationOuter(vector{}, slot)
		points := rail.lead(slotOuter, feed[0].a, step)
		lead := b.byPath(points[:len(points)-1])
		connect(lead[len(lead)-1], feed[0])
		group.input.start, group.input.end, group.input.boundary = lead[0], feed[0], tower
		group.input.path = append(lead, feed[0])
		group.input.sharedPath = append([]*placed(nil), feed[1:]...)
		group.input.start.record.Parameters = []int32{int32(group.input.edge.ItemID), beltRateLabel(group.input.rate)}
	}
	rotatePlacedQuarter(b.all[begin:], turns)
	b.owner = -1
	for side, group := range bank {
		slot := []int{9, 11}[side]
		port := (slot + turns*3) % 12
		stock := 0
		for i := range 5 {
			if tower.record.Parameters[i*6] == int32(group.input.edge.ItemID) && tower.record.Parameters[i*6+1] == 2 {
				stock = i + 1
				break
			}
		}
		if stock == 0 {
			return &blueprint.Error{Code: "GEN_E_STATION_PORT", Message: "独立进料带缺少真实塔需求库存槽"}
		}
		b.connectStationRadialPort(tower, group.input.start, port, group.input.edge.ItemID, group.row.owner, group.input.rate, stock)
		if stacked {
			if err := b.bindStationStackInput(tower, port, group.input); err != nil {
				return err
			}
		}
	}
	var planned, maximum materialRate
	shared := &denseStationOutputGroup{item: bank[0].output.edge.ItemID, head: product[0], tower: tower, sources: map[*transportRow]bool{}}
	for _, group := range bank {
		route := group.output
		route.start, route.end, route.boundary = product[0], product[0], tower
		route.path, route.sharedPath = []*placed{product[0]}, append([]*placed(nil), product[1:]...)
		planned = exact.Add(planned, route.rate)
		maximum = exact.Add(maximum, group.maximum)
		shared.members = append(shared.members, route)
		shared.sources[group.row] = true
	}
	if len(bank) > 1 {
		if b.denseStationOutputs == nil {
			b.denseStationOutputs = &denseStationOutputPlan{byRoute: map[*transportRoute]*denseStationOutputGroup{}}
		}
		shared.planned, shared.maximum = planned, maximum
		b.denseStationOutputs.groups = append(b.denseStationOutputs.groups, shared)
		for _, route := range shared.members {
			b.denseStationOutputs.byRoute[route] = shared
		}
	}
	product[0].record.Parameters = []int32{int32(shared.item), beltRateLabel(planned)}
	b.connectStationRadialPort(tower, product[0], (10+turns*3)%12, shared.item, row.owner, planned, 0)
	return nil
}

// connectStationRadialPort 通过既有径向偏移连接真实塔槽。库存为 0 时入塔，否则从指定的一基库存槽供料。
func (b *builder) connectStationRadialPort(tower, head *placed, slot, item, owner int, rate materialRate, stock int) {
	output := stock == 0
	path := b.byPath(denseStationInner(tower.a, slot))
	tail := path[len(path)-1]
	tail.record.Parameters = []int32{int32(item), 0}
	base := 192 + 4*slot
	if output {
		connect(head, path[0])
		tail.output, tail.record.OutputToSlot = tower, int8(slot)
		tower.record.Parameters[base] = 2
	} else {
		reverse(path)
		connect(path[0], head)
		tail.input, tail.record.InputFromSlot = tower, int8(slot)
		tower.record.Parameters[base], tower.record.Parameters[base+1] = 1, int32(stock)
	}
	b.stationLinks = append(b.stationLinks, stationTransportLink{tower: tower, belt: tail, head: head, slot: slot, path: path, item: item, output: output, owner: owner, rate: rate})
}
