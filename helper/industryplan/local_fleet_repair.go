package industryplan

// 文件职责：按施工反馈提出本地运力修复分工。使用：实摆机位超额后分流外销或迁移工序。
// 边界：机位比例只用于选择试排量，新的分工仍需完整核验。

import (
	"errors"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// LocalFleetError 记录当前工地按实际塔位核算的无人机需求和机位。规划器用同一物料改派工序或货源，再次实摆。
// 机位预算超限只描述这份施工合同，不能用于推断全存档缺矿。
type LocalFleetError struct {
	ItemID     int
	Required   int
	Capacity   int
	Err        error
	OtherLoads []LocalFleetLoad
	// PeakInput、PeakOutput 是超额塔上主货物的本需、本供速率（件/分），整星下界退件无此证据。
	PeakInput, PeakOutput float64
	// PeakLoad 只计主货物在这座塔上的派机负荷，不能用共塔的总机位代替。
	PeakLoad float64
	// TowerFlows 仅含同一超限塔实接带口能完整解释的货流，不能将整塔压力记到单一货物。
	TowerFlows []LocalFleetFlow
	// FixedLoad 是同塔另有实测凭证、不会随制造块缩放的派机负荷。仍计入 Required。
	FixedLoad float64
	// RelayItem 是超额塔上占用机位最多的本需远供中继，只供同星配船重试，不改变分工退件货种。
	RelayItem int
	// DownstreamItemID 来自同次实摆对端需塔的带路出料，只用于提出替代迁移。
	DownstreamItemID int
	// SharedFactoryBlock 记录同次实摆中另一座收发共塔已核实的制造父块，仅供矿源分流时试迁，无法精确归属时留空。
	SharedFactoryBlock string
}

// LocalFleetFlow 职责：保存超限塔某个实际带口的有向货流和独立派机负荷。
// 使用：核对同一制造块是否同时承担这批收发。边界：只供试排拆分，不改变单货分工退件。
type LocalFleetFlow struct {
	ItemID int
	Rate   float64 // 本供为正，本需为负，单位件/分钟。
	Load   float64 // 当前带口在真实塔距下的占机量，尚未取整。
}

// LocalFleetLoad 记录本次实摆中其余供需两端都独立超限的货物，机位容量沿用同一份塔站回执。
type LocalFleetLoad struct {
	ItemID, Required int
}

// SharedOutputItem 识别实摆需塔上比主进料更占机位的共塔出料。
// 仅在每条带口都能回算、移走该出料可让其余负荷落回机位内时，给出试迁下游的货种。
// 这是分工候选线索，不表示出料本身无法派机，也不等于迁厂后一定能消除缺口。
func (e *LocalFleetError) SharedOutputItem() int {
	if peak, _ := e.sharedFleetRate(); peak >= 0 || e.FixedLoad != 0 {
		return 0
	}
	var total float64
	item, load := 0, e.PeakLoad
	for _, flow := range e.TowerFlows {
		total += flow.Load
		if flow.Rate > 0 && flow.Load > load {
			item, load = flow.ItemID, flow.Load
		}
	}
	if total-load > float64(e.Capacity-1) {
		return 0
	}
	return item
}

// SharedMineOutput 识别本地矿料还要进口补足、出料和进料共用机位的制造塔。
// 使用：专用中继重排与分工报价共用。边界：两个带口均须单独可派机，且整塔负荷须可回算。
func (e *LocalFleetError) SharedMineOutput(site PlanetPlan) int {
	if e.FixedLoad != 0 || len(e.TowerFlows) != 2 || len(e.OtherLoads) != 0 || len(site.Mines) == 0 {
		return 0
	}
	peak, _ := e.sharedFleetRate()
	if peak >= 0 || !e.mixedMineFeed(site) {
		return 0
	}
	for _, flow := range e.TowerFlows {
		if flow.Rate > 0 {
			return flow.ItemID
		}
	}
	return 0
}

// mixedMineFeed 按矿区和进料量识别本星矿料不足一块的工地，不传递实测机位结论。
func (e *LocalFleetError) mixedMineFeed(site PlanetPlan) bool {
	mined, exported, _ := e.mineExports(site)
	return significant(mined) && !significant(exported) && significant(e.PeakInput-mined)
}

// alternateProducer 保留原矿区的制造块，另选一处同样缺进料且向外供货的同规格工序。
// 使用：把它调往普通迁厂已选定的消费星，同时迁走原星的下游。边界：只选一块，重算矿源和物流后才能采用。
func (e *LocalFleetError) alternateProducer(before, single assignment, book Result, source PlanetPlan, item int, consumer int64) (string, int64) {
	hint := measuredFleetBlock(source, e)
	if hint == nil || len(hint.blocks) != 1 || !significant(factoryHostBalance(source)[item]) {
		return "", 0
	}
	block := hint.blocks[0]
	to := single.moves[block]
	if before.changed[block] || !single.changed[block] || to == 0 || to == source.PlanetID || to == consumer {
		return "", 0
	}
	seed := source.Plan.Productions[slices.Index(source.BlockIDs, block)]
	var best string
	var surplus float64
	for _, site := range book.Planets {
		if site.PlanetID == source.PlanetID || site.PlanetID == consumer || site.PlanetID == to ||
			len(site.Plan.Productions) != len(site.BlockIDs) || !e.mixedMineFeed(site) {
			continue
		}
		for i, row := range site.Plan.Productions {
			id := site.BlockIDs[i]
			if id == "" || single.changed[id] || row.RecipeID != seed.RecipeID || row.MainItemID != seed.MainItemID ||
				row.MachineID != seed.MachineID || row.MachineCount != seed.MachineCount || row.ProliferatorMode != seed.ProliferatorMode ||
				row.IncreasePoints != seed.IncreasePoints || !hint.matchesSharedFlows(row, 1) {
				continue
			}
			// 优先转移外销余量大的同型块，减少需由其他星回补的本地消费。
			if rate := factoryHostBalance(site)[item]; significant(rate) && (rate > surplus || rate == surplus && id < best) {
				best, surplus = id, rate
			}
		}
	}
	return best, to
}

// keepsFactoryMoves 在重算燃料后逐一核对本轮新迁出的块，避免尾块消失或承接星被重新选址。
func (policy assignment) keepsFactoryMoves(before assignment, book Result) bool {
	for block, moved := range policy.changed {
		if !moved || before.changed[block] {
			continue
		}
		to := policy.moves[block]
		if to == 0 || !slices.ContainsFunc(book.Planets, func(p PlanetPlan) bool {
			return p.PlanetID == to && slices.Contains(p.BlockIDs, block)
		}) {
			return false
		}
	}
	return true
}

// moveDownstream 在普通修复已选中迁厂时，另试迁走共塔出料的最大净消费者。
// 普通出料就近接驳。混合矿源须有同规格块承接迁移，以分塔布局复核增加的外销量。
func (e *LocalFleetError) moveDownstream(before, single assignment, book Result, from int64, planets map[int64]Planet, hosts []int64) (assignment, string) {
	if before.retainedWorksites || before.completeMeasuredPower || before.completeFeedback || len(single.changed) <= len(before.changed) {
		return single, ""
	}
	item := e.DownstreamItemID
	var source PlanetPlan
	if item == 0 && e.PeakInput > 0 {
		if i := slices.IndexFunc(book.Planets, func(p PlanetPlan) bool { return p.PlanetID == from }); i >= 0 {
			source = book.Planets[i]
			item = e.SharedMineOutput(source)
		}
	}
	if item <= 0 || item == e.ItemID {
		return single, ""
	}
	next, block := moveFactoryBlock(before, book, from, planets, hosts, func(line quant.Production) float64 {
		return recipeItemRate(line.Inputs, item) - recipeItemRate(line.Outputs, item)
	})
	if block == "" || single.changed[block] {
		return single, ""
	}
	if e.DownstreamItemID != 0 {
		next.nearbyExportSite = from
		return next, block
	}
	peer, to := e.alternateProducer(before, single, book, source, item, next.moves[block])
	if peer == "" {
		return single, ""
	}
	next.moves[peer], next.changed[peer] = to, true
	next.splitFreightSite = from
	return next, block
}

// combineFleetLoads 将同一工地实测的多种机位缺口合成一份优先候选。只改可分流或可迁出的货物，原有单项后备保留。
func (e *LocalFleetError) combineFleetLoads(policy assignment, book Result, from int64, planets map[int64]Planet, hosts []int64) (assignment, bool) {
	changed := false
	for _, load := range e.OtherLoads {
		if load.ItemID <= 0 || load.ItemID == e.ItemID || e.Capacity <= 0 || load.Required <= e.Capacity {
			continue
		}
		issue := &LocalFleetError{ItemID: load.ItemID, Required: load.Required, Capacity: e.Capacity, Err: e.Err}
		if next, ok := repairAssignment(policy, book, from, issue, planets, hosts); ok {
			policy, changed = next, true
		}
	}
	return policy, changed
}

// combineSharedFactory 职责：在矿塔外销分流之外，同步试迁另一座超限制造塔的原工序。
// 使用：只追加同星、同次实摆且已按原合同减少矿源的候选。边界：保留同批改派和原分流后备，重新报价及施工后才能采用。
func (e *LocalFleetError) combineSharedFactory(before, partial assignment, book Result, from int64, planets map[int64]Planet, hosts []int64) (assignment, bool) {
	if e == nil || e.SharedFactoryBlock == "" || e.RelayItem != 0 || from <= 0 ||
		before.retainedWorksites || partial.retainedWorksites || before.completeFeedback || partial.completeFeedback ||
		before.completeMeasuredPower || partial.completeMeasuredPower {
		return partial, false
	}
	block := e.SharedFactoryBlock
	if before.changed[block] || partial.changed[block] || partial.moves[block] != 0 && partial.moves[block] != from {
		return partial, false
	}
	key := resourceSite{from, e.ItemID}
	limit, reduced := partial.sourceLimits[key]
	old, capped := before.sourceLimits[key]
	peak, _ := e.peakRate()
	if peak <= 0 || !reduced || !finite(limit) || limit < 0 || capped && (!finite(old) || limit >= old) {
		return partial, false
	}
	used := make(map[int64]bool, len(book.Planets))
	var move quant.Production
	for _, site := range book.Planets {
		used[site.PlanetID] = true
		for i, id := range site.BlockIDs {
			if id != block {
				continue
			}
			if site.PlanetID != from || move.MachineCount != 0 || len(site.BlockIDs) != len(site.Plan.Productions) {
				return partial, false
			}
			extracted, transfer, _ := e.mineExports(site)
			if !finite(extracted) || !finite(transfer) || !significant(transfer) || !significant(extracted-limit) ||
				limit+quant.FlowTolerance(limit, extracted) < extracted-transfer {
				return partial, false
			}
			move = site.Plan.Productions[i]
			if move.MachineCount <= 0 {
				return partial, false
			}
		}
	}
	if move.MachineCount == 0 {
		return partial, false
	}
	// 供需匹配还会查看已有工地，不能只过滤候选列表。限定和重新报价相同的制造范围，
	// 避免先选中范围外的矿星，再由自动分工将父块派回原星或占用其它工位。
	blocked := maps.Clone(used)
	eligible := make([]int64, 0, len(hosts))
	for _, id := range hosts {
		if partial.fullFactories[id] || !planets[id].Buildable ||
			len(partial.dryFactoryHosts) != 0 && !slices.Contains(partial.dryFactoryHosts, id) {
			continue
		}
		delete(blocked, id)
		eligible = append(eligible, id)
	}
	to := connectedFactoryDestination(from, []quant.Production{move}, book, used, blocked, planets, eligible)
	if to == 0 {
		return partial, false
	}
	next := partial
	next.moves = partial.fixedBlockMoves(book)
	next.moves[block] = to
	next.changed = maps.Clone(partial.changed)
	if next.changed == nil {
		next.changed = make(map[string]bool)
	}
	next.changed[block] = true
	return next, true
}

// Error 保留包含物料、机位与施工位置的原始诊断。
func (e *LocalFleetError) Error() string { return e.Err.Error() }

// Unwrap 允许施工与界面分别识别底层失败原因。
func (e *LocalFleetError) Unwrap() error { return e.Err }

// fixedBlockMoves 以本轮实际分工锁定现有工序，保留同批反馈刚改派的工序。每个待试候选拥有独立的映射。
func (policy assignment) fixedBlockMoves(previous Result) map[string]int64 {
	moves := maps.Clone(policy.moves)
	if moves == nil {
		moves = map[string]int64{}
	}
	for _, site := range previous.Planets {
		for _, block := range site.BlockIDs {
			id := site.PlanetID
			if dest := policy.moves[block]; policy.changed[block] && dest != 0 {
				id = dest
			}
			moves[block] = id
		}
	}
	return moves
}

// extendFactoryMove 职责：按机位超额比例扩大本次单块迁移。使用：为同一工序拆出的多块追加优先候选。
// 边界：沿用已选承接星和同批其它修复，不迁移已改派块，不改写原单块或单货源候选。
// 逻辑流：1. 找到本轮新迁出的块 => 2. 统计同配方同向净流 => 3. 按原工序顺序补足预计疏解量。
func (e *LocalFleetError) extendFactoryMove(before, single assignment, previous Result, from int64) (assignment, bool) {
	if before.retainedWorksites || e.ItemID <= 0 || e.Capacity <= 0 || e.Required <= e.Capacity {
		return single, false
	}
	var site PlanetPlan
	for _, p := range previous.Planets {
		if p.PlanetID == from {
			site = p
			break
		}
	}
	if len(site.BlockIDs) < 2 || len(site.BlockIDs) != len(site.Plan.Productions) {
		return single, false
	}
	first := -1
	for i, id := range site.BlockIDs {
		if !before.changed[id] && single.changed[id] && single.moves[id] != 0 && single.moves[id] != from {
			first = i
			break
		}
	}
	if first < 0 {
		return single, false
	}
	net := func(line quant.Production) float64 {
		return recipeItemRate(line.Outputs, e.ItemID) - recipeItemRate(line.Inputs, e.ItemID)
	}
	seed := site.Plan.Productions[first]
	flow := net(seed)
	moved := math.Abs(flow)
	total := moved
	var extra []int
	for i, line := range site.Plan.Productions {
		if single.changed[site.BlockIDs[i]] || line.RecipeID != seed.RecipeID || line.MainItemID != seed.MainItemID ||
			line.MachineID != seed.MachineID || line.ProliferatorMode != seed.ProliferatorMode || line.IncreasePoints != seed.IncreasePoints {
			continue
		}
		rate := net(line)
		if rate*flow > 0 {
			total += math.Abs(rate)
			extra = append(extra, i)
		}
	}
	target := total * float64(e.Required-e.Capacity) / float64(e.Required)
	if !finite(target) || moved+quant.FlowTolerance(moved, target) >= target {
		return single, false
	}
	grouped := single
	grouped.moves = maps.Clone(single.moves)
	grouped.changed = maps.Clone(single.changed)
	for _, i := range extra {
		id := site.BlockIDs[i]
		grouped.moves[id] = single.moves[site.BlockIDs[first]]
		grouped.changed[id] = true
		moved += math.Abs(net(site.Plan.Productions[i]))
		if moved+quant.FlowTolerance(moved, target) >= target {
			break
		}
	}
	return grouped, true
}

// mineExports 职责：汇总当前合同可分流的矿物外销。使用：按比例减量和重复超限修复共用。
// 边界：只计同一货种，外销中可转移的部分不超过实际采矿量。
func (e *LocalFleetError) mineExports(site PlanetPlan) (extracted, transfer, smallestRoute float64) {
	var outgoing float64
	smallestRoute = math.Inf(1)
	for _, mine := range site.Mines {
		if mine.ItemID == e.ItemID {
			extracted += mine.RatePerMinute
		}
	}
	for _, port := range site.Ports {
		if port.Kind == "export" && port.ItemID == e.ItemID && port.RatePerMinute > 0 {
			outgoing += port.RatePerMinute
			smallestRoute = min(smallestRoute, port.RatePerMinute)
		}
	}
	return extracted, min(extracted, outgoing), smallestRoute
}

// divertMineExports 给本候选中机位超额的矿区减去一部分外销量。先留足原分工在本星使用的矿，再让其余货源承担差额。
// 按机位比例得到的是下一次试摆的分配量，存档矿量和获选合同的采集回执保持各自的口径。
func (e *LocalFleetError) divertMineExports(policy assignment, site PlanetPlan) (assignment, bool) {
	if e.ItemID <= 0 || e.Capacity <= 0 || e.Required <= e.Capacity {
		return policy, false
	}
	extracted, transfer, smallestRoute := e.mineExports(site)
	if !finite(transfer) || !significant(transfer) {
		return policy, false
	}
	relief := transfer * float64(e.Required-e.Capacity) / float64(e.Required)
	capacity := extracted - min(transfer, max(smallestRoute, relief))
	key := resourceSite{site.PlanetID, e.ItemID}
	if old, found := policy.sourceLimits[key]; found && capacity >= old {
		return policy, false
	}
	policy.sourceLimits = maps.Clone(policy.sourceLimits)
	if policy.sourceLimits == nil {
		policy.sourceLimits = map[resourceSite]float64{}
	}
	policy.sourceLimits[key] = capacity
	return policy, true
}

// reserveRelayMargin 给同时承担本地供料和矿料外销的工地多试一份限额。
// 使用：主货中继与塔上其余货物分别占满机位。边界：只动外销，保留原比例分流和本地自用量。
func (e *LocalFleetError) reserveRelayMargin(partial assignment, book Result, from int64) (assignment, bool) {
	peak, _ := e.peakRate()
	if peak >= 0 || e.RelayItem <= 0 || e.RelayItem == e.ItemID || len(e.OtherLoads) != 0 ||
		float64(e.Required-2)-e.PeakLoad < float64(e.Capacity-1) {
		return partial, false
	}
	key := resourceSite{from, e.ItemID}
	limit, ok := partial.sourceLimits[key]
	if !ok {
		return partial, false
	}
	for _, site := range book.Planets {
		if site.PlanetID != from {
			continue
		}
		extracted, transfer, _ := e.mineExports(site)
		if !significant(extracted-transfer) || !significant(transfer) || math.Abs(transfer+peak) > quant.FlowTolerance(transfer, -peak) {
			break
		}
		// 实测需求和容量均含一架预留，按可派机数的比例估算外销量。新塔距仍由完整试排确认。
		capacity := extracted - transfer*float64(e.Required-e.Capacity)/float64(e.Required-1)
		if !finite(capacity) || !significant(limit-capacity) {
			break
		}
		partial.sourceLimits = maps.Clone(partial.sourceLimits)
		partial.sourceLimits[key] = capacity
		return partial, true
	}
	return partial, false
}

// fleetExportTrial 职责：记录同星同货上次比例分流前的机位缺口。使用：比较采用限额后的实摆结果。
// 边界：只比较同容量的相邻反馈，不把某一分支的重试结论带到其它分工。
type fleetExportTrial struct {
	limit    float64 // 上次提出的开采上限，须与退件分工实际采用的数值相同。
	required int     // 提出限额时按实摆塔位核算的机位需求。
	capacity int     // 同次实摆的可用机位。
}

// divertRemainingExports 职责：按实测矿塔负荷预减外销，比例分流后同容量的机位缺口未缩小时试留本星自用矿量。
// 使用：仅在无副产物试探或已到末档的单货种退件中比较前后负荷。
// 边界：完整后备和多货种联合修复沿用比例分流，原候选不变，替代货源和航路仍须重新核验。
func (e *LocalFleetError) divertRemainingExports(history map[resourceSite]fleetExportTrial, byproduct *byproductTrial, before, partial assignment, book Result, from int64) (assignment, bool) {
	if byproduct != nil && !byproduct.last || before.completeFeedback || before.completeMeasuredPower || len(e.OtherLoads) != 0 {
		return partial, false
	}
	key := resourceSite{from, e.ItemID}
	limit, changed := partial.sourceLimits[key]
	current, capped := before.sourceLimits[key]
	if e.ItemID <= 0 || e.Capacity <= 0 || e.Required <= e.Capacity || !changed || capped && limit >= current {
		return partial, false
	}
	for _, site := range book.Planets {
		if site.PlanetID != from {
			continue
		}
		extracted, transfer, _ := e.mineExports(site)
		if !finite(extracted) || !finite(transfer) || !significant(transfer) {
			break
		}
		trial := history[key]
		history[key] = fleetExportTrial{limit: limit, required: e.Required, capacity: e.Capacity}
		local := extracted - transfer
		if limit-local <= quant.FlowTolerance(limit, local) {
			break
		}
		proposed := local
		if !capped || current != trial.limit || extracted > current+quant.FlowTolerance(extracted, current) ||
			e.Capacity != trial.capacity || e.Required < trial.required {
			// 若整星按比例减量后仍能让供货塔满载，先试把总采量降到该塔的单货估值。
			// 只适用于纯矿源工地，制造或进口也在本星供货时不能把单塔负荷直接归给矿区。
			peak, target := e.peakRate()
			if peak <= 0 || limit+quant.FlowTolerance(limit, peak) < peak || len(site.Plan.Productions) > 0 {
				break
			}
			for _, port := range site.Ports {
				if port.ItemID == e.ItemID && (port.Kind == "import" || port.Kind == "external") && significant(port.RatePerMinute) {
					return partial, false
				}
			}
			proposed = max(local, target)
			if limit-proposed <= quant.FlowTolerance(limit, proposed) {
				break
			}
		}
		next := partial
		next.sourceLimits = maps.Clone(partial.sourceLimits)
		next.sourceLimits[key] = proposed
		return next, true
	}
	return partial, false
}

// retainSharedMineExports 在同批分流已修正主退件后，试留无法单独消除共塔超额的次要矿料外销。
// 使用：仅撤回本轮对其它星的单货矿量收紧，不撤回历史限额。边界：保留原联合修复，必须按完整新合同再摆。
func retainSharedMineExports(before, combined assignment, batch *siteFeedbackBatch) (assignment, bool) {
	if batch == nil || before.retainedWorksites || before.completeFeedback || before.completeMeasuredPower {
		return combined, false
	}
	changed := false
	for _, extra := range batch.others {
		var fleet *LocalFleetError
		if !errors.As(extra.err, &fleet) || fleet.Capacity <= 1 || fleet.Required <= fleet.Capacity ||
			fleet.ItemID <= 0 || !finite(fleet.PeakInput) || fleet.PeakInput <= 0 || fleet.PeakOutput != 0 ||
			!finite(fleet.PeakLoad) || fleet.PeakLoad <= 0 || fleet.PeakLoad > float64(fleet.Capacity-1) {
			continue
		}
		// 原塔向上取整后再留一架，实际负荷严格大于 Required-2。
		// 扣掉这项本需后，若剩余负荷仍超过可派机数，优先保留这份矿源。
		if float64(fleet.Required-2)-fleet.PeakLoad < float64(fleet.Capacity-1) {
			continue
		}
		key := resourceSite{extra.planetID, fleet.ItemID}
		old, bounded := before.sourceLimits[key]
		if limit, ok := combined.sourceLimits[key]; !ok || bounded && limit >= old {
			continue
		}
		if !changed {
			combined.sourceLimits = maps.Clone(combined.sourceLimits)
			changed = true
		}
		if bounded {
			combined.sourceLimits[key] = old
		} else {
			delete(combined.sourceLimits, key)
		}
	}
	return combined, changed
}

// quoteMovedIntake 在制造后缀分散后，为超额进料的单块改派追加收发分离候选。
// 承接星已有该物料的本地产出和外运，迁入消费工序后可能需要同时进口。
// 只改变报价布局。原单块迁移不变，燃料重算后还须核实工序归属与新货单。
func (e *LocalFleetError) quoteMovedIntake(before, single assignment, book Result, from int64) (assignment, bool) {
	if e.ItemID <= 0 || !significant(e.PeakInput) || len(before.fullFactories) == 0 ||
		before.retainedWorksites || before.completeFeedback || before.completeMeasuredPower ||
		before.splitFreightSite != 0 || single.splitFreightSite != 0 || len(single.changed) != len(before.changed)+1 {
		return single, false
	}
	pos := slices.IndexFunc(book.Planets, func(p PlanetPlan) bool { return p.PlanetID == from })
	if pos < 0 {
		return single, false
	}
	src := book.Planets[pos]
	if len(src.BlockIDs) != len(src.Plan.Productions) {
		return single, false
	}
	for i, block := range src.BlockIDs {
		if block == "" || before.changed[block] || !single.changed[block] {
			continue
		}
		to := single.moves[block]
		row := src.Plan.Productions[i]
		if to == 0 || to == from || before.fullFactories[to] ||
			!significant(recipeItemRate(row.Inputs, e.ItemID)-recipeItemRate(row.Outputs, e.ItemID)) {
			return single, false
		}
		for _, dest := range book.Planets {
			if dest.PlanetID == to && len(dest.OutboundFleet) > 0 && slices.ContainsFunc(dest.Plan.Productions, func(p quant.Production) bool {
				return significant(recipeItemRate(p.Outputs, e.ItemID) - recipeItemRate(p.Inputs, e.ItemID))
			}) {
				single.splitFreightSite = to
				return single, true
			}
		}
		break
	}
	return single, false
}

// keepsMovedIntake 防止燃料重价消除迁入块或取消承接星的收发需求后仍采用分塔试价。
func (p assignment) keepsMovedIntake(before assignment, book Result, item int) bool {
	return p.keepsFactoryMoves(before, book) && slices.ContainsFunc(book.Planets, func(s PlanetPlan) bool {
		return s.PlanetID == p.splitFreightSite && s.SplitFreightQuote && len(s.OutboundFleet) > 0 &&
			slices.ContainsFunc(s.Inbound, func(c InboundCargo) bool {
				return c.ItemID == item && c.Batches > 0 && significant(c.RatePerMinute)
			})
	})
}
