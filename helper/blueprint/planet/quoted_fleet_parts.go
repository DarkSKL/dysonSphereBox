package planet

// 文件职责：将报价和实装中已切小的制造塔退件定位到原工序，优先在本星再拆一次。
// 使用：仅实测共塔机位超限时试排。边界：不改变合同、不跨工地传递、任何补试退件仍走原后备。

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

// quotedFleetParts 只借用此次成功装配的子行及父索引，不持有实体，不写入制造或施工缓存。
type quotedFleetParts struct {
	rows       []quant.Production
	parents    []int
	ids        []string
	begin, end int
	// 同一施工的中继和补给重试可能回到先前的退件，只有原始对象可索引到其子行。
	failures map[*industryplan.LocalFleetError]int
}

// observe 核对独立模板标签、设备和实装塔。组合模板、再次对半切出的模块、同模块多塔均不猜测。
func (p *quotedFleetParts) observe(req *Request, tower int, failure *industryplan.LocalFleetError, slots map[int]*localCargoSlots) {
	if failure == nil || failure.RelayItem != 0 || len(failure.OtherLoads) != 0 || failure.FixedLoad != 0 {
		return
	}
	i := p.towerRow(req, tower, failure.TowerFlows, slots)
	if i < 0 {
		return
	}
	if p.failures == nil {
		p.failures = make(map[*industryplan.LocalFleetError]int)
	}
	p.failures[failure] = i
}

// towerRow 只认当前布局中完整核对过的制造塔。供原地拆分和同合同的联合修复共用。
func (p *quotedFleetParts) towerRow(req *Request, tower int, flows []industryplan.LocalFleetFlow, slots map[int]*localCargoSlots) int {
	if p == nil || p.begin < 0 || tower < p.begin || tower >= p.end || p.end > len(req.Objects) ||
		len(p.parents) != len(p.rows) || len(p.ids) != len(p.rows) || len(flows) < 2 {
		return -1
	}
	obj := req.Objects[tower]
	b := obj.Building
	if b.ItemID != 2104 || b.ModelIndex != 50 || int(b.Index) != tower || len(b.Parameters) != 2048 {
		return -1
	}
	// 独立模板的模块名由 appendManufacturingRows 以本次零基行号加一生成。
	// 同速率或同配方的其他父行不能根据流量推断归属。
	for i, row := range p.rows {
		if obj.Module != fmt.Sprintf("制造模块 %d", i+1) {
			continue
		}
		if row.Capacity == nil || row.MachineCount < 2 || row.RecipeID <= 0 || row.MachineID <= 0 || p.ids[i] == "" {
			return -1
		}
		machines := 0
		for j := p.begin; j < p.end; j++ {
			o := req.Objects[j]
			if o.Module != obj.Module || j == tower {
				continue
			}
			if o.Building.ItemID == 2104 || o.Building.ItemID == 2103 {
				return -1
			}
			if int(o.Building.ItemID) == row.MachineID && int(o.Building.RecipeID) == row.RecipeID {
				machines++
			} else if o.Building.RecipeID > 0 || int(o.Building.ItemID) == row.MachineID {
				return -1
			}
		}
		if machines != row.MachineCount || !matchesQuotedTower(req, tower, row, flows, slots) {
			return -1
		}
		return i
	}
	return -1
}

// sharedFactoryBlock 在矿料外运受阻时查找另一处独立的制造共塔瓶颈。
// 使用：同一轮收发塔和专用中继布局。边界：矿料须独占也超额，制造品须两端均无机位，
// 输出塔的每一条带口均须核对至同一子工区。只返回父块标识，不把共塔压力归给单种货物。
func (p *quotedFleetParts) sharedFactoryBlock(req *Request, site industryplan.PlanetPlan, primary *industryplan.LocalFleetError, slots map[int]*localCargoSlots, fleet map[int]float64) string {
	mine := slots[primary.ItemID]
	if mine == nil || !mine.active || primary.RelayItem != 0 || primary.PeakOutput <= 0 || primary.PeakInput != 0 ||
		primary.PeakLoad <= float64(primary.Capacity-1) || len(primary.OtherLoads) != 0 ||
		!slices.ContainsFunc(site.Mines, func(m industryplan.Mine) bool { return m.ItemID == primary.ItemID }) {
		return ""
	}
	from, _ := localDronePeak(mine.sources, fleet)
	to, _ := localDronePeak(mine.sinks, fleet)
	var best string
	var peak float64
	for id, group := range slots {
		if !group.active || id == primary.ItemID {
			continue
		}
		src, send := localDronePeak(group.sources, fleet)
		dst, receive := localDronePeak(group.sinks, fleet)
		if src < p.begin || src >= p.end || src == from || src == to || dst == from || dst == to ||
			send <= float64(primary.Capacity-1) || receive < send || send < peak {
			continue
		}
		other := localFleetShortfall(req, id, src, int(math.Ceil(send))+1, slots)
		if other.RelayItem != 0 || other.FixedLoad != 0 || other.PeakOutput <= 0 || other.PeakInput != 0 ||
			!slices.ContainsFunc(other.OtherLoads, func(l industryplan.LocalFleetLoad) bool { return l.ItemID == primary.ItemID }) {
			continue
		}
		var load float64
		var input bool
		for _, flow := range other.TowerFlows {
			if !(flow.Load > 0 && flow.Load <= float64(primary.Capacity-1)) {
				load = 0
				break
			}
			input = input || flow.Rate < 0
			load += flow.Load
		}
		if !input || math.Abs(load-send) > quant.FlowTolerance(load, send) {
			continue
		}
		row := p.towerRow(req, src, other.TowerFlows, slots)
		if parent := p.splitParent(site, row); parent >= 0 {
			if block := site.BlockIDs[parent]; send > peak || block < best {
				best, peak = block, send
			}
		}
	}
	return best
}

// inactiveTowerPort 只认可同塔同向的纯远程带路。无本地对端时，该货物没有派机负荷。
// 边界：实际端口必须足额，单向仅一个物理货槽，中继、手供和无法核对机位的塔均排除。
func inactiveTowerPort(req *Request, tower, item int, rate float64, slots map[int]*localCargoSlots) bool {
	group := slots[item]
	if group == nil || group.unknown || group.active || rate == 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return false
	}
	side, peers, mode := group.sources, group.sinks, int32(1)
	if rate < 0 {
		side, peers, mode = group.sinks, group.sources, 2
	}
	if len(peers) != 0 {
		return false
	}
	hits := 0
	for _, p := range side {
		if p.tower == tower {
			if p.load != 0 || p.required != 0 || !(p.rate > 0) || math.IsInf(p.rate, 0) || math.Abs(p.rate-math.Abs(rate)) > quant.FlowTolerance(p.rate, math.Abs(rate)) {
				return false
			}
			hits++
		}
	}
	if hits != 1 {
		return false
	}
	matched := 0
	for n := range 5 {
		s := req.Objects[tower].Building.Parameters[n*6:]
		if int(s[0]) == item {
			if s[1] != mode || s[2] != mode || s[3] <= 0 {
				return false
			}
			matched++
		}
	}
	return matched == 1
}

// matchesQuotedTower 完整比对工序净收支、实物槽方向、实际带口与派机负荷。只有证实纯远程的带口才可不占本地机位。
func matchesQuotedTower(req *Request, tower int, row quant.Production, flows []industryplan.LocalFleetFlow, slots map[int]*localCargoSlots) bool {
	net := make(map[int]float64)
	for _, item := range row.Inputs {
		net[item.ItemID] -= item.RatePerMinute
	}
	for _, item := range row.Outputs {
		net[item.ItemID] += item.RatePerMinute
	}
	b := req.Objects[tower].Building
	for slot := range 5 {
		s := b.Parameters[slot*6:]
		if s[1] != 0 {
			if _, exists := net[int(s[0])]; !exists {
				return false
			}
		}
	}
	for _, flow := range flows {
		rate, ok := net[flow.ItemID]
		if !ok || !(rate*flow.Rate > 0) || math.IsInf(rate, 0) || math.IsInf(flow.Rate, 0) ||
			math.Abs(rate-flow.Rate) > quant.FlowTolerance(rate, flow.Rate) {
			return false
		}
		matches := 0
		for slot := range 5 {
			s := b.Parameters[slot*6:]
			if int(s[0]) == flow.ItemID {
				if rate < 0 && s[1] != 2 || rate > 0 && s[1] != 1 || s[2] != 0 && s[2] != s[1] {
					return false
				}
				matches++
			}
		}
		if matches != 1 {
			return false
		}
		delete(net, flow.ItemID)
	}
	for item, rate := range net {
		if !inactiveTowerPort(req, tower, item, rate, slots) {
			return false
		}
	}
	beltTotals := make(map[int]float64, len(net))
	for _, port := range req.localPorts {
		if port.BuildingIndex != tower || port.RatePerMinute == 0 {
			continue
		}
		if !(port.RatePerMinute > 0) || math.IsInf(port.RatePerMinute, 0) ||
			port.Kind != "external-input" && port.Kind != "target-output" && port.Kind != "leftover" {
			return false
		}
		if rate, ok := net[port.ItemID]; ok {
			if (rate < 0) != (port.Kind == "external-input") {
				return false
			}
			beltTotals[port.ItemID] += port.RatePerMinute
			continue
		}
		if !slices.ContainsFunc(flows, func(f industryplan.LocalFleetFlow) bool {
			return f.ItemID == port.ItemID && (f.Rate < 0) == (port.Kind == "external-input")
		}) {
			return false
		}
	}
	for item, rate := range net {
		total := beltTotals[item]
		if !(total > 0) || math.IsInf(total, 0) || math.Abs(total-math.Abs(rate)) > quant.FlowTolerance(total, math.Abs(rate)) {
			return false
		}
	}
	// 沿用原版装配的精确带口扣账，不用四舍五入后的诊断文本。
	belts, fixed := towerPortLoads(req, tower, flows)
	return fixed == 0 && len(belts) == len(flows)
}

// proposal 只对当前错误所指的一份子行采用既有共塔负荷试算，不向相同配方的另一父块扩散。
func (p *quotedFleetParts) proposal(ctx context.Context, site industryplan.PlanetPlan, cause error) map[int]int {
	var failed *industryplan.LocalFleetError
	if p == nil || len(p.failures) == 0 || !errors.As(cause, &failed) || failed == nil ||
		len(site.BlockIDs) != len(site.Plan.Productions) || ctx.Err() != nil || buildcore.CandidateBudgetLimited(ctx) {
		return nil
	}
	i, observed := p.failures[failed]
	if !observed {
		return nil
	}
	// 只有多货共塔、单项均未超过独占机位时才走这里；让原算法复核取整、方向、负荷和主货。
	for _, flow := range failed.TowerFlows {
		if !(flow.Load > 0 && flow.Load <= float64(failed.Capacity-1)) {
			return nil
		}
	}
	parent := p.splitParent(site, i)
	if parent < 0 {
		return nil
	}
	row := p.rows[i]
	site.Plan.Productions = p.rows[i : i+1]
	site.BlockIDs = p.ids[i : i+1]
	size := industryplan.AccumulateFleetSplits(ctx, site, cause, nil)[0]
	if size <= 0 || size >= row.MachineCount {
		return nil
	}
	return map[int]int{parent: size}
}

// splitParent 同时核对切分顺序、设备总量和唯一父块标识，不能按相似速率猜测迁移对象。
func (p *quotedFleetParts) splitParent(site industryplan.PlanetPlan, i int) int {
	if i < 0 || i >= len(p.rows) || len(p.rows) != len(p.parents) || len(p.rows) != len(p.ids) ||
		len(site.BlockIDs) != len(site.Plan.Productions) {
		return -1
	}
	parent := p.parents[i]
	if parent < 0 || parent >= len(site.BlockIDs) || site.BlockIDs[parent] == "" {
		return -1
	}
	row, whole := p.rows[i], site.Plan.Productions[parent]
	if whole.Capacity == nil || row.MachineCount >= whole.MachineCount ||
		row.MachineID != whole.MachineID || row.RecipeID != whole.RecipeID {
		return -1
	}
	part, total := 0, 0
	for k, index := range p.parents {
		if index == parent {
			child := p.rows[k]
			if child.MachineCount <= 0 || child.MachineID != whole.MachineID || child.RecipeID != whole.RecipeID ||
				child.ProductionMode != whole.ProductionMode || child.IncreasePoints != whole.IncreasePoints {
				return -1
			}
			total += child.MachineCount
			if k <= i {
				part++
			}
		}
		if k != i && p.ids[k] == p.ids[i] {
			return -1
		}
	}
	if total != whole.MachineCount || p.ids[i] != fmt.Sprintf("%s/工区%d", site.BlockIDs[parent], part) {
		return -1
	}
	for k, id := range site.BlockIDs {
		if k != parent && id == site.BlockIDs[parent] {
			return -1
		}
	}
	return parent
}

// retryQuotedFleet 仅在原布局退件前试一次更小的独立工区。试排完整重走矿区、物流、电网、铺地与实物核验。
func retryQuotedFleet(ctx context.Context, input ProductionRequest, expansion *clusterMining, sizes map[int]int) (ProductionResult, error) {
	if err := search.Checkpoint(ctx); err != nil {
		return ProductionResult{}, err
	}
	previous := input.Options.subdivision
	trial := &moduleSubdivision{measured: sizes, quotedRetry: true, reported: previous.reported,
		retryWhole: previous.retryWhole, retryFastSite: previous.retryFastSite, retryGroupReplay: previous.retryGroupReplay,
		avoidFinalPole: previous.avoidFinalPole}
	input.Options.subdivision = trial
	var separate *clusterMining
	if expansion != nil {
		copy := *expansion
		separate = &copy
	}
	got, err := generate(ctx, input, nil, separate)
	previous.reported = max(previous.reported, trial.reported)
	if err == nil && got.Blueprint != "" && ctx.Err() == nil && expansion != nil {
		*expansion = *separate
	}
	return got, err
}
