package planet

// 文件职责：根据紧凑制造布局实测的无人机超载，寻找同星工区短航程或分塔方案。
// 使用：仅原图可回退的紧凑试排允许提出一次修复，后续改派复用获选提示。
// 边界：不移动采矿、仓储或接驳塔，不改变制造合同和运输参数，不替代整星终检。

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
)

// CompactFleetRepair 职责：随获选布局记录唯一一项工区变动。使用：固定工地补仓、改派的施工键。
// 边界：只读且不保存实体，移动与分塔互斥，不能据此降低后续机位预算。
type CompactFleetRepair struct {
	PlanetID               int64    // 限制在原获选星球。
	Module                 string   // 带实体带路的独立制造工区，拆行时为空。
	Tower                  int      // 待移工区的唯一塔号，和原经纬一起校验。
	Origin                 Position // 原塔格位；不能把相同编号的其它工区当作原工区。
	Shift                  int      // 全工区公约经格的正向位移。
	Row                    int      // 合并同配方之后、制造分块之前的行号。
	Recipe, Machine, Count int      // 拆分目标的配方、机型与合同台数。
	Limit                  int      // 每个独立子工区的台数上限，移位时为零。

	Mine *compactMineCluster `json:",omitempty"` // 相邻接矿工区共同移位的回放依据。
}

// compactFleetProbe 职责：保存同一次紧凑试排的首份退件建议。使用：原派机后备全部失败后。
// 边界：专用中继的多次派机共用一次选址预算，不将不同轮次的槽位相加。
type compactFleetProbe struct {
	observed   bool
	item       int
	repair     *CompactFleetRepair
	splits     []compactSplitHint
	mineTried  bool
	mineRepair *CompactFleetRepair
}

// probeCompactFleet 职责：在既有补给点及中继重排都失败后补试一次。使用：紧凑布局首轮。
// 边界：沿用原施工和取消预算，新的采集、供电及船运须全部重验，退件仍交给原图后备。
func probeCompactFleet(ctx context.Context, input ProductionRequest, expansion *clusterMining) (ProductionResult, error) {
	probe := &compactFleetProbe{}
	input.Options.compactProbe = probe
	result, err := generate(ctx, input, nil, expansion)
	var blocked *industryplan.LocalFleetError
	if !errors.As(err, &blocked) || blocked.Capacity != 100 {
		return result, err
	}
	// 专用中继可能已消除最初的退件，此时只选与最终退件一致的同轮矿料建议。
	if m := probe.mineRepair; m != nil && m.Mine.Item == blocked.ItemID {
		probe.item, probe.repair = m.Mine.Item, m
	}
	if probe.repair == nil || blocked.ItemID != probe.item {
		return result, err
	}
	if stop := search.Checkpoint(ctx); stop != nil {
		return ProductionResult{}, stop
	}
	input.Options.compactProbe = nil
	input.Options.CompactFleet = probe.repair
	input.Options.subdivision = &moduleSubdivision{retryFastSite: input.Plan.RetryFactoryTemplates}
	next, issue := generate(ctx, input, nil, expansion)
	if issue == nil || ctx.Err() != nil {
		return next, issue
	}
	if m := probe.repair.Mine; m != nil {
		return next, fmt.Errorf("原需 %d 架，%d 个进料工区移位后复核失败：%w", blocked.Required, len(m.Receivers), issue)
	}
	if r := probe.repair; r.Shift > 0 {
		return next, fmt.Errorf("原需 %d 架，%s（%d 号塔）移位后复核失败：%w", blocked.Required, r.Module, r.Tower, issue)
	}
	return next, fmt.Errorf("原需 %d 架，配方 %d 按每区至多 %d 台分塔后复核失败：%w", blocked.Required, probe.repair.Recipe, probe.repair.Limit, issue)
}

// movingCompactModule 职责：只认已有完整工区移位依据的紧凑图。使用：落位与缓存发布前。边界：不改变普通施工。
func (o ProductionOptions) movingCompactModule() bool {
	return o.CompactMachineRows && o.CompactFleet != nil && o.CompactFleet.Shift > 0
}

// matches 职责：复核原工序身份。使用：把分塔上限并回既有拆行逻辑。边界：合同变化后不沿用旧行号。
func (r *CompactFleetRepair) matches(plan industryplan.PlanetPlan) bool {
	if r.PlanetID != plan.PlanetID || r.Row < 0 || r.Row >= len(plan.Plan.Productions) || r.Limit <= 0 || r.Limit >= r.Count || r.Shift != 0 {
		return false
	}
	row := plan.Plan.Productions[r.Row]
	return row.Capacity != nil && row.MachineID == r.Machine && row.MachineCount == r.Count && row.RecipeID == r.Recipe
}

// observe 职责：在清除失败派船结果之前核对实际供需两侧。使用：只查各侧最忙的实塔。
// 边界：矿塔不能搬迁；只能改对端制造工区。重排建议失败时不消耗额外施工机会。
func (p *compactFleetProbe) observe(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, blocked dispatchConflict) {
	p.observed = true
	item, tower, _ := blockedLocalCargo(blocked.slots, blocked.fleet)
	g := blocked.slots[item]
	if g == nil || tower < 0 || catalog == nil || ctx.Err() != nil {
		return
	}
	p.item = item
	other, _ := localDronePeak(g.sources, blocked.fleet)
	if tower == other {
		other, _ = localDronePeak(g.sinks, blocked.fleet)
	}
	for _, at := range []int{tower, other} {
		if at < 0 || ctx.Err() != nil {
			continue
		}
		r := &CompactFleetRepair{PlanetID: req.PlanetID, Tower: at, Module: req.Objects[at].Module, Origin: req.Objects[at].First}
		start, end, width := r.span(req)
		if width == 0 {
			continue
		}
		if r.shorter(ctx, req, catalog, input.Options, blocked, start, end, width) {
			p.repair = r
			return
		}
		if p.repair == nil {
			p.repair = compactFleetSplit(req, input.Plan, item, at, start, end, blocked)
		}
	}
}

// compactFleetSplit 职责：通过实物配方、设备台数和同向带口定位唯一的合同工序。
// 使用：移位不足以解决共享机位时，按实测负荷均分制造工区。
// 边界：仅细分已核实的工区，重复配方归属不明、额外中继或供需方向不明时不推断。
func compactFleetSplit(req *Request, plan industryplan.PlanetPlan, item, at, start, end int, blocked dispatchConflict) *CompactFleetRepair {
	load := blocked.fleet[at]
	failed := localFleetShortfall(req, item, at, int(math.Ceil(load))+1, blocked.slots)
	if failed.RelayItem != 0 || len(failed.TowerFlows) == 0 || failed.FixedLoad >= 99 {
		return nil
	}
	recipe, machine, count := 0, 0, 0
	for _, o := range req.Objects[start:end] {
		b := o.Building
		if b.RecipeID <= 0 {
			continue
		}
		if count > 0 && (recipe != int(b.RecipeID) || machine != int(b.ItemID)) {
			return nil
		}
		recipe, machine, count = int(b.RecipeID), int(b.ItemID), count+1
	}
	parts := int(math.Ceil((load - failed.FixedLoad) / (99 - failed.FixedLoad)))
	if parts < 2 || parts > 4 || count < parts {
		return nil
	}
	var result *CompactFleetRepair
	for i, row := range plan.Plan.Productions {
		if row.RecipeID != recipe || row.MachineID != machine || row.Capacity == nil || row.MachineCount < count {
			continue
		}
		if result != nil {
			return nil
		}
		result = &CompactFleetRepair{PlanetID: plan.PlanetID, Row: i, Recipe: recipe, Machine: machine, Count: row.MachineCount, Limit: count / parts}
	}
	return result
}

// span 职责：核实连续的独立工区及其全部端点共用的经格。使用：候选筛选和获选后回放。
// 边界：不能只挪塔而不挪带路，不能跨工区拉长分拣器，不能移走同模块第二座塔。
func (r *CompactFleetRepair) span(req *Request) (int, int, int) {
	if r.PlanetID != req.PlanetID || !strings.HasPrefix(r.Module, "制造模块 ") || r.Tower < 0 || r.Tower >= len(req.Objects) {
		return 0, 0, 0
	}
	o := req.Objects[r.Tower]
	if o.Module != r.Module || o.First != r.Origin || o.Building.ItemID != 2104 || int(o.Building.Index) != r.Tower {
		return 0, 0, 0
	}
	start, end := r.Tower, r.Tower+1
	for start > 0 && req.Objects[start-1].Module == r.Module {
		start--
	}
	for end < len(req.Objects) && req.Objects[end].Module == r.Module {
		end++
	}
	// 传送带入口可能仅由对端出口反填，须同时排除区外指回来的连接。
	for i := range req.Objects {
		if i >= start && i < end {
			continue
		}
		obj := &req.Objects[i]
		input, output := int(obj.Building.InputObjIdx), int(obj.Building.OutputObjIdx)
		if obj.Module == r.Module || input >= start && input < end || output >= start && output < end {
			return 0, 0, 0
		}
	}
	step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	low, high := 250, -250
	for i := start; i < end; i++ {
		obj := req.Objects[i]
		b := obj.Building
		if int(b.Index) != i || i != r.Tower && (b.ItemID == 2104 || b.ItemID == 2103) {
			return 0, 0, 0
		}
		for _, index := range []int32{b.InputObjIdx, b.OutputObjIdx} {
			if index >= 0 && (int(index) < start || int(index) >= end) {
				return 0, 0, 0
			}
		}
		for _, pos := range []Position{obj.First, obj.Second} {
			row := int(math.Round(pos.Latitude / float64(step)))
			low, high = min(low, row), max(high, row)
		}
	}
	if low < -249 || high > 249 {
		return 0, 0, 0
	}
	width := 0
	for _, b := range latitudeBands(low, high) {
		width = gcd(width, b.segments*5)
	}
	return start, end, width
}

// shorter 职责：按现有供需塔和原版满载时窗筛选独立工区的短程位置。
// 使用：同一纬度最多试六十四个公约经格，优先减少整塔占机。
// 边界：仅给出候选，货量、对端抢占、配船、充电与电网由新图完整复测。
func (r *CompactFleetRepair) shorter(ctx context.Context, req *Request, catalog *placement.Catalog, options ProductionOptions, blocked dispatchConflict, start, end, width int) bool {
	type site struct {
		shift int
		load  float64
	}
	var sites []site
	cargo, speed := float64(options.DroneCargo), options.DroneSpeed
	items := slices.Sorted(maps.Keys(blocked.slots))
	for k := 1; k < min(width, 64); k++ {
		if ctx.Err() != nil {
			return false
		}
		shift := k * width / min(width, 64)
		pos := r.Origin
		pos.Longitude += 2 * math.Pi * float64(shift) / float64(width)
		load := compactTowerLoad(req, r.Tower, pos, items, blocked, cargo, speed)
		if load > 0 && load <= 99 {
			sites = append(sites, site{shift, load})
		}
	}
	if len(sites) == 0 {
		return false
	}
	slices.SortStableFunc(sites, func(a, b site) int { return cmp.Compare(a.load, b.load) })
	other := *req
	other.Objects = req.Objects[:start]
	occupied := manufacturingObstacles(&other, catalog, false)
	occupied.addManufacturing(req.Objects[end:], catalog)
	occupied.addElevatedBeltObstacles(req.Objects[:start], catalog)
	occupied.addElevatedBeltObstacles(req.Objects[end:], catalog)
	moved := make([]Object, end-start)
	for _, s := range sites {
		if search.Checkpoint(ctx) != nil {
			return false
		}
		copy(moved, req.Objects[start:end])
		rotateCompactModule(moved, s.shift, width)
		if !req.siteOccupied(ctx, moved, occupied, catalog) && !req.terrainConflict(moved, catalog) {
			r.Shift = s.shift
			return true
		}
	}
	return false
}

// compactTowerLoad 职责：把同一塔上的收发货流一并重算。使用：给短航程候选排序。
// 边界：依照实际对端最大可供量由远至近分配，不使用平均塔距。
func compactTowerLoad(req *Request, tower int, pos Position, items []int, blocked dispatchConflict, cargo, speed float64) float64 {
	var load float64
	for _, item := range items {
		group := blocked.slots[item]
		if !group.active {
			continue
		}
		for _, point := range group.sources {
			if point.tower == tower && point.rate > 0 {
				load += dispatchLoadAt(req, pos, tower, group.sinks, min(group.rate, point.rate), cargo, speed, nil)
			}
		}
		for _, point := range group.sinks {
			if point.tower == tower && point.rate > 0 {
				load += dispatchLoadAt(req, pos, tower, group.sources, min(group.rate, point.rate), cargo, speed, nil)
			}
		}
	}
	return load
}

// move 职责：在收货和发电前恢复获选位移。使用：新制造布局已落位且未分配船队时。
// 边界：原塔位置、工区归属和共同格位必须仍然有效，不移动其他设备。
func (r *CompactFleetRepair) move(req *Request) bool {
	if r.Mine != nil {
		return r.moveMineCluster(req)
	}
	start, end, width := r.span(req)
	if r.Shift <= 0 || r.Shift >= width || r.Limit != 0 {
		return false
	}
	rotateCompactModule(req.Objects[start:end], r.Shift, width)
	return true
}

// rotateCompactModule 职责：全工区沿经线格同时平移。使用：选址试算和最终应用。
// 边界：纬度、高度、朝向和所有带路连接保持不变，浮点经度由整图统一处理接缝。
func rotateCompactModule(objects []Object, shift, width int) {
	delta := 2 * math.Pi * float64(shift) / float64(width)
	for i := range objects {
		objects[i].First.Longitude += delta
		objects[i].Second.Longitude += delta
	}
}
