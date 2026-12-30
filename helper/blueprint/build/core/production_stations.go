package build

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/contract"
	"DysonSphereBox/helper/blueprint/build/shared/stationlayout"
)

// productionStationsKind 是按配方分配就地供需塔的布局候选，每个单元先独立接线，再以刚体落到许可纬带。
const productionStationsKind = "production-stations"

// assembleProductionStations 按塔的十二个真实带口切分同配方的容量行。沿用共用库存、路由和端口验证，
// 各单元之间只通过同一星球的实际供需塔交换物料，完整流图在编码前重新核对。
func (b *builder) assembleProductionStations(ctx context.Context, input *PreparedInput, config contract.StationConfig, spec StationCandidateSpec) error {
	req := input.request
	recovery := len(req.Plan.Leftovers) > 0
	if b.setting.EnableIntermediateBuffer || recovery && spec.Kind != recoveryStationsKind || len(req.productions) < 2 ||
		req.SurfaceLayout != nil && req.SurfaceLayout.polarRoot || needsByproductPriority(req.Plan, b.flowGraph, input.dataset) {
		return &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "独立工序塔需要可独立落位的生产模块"}
	}
	recycle, err := denseBlackboxHasMachineRecycle(req.productions, input.dataset)
	if err != nil {
		return err
	}
	if recycle {
		return &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "工序塔未覆盖本地回流优先网络"}
	}
	prepared, err := prepareStationLayoutInput(ctx, req, input.dataset, b.setting, b.flowGraph)
	if err != nil {
		return err
	}
	if stackFieldsEnabled(ctx) && !prepareStackFieldRows(ctx, &prepared, req.productions, req.Setting) {
		return stackFieldError("在成品单层带限制下没有可压缩的进料分行")
	}
	if recovery {
		ctx, err = b.configureRecoveryStations(ctx, req, &prepared)
		if err != nil {
			return err
		}
	}
	stock := planLocalStationStock(ctx, req, &prepared)
	plan, err := stationlayout.PlanField(ctx, prepared, config)
	if err != nil {
		return err
	}
	if err := stationlayout.Validate(ctx, prepared, plan, config); err != nil {
		return err
	}
	b.denseSpatial = true
	rows, routes, err := b.assembleDenseStationRows(ctx, prepared, req.productions, plan, config, spec.MaxSpan, false)
	if err != nil {
		return err
	}
	rows, localStart, err := stock.prepare(rows, routes)
	if err != nil {
		return err
	}
	if b.policy.colliderBanks {
		formed := 0
		for _, row := range rows {
			if row.line.info.MachineID != 2310 {
				continue
			}
			if !row.line.shortAxisRack || len(row.line.inputs) != 3 || len(row.line.outputs) != 1 {
				return colliderBankError("分行未取得四条独立轨")
			}
			formed += len(row.line.machines)
		}
		if formed == 0 {
			return colliderBankError("没有实体对撞机容量行")
		}
	}
	units := make([]denseSpatialUnit, 0, len(rows))
	// 产线记录已完整登记在 machineLines，存活实体按模块重新排列，全部引用继续指向原对象。
	b.all, b.machineLines = nil, nil
	b.coaterLinks = make(map[int][]*placed)
	type moduleKey struct {
		owner  int
		counts [12]int
	}
	var lastKey moduleKey
	var lastModule *finalizationEvidence
	area, short := 0., 0.
	for begin := 0; begin < len(rows); {
		if err := ctx.Err(); err != nil {
			return err
		}
		last := begin + 1
		ports := recoveryStationPorts(rows[begin], routes)
		owner := rows[begin].line.machines[0].owner
		limit := 12
		returning := recovery && len(b.stationLeftoverKinds(owner)) > 0
		if recovery && !returning && b.policy.density == densityDense && b.setting.DisableVerticalBelts {
			// 无独立回收引线时，限坡需为跨面的长坡保留每面一个转向口。
			limit -= 4
		}
		for last < localStart && rows[last].line.machines[0].owner == owner && ports+recoveryStationPorts(rows[last], routes) <= limit {
			ports += recoveryStationPorts(rows[last], routes)
			last++
		}
		localCtx := ctx
		if begin == localStart {
			last = len(rows)
			localCtx = context.WithValue(ctx, stockLocalKey{}, stock.item)
			returning = true
		}
		if last-begin > 12 {
			return stockError("排过多")
		}
		key := moduleKey{owner: owner}
		for i, row := range rows[begin:last] {
			key.counts[i] = len(row.line.machines)
		}
		var module *builder
		// 同样的机器行可能恰好跨过余料区间末端，带有回收边的工序不能按机器数复用端点。
		if !returning && lastModule != nil && key == lastKey {
			// 同一配方、容量组及策略下的局部端口和带路相同。每个实例重新绑定整张实体关系图。
			module = lastModule.validationView(newFinalizationCloner())
		} else {
			module, err = b.buildProductionStationBlock(localCtx, rows[begin:last], routes, config)
			if err != nil {
				return err
			}
			if !returning {
				lastKey = key
				lastModule = captureFinalizationEvidence(&builder{all: module.all, machineLines: module.machineLines, stationLinks: module.stationLinks, stationLeftovers: module.stationLeftovers}, newFinalizationCloner())
			}
		}
		b.machineLines = append(b.machineLines, module.machineLines...)
		b.stationLinks = append(b.stationLinks, module.stationLinks...)
		b.stationLeftovers = append(b.stationLeftovers, module.stationLeftovers...)
		for _, l := range module.machineLines {
			if l.coaterInput != nil {
				item := productionSprayItem(l.info)
				b.coaterLinks[item] = append(b.coaterLinks[item], l.coaterInput)
			}
		}
		block := denseSpatialUnit{entities: module.all}
		lo, hi := bounds(block.entities)
		width, height := math.Ceil(hi.x)-math.Floor(lo.x)+1, math.Ceil(hi.y)-math.Floor(lo.y)+1
		area += (width + 2) * (height + 2)
		short = math.Max(short, math.Min(width, height))
		units = append(units, block)
		b.all = append(b.all, block.entities...)
		begin = last
	}
	if stackFieldsEnabled(ctx) && !hasStackFieldLink(b.stationLinks) {
		return stackFieldError("局部跨距限制后没有减掉进料层级的真实塔口")
	}
	if len(units) == 0 {
		return &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "工序塔缺少可放置的真实产线"}
	}
	height := math.Max(short+2, math.Ceil(math.Sqrt(area)*1.15))
	if stackFieldColumns(ctx) || colliderBankSide(ctx) || colliderCorridorStyle(ctx) == 3 {
		// 同侧纵列使用现有纬带允许的更多高度，减少把相同宽模块铺成长条。
		height = math.Max(height, math.Ceil(math.Sqrt(area)*1.55))
	}
	if recovery {
		height = b.recoveryStationHeight(area, short)
	}
	if err := b.packProductionStations(ctx, units, height); err != nil {
		return err
	}
	b.zones = make([]Zone, 0, len(plan.Zones))
	for _, zone := range plan.Zones {
		b.zones = append(b.zones, zoneFromLayout(zone.Zone))
	}
	if req.SurfaceLayout != nil {
		return b.completeConnectedSurfacePower(ctx, req)
	}
	if err := b.completeBoundaryFlowMonitors(ctx, req.Mode); err != nil {
		return err
	}
	return b.completeConnectedPower(ctx)
}

// buildProductionStationBlock 仅在本模块的真实占位上搜索短带，保留每行的机型、配方、容量和全厂生产归属。
func (b *builder) buildProductionStationBlock(ctx context.Context, group []*denseStationRow, allRoutes []denseStationRoute, config contract.StationConfig) (*builder, error) {
	local, err := b.newCandidateBuilder()
	if err != nil {
		return nil, err
	}
	local.generationCtx, local.flowGraph = ctx, b.flowGraph
	local.denseSpatial, local.warperStock = true, b.warperStock
	local.logistics = newLogisticsSummary(*b.flowGraph, b.setting)
	rows := make([]*denseStationRow, 0, len(group))
	var routes []denseStationRoute
	for _, original := range group {
		row := *original
		row.routes = make([]int, 0, len(original.routes))
		for _, id := range original.routes {
			route := allRoutes[id]
			route.row = &row
			row.routes = append(row.routes, len(routes))
			routes = append(routes, route)
		}
		rows = append(rows, &row)
		local.all = append(local.all, row.entities...)
		local.machineLines = append(local.machineLines, row.line)
	}
	var towers []denseStationTower
	item, _ := ctx.Value(stockLocalKey{}).(int)
	inventory := stationInventory{config.ItemSlots, b.warperStock}
	if item > 0 {
		towers, err = stationStockTower(item, routes, inventory)
	} else {
		towers, err = planDenseStationTowers(ctx, rows, routes, inventory)
	}
	if err != nil {
		return nil, err
	}
	if len(towers) == 1 {
		if err := local.placeProductionStationRows(ctx, rows, towers, config); err != nil {
			return nil, err
		}
	} else if err := local.placeDenseStationField(ctx, rows, routes, towers, config, StationFieldPacking{}); err != nil {
		return nil, err
	}
	if colliderCorridorStyle(ctx) != 0 {
		for _, tower := range towers {
			tower.tower.record.Parameters[328] = 1 // 本候选显式锁定单件，科技进度也不增加包内数量。
		}
	}
	if recoveryStationField(ctx) && len(b.stationLeftoverKinds(group[0].line.machines[0].owner)) > 0 {
		// 已建塔的链接只作为累计份额前缀，局部装配追加到独立切片，禁止改写既有记录。
		n := len(b.stationLinks)
		local.stationLinks = b.stationLinks[:n:n]
	}
	linkBegin := len(local.stationLinks)
	if err := local.connectDenseStationField(ctx, rows, routes, towers, config); err != nil {
		return nil, err
	}
	local.stationLinks = local.stationLinks[linkBegin:]
	return local, nil
}

// placeProductionStationRows 把单塔的同配方产线排在塔两侧，原料和出货头都朝向塔。
// 行间留出实际带路，逐组核对塔体、机器、分拣器和端口净空，无需在大厂全图扫描落点。
func (b *builder) placeProductionStationRows(ctx context.Context, rows []*denseStationRow, towers []denseStationTower, config contract.StationConfig) error {
	type bankRow struct {
		lo, hi vector
		height float64
		side   int
	}
	recovery := recoveryStationField(ctx)
	gap := 2.
	if recovery {
		gap = 1
	}
	item, _ := ctx.Value(stockLocalKey{}).(int)
	frames := make([]bankRow, len(rows))
	heights := [2]float64{}
	for i, row := range rows {
		side := 0
		// 单配方奇数排集中在同一面。跨配方的闭环塔需同时放下两类机器，以两面高度平衡降低纬向跨度。
		if !(recovery && item == 0 && len(rows)%2 == 1) && !stackFieldColumns(ctx) && !colliderBankSide(ctx) && heights[1] < heights[0] {
			side = 1
		}
		if side == 1 {
			rotatePlacedQuarter(row.entities, 2)
			row.turns = 2
		}
		lo, hi := bounds(row.entities)
		h := math.Ceil(hi.y) - math.Floor(lo.y) + 1
		frames[i] = bankRow{lo, hi, h, side}
		heights[side] += h + gap
	}
	b.owner = -1
	tower := b.createStation(vector{}, towers[0].items, config)
	towers[0].tower = tower
	if item > 0 {
		// 同一实物塔只有唯一仓储槽。生成入口和过滤出口之前撤掉塔间供需，端口方向由实际带路决定。
		for i, k := range towers[0].items {
			if k.id == item {
				tower.record.Parameters[i*6+1] = 0
			}
		}
	}
	for slot := 0; slot < 12; slot++ {
		tower.record.Parameters[192+slot*4], tower.record.Parameters[193+slot*4] = 0, 0
	}
	packing := &packingIndex{dense: b.policy.density == densityDense, cells: map[[3]int][]int{}}
	guard, err := b.denseStationTowerContour(ctx, tower)
	if err != nil {
		return err
	}
	packing.register(guard, 0, 0)
	next := [2]float64{-math.Floor((heights[0] - gap) / 2), -math.Floor((heights[1] - gap) / 2)}
	for i, row := range rows {
		f := frames[i]
		contour, err := b.denseSpatialContour(ctx, denseSpatialUnit{entities: row.entities}, row.turns)
		if err != nil {
			return err
		}
		y := next[f.side] - math.Floor(f.lo.y)
		next[f.side] += f.height + gap
		placedRow := false
		minimumSetback := 6.
		if recovery && b.policy.density == densityStandard {
			minimumSetback = 5
		}
		if stackFieldColumns(ctx) {
			minimumSetback = 4
		}
		for setback := minimumSetback; setback <= 14; setback++ {
			x := setback - math.Floor(f.lo.x)
			if f.side == 1 {
				x = -setback - math.Ceil(f.hi.x)
			}
			if !packing.fits(ctx, contour, x, y) {
				continue
			}
			shift(row.entities, x, y, 0)
			packing.register(contour, x, y)
			placedRow = true
			break
		}
		if !placedRow {
			return &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "独立工序塔两侧没有满足净空的产线位置"}
		}
	}
	// 现有塔路由以非负本地格建立网格预算，平移整个已装配单元保留端口和实体引用。
	lo, _ := bounds(b.all)
	shift(b.all, -math.Floor(lo.x), -math.Floor(lo.y), 0)
	return nil
}
