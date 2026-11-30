package build

// 文件职责：为小型物流塔制造组保留用户指定一级臂，规划并联槽和逐机独立满载证明。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// mallStarterEligible 只在有真实制造单元求解和终检的范围延后固定机列容量判断。
func mallStarterEligible(req Request, policy *assemblyPolicy) bool {
	if req.Mode != 3 || req.Setting.InserterLv != 1 || req.Plan.MachineCount > 24 {
		return false
	}
	if req.SurfaceLayout != nil {
		if req.search == nil {
			return false
		}
		if selection, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone); ok && selection.tier >= 4 {
			return false
		}
	}
	return mallCellsEligible(&PreparedInput{request: req, policy: policy})
}

func mallStarterArmCount(full float64, level int) int {
	return max(1, int(math.Ceil((full-1e-6)/inserterCapacityPerMinute(level, 1))))
}

// mallStarterSlotBound 对已知无回流的原型证明最少槽数能落入实际槽目录。具体净空与臂跨度须由正式几何和终检核验。
func mallStarterSlotBound(p quant.Production, recipe quant.Recipe, level int) bool {
	if p.Capacity == nil || p.MachineCount <= 0 || len(recipe.Results) != 1 || recipeHasMachineRecycle(recipe) {
		return false
	}
	var slots int
	for _, flows := range [][]quant.ItemRate{p.Capacity.GrossInputs, p.Capacity.GrossOutputs} {
		for _, flow := range flows {
			if !finitePositive(flow.RatePerMinute) {
				return false
			}
			slots += mallStarterArmCount(flow.RatePerMinute/float64(p.MachineCount), level)
		}
	}
	work, err := newBuilder(Setting{BeltLv: 1, InserterLv: level})
	if err != nil {
		return false
	}
	prototypes, err := work.machineDirectPrototypes([]int{p.MachineID})
	return err == nil && slots <= len(prototypes[0].slots[0])
}

// mallStarterRequired 启用真实替代方案的条件是此档位至少有一种配方无法通过固定机列方案。
func mallStarterRequired(input *PreparedInput) bool {
	if !mallStarterEligible(input.request, input.policy) {
		return false
	}
	for _, p := range input.request.Plan.Productions {
		recipe, err := datasetRecipeForProduction(input.dataset, p)
		if err == nil {
			_, needsInserter := transportUpgradeNeeds(validateMachineInserterCapacity(p, recipe, input.request.Setting))
			if needsInserter && mallStarterSlotBound(p, recipe, input.request.Setting.InserterLv) {
				return true
			}
		}
	}
	return false
}

func mallPortRates(p quant.Production, item, side int) (planned, full float64) {
	actual, gross := p.Outputs, p.Capacity.GrossOutputs
	if side == 1 {
		actual, gross = p.Inputs, p.Capacity.GrossInputs
	}
	return productionItemRate(actual, item), productionItemRate(gross, item)
}

func mallPortLaneCount(route *transportRoute, productions []quant.Production, level int) ([2]int, [2]float64, error) {
	counts := [2]int{1, 1}
	var gross [2]float64
	for side, row := range []*transportRow{route.from, route.to} {
		if row == nil {
			continue
		}
		_, upper := mallPortRates(productions[row.owner], route.edge.ItemID, side)
		planned, _ := mallPortRates(row.info, route.edge.ItemID, side)
		full := upper / float64(productions[row.owner].MachineCount)
		if !finitePositive(full) || !finitePositive(planned) || planned > full+1e-6 {
			return counts, gross, mallUnsupported("实体并联臂缺少可信逐机工况")
		}
		counts[side] = mallStarterArmCount(full, level)
		gross[side] = route.rate * full / planned
	}
	return counts, gross, nil
}

type mallPortPart struct {
	bands [2]uint8
	share float64
}

// mallPortPartition 切分两个并联端的共同份额区间，重叠分段只生成一次。
func mallPortPartition(counts [2]int) []mallPortPart {
	total := counts[0] * counts[1]
	var parts []mallPortPart
	for start := 0; start < total; {
		var bands [2]uint8
		next := total
		for side, n := range counts {
			if n < 2 {
				continue
			}
			width := total / n
			band := start/width + 1
			bands[side] = uint8(band)
			next = min(next, band*width)
		}
		parts = append(parts, mallPortPart{bands, float64(next-start) / float64(total)})
		start = next
	}
	return parts
}

// splitMallStarterPorts 守恒分割规范流量，同时给每个槽独立的满载预算。
func splitMallStarterPorts(plan *periodicPlan, productions []quant.Production, level int) error {
	original := plan.routes
	plan.routes, plan.wires = nil, nil
	for _, row := range plan.facts.rows {
		row.outputs = nil
	}
	for _, route := range original {
		counts, gross, err := mallPortLaneCount(route, productions, level)
		if err != nil {
			return err
		}
		for _, part := range mallPortPartition(counts) {
			work := *route
			work.rate *= part.share
			work.mallPortBand = part.bands
			for side := range gross {
				work.mallGrossRate[side] = gross[side] * part.share
			}
			plan.routes = append(plan.routes, &work)
			if work.from != nil {
				work.from.outputs = append(work.from.outputs, &work)
			}
			if work.from != nil && work.to != nil {
				plan.wires = append(plan.wires, machineDirectWire{plan.facts.names[work.from], plan.facts.names[work.to], &work})
			}
		}
	}
	return nil
}

// checkMallStarterGross 逐实机重放一种配置满载工况，其他机器保留已验证的计划预算。
// 真实带核算保留共同路径上的其余规划流量，满载的两方向臂容量独立计算。
func (b *builder) checkMallStarterGross(productions []quant.Production, totals map[periodicMachineMaterial]float64) error {
	armLoads := map[*placed][2]float64{}
	base := map[*placed]float64{}
	increments := map[*placed]map[*placed]float64{}
	for _, route := range b.transportRoutes {
		track := [2][]*placed{route.path, route.sharedPath}
		for _, path := range track {
			for _, belt := range path {
				base[belt] += route.rate
			}
		}
		for side, row := range []*transportRow{route.from, route.to} {
			if row == nil {
				continue
			}
			machine := row.line.machines[0]
			p := productions[row.owner]
			_, maximum := mallPortRates(p, route.edge.ItemID, side)
			full := maximum / float64(p.MachineCount)
			actual := totals[periodicMachineMaterial{machine, route.edge.ItemID, side == 0}]
			if !finitePositive(full) || !finitePositive(actual) || actual > full+1e-6 {
				return mallUnsupported("逐机独立满载缺少实际配方物料")
			}
			work := route.rate * full / actual
			arm := route.machineEnds[side]
			rate := armLoads[arm]
			rate[side] += work
			armLoads[arm] = rate
			capacity, err := flyEntityInserterCapacity(arm)
			if err != nil || rate[side] > capacity+1e-6 {
				return &blueprint.Error{Code: "GEN_E_INSERTER_CAPACITY", Message: fmt.Sprintf("配方%d 物品%d 逐机满载在单根真实臂上需 %.3f/min，已安装臂能力 %.3f/min", p.RecipeID, route.edge.ItemID, rate[side], capacity)}
			}
			if increments[machine] == nil {
				increments[machine] = map[*placed]float64{}
			}
			for _, path := range track {
				for _, belt := range path {
					increments[machine][belt] += max(0, work-route.rate)
				}
			}
		}
	}
	for _, loads := range increments {
		for belt, extra := range loads {
			if extra+base[belt] > b.logistics.BeltCapacityPerMinute+1e-6 {
				return &blueprint.Error{Code: "GEN_E_BELT_CAPACITY", Message: "逐机配置满载与共轨计划份额之和超过实际单带容量"}
			}
		}
	}
	return nil
}

// mallStarterMatchWires 让同一根直递臂满足两端独立满载，仍由局部实际槽对算跨度。
func mallStarterMatchWires(original []machineDirectWire) []machineDirectWire {
	var wires []machineDirectWire
	for index, wire := range original {
		full := max(wire.route.mallGrossRate[0], wire.route.mallGrossRate[1])
		if full <= wire.route.rate {
			continue
		}
		if wires == nil {
			wires = append([]machineDirectWire(nil), original...)
		}
		route := *wire.route
		route.rate = full
		wires[index].route = &route
	}
	if wires == nil {
		return original
	}
	return wires
}
