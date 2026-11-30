package build

// 文件职责：从规范物料图生成逐机工况和有界局部制造组。保留原配方、原机器和规范边身份。

import (
	"context"
	"math"
	"slices"
	"sort"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

const mallCellKind = "mall-machine-cells"
const mallFactoryLimit = 64
const mallPrimaryCellSize = 3

// MallCellSpec 指明局部设备预算与完整制造组的端口方向偏好。
type MallCellSpec struct {
	// FanInTower 优先保留两个满载生产端汇入的局部直递，独立双目标由实塔收货。
	FanInTower bool `json:"fanInTower,omitempty"`
	// RatioCells 将确定的 1:2:1 份额保留在同一实体组。
	RatioCells bool `json:"ratioCells,omitempty"`
	// TowerInfill 在单塔能承载全部真实边界份额时搜索厂体空隙。
	TowerInfill bool `json:"towerInfill,omitempty"`
	MachinesPerCell int `json:"machinesPerCell"`
	Profile         int `json:"profile"`
	// SharedFurnaceRows 把同配方的炉组排在完整进出料轨两侧，其余工序按实际直递和带端分组。
	SharedFurnaceRows bool `json:"sharedFurnaceRows,omitempty"`
}

func mallCellCandidates(machineCount int) []MallCellSpec {
	if machineCount > 24 {
		return []MallCellSpec{
			{MachinesPerCell: 4, Profile: 0, SharedFurnaceRows: true},
			{MachinesPerCell: 5, Profile: 1, SharedFurnaceRows: true},
			{MachinesPerCell: 4, Profile: 0}, {MachinesPerCell: 5, Profile: 1}, {MachinesPerCell: 3, Profile: 2},
		}
	}
	var result []MallCellSpec
	for _, machines := range []int{mallPrimaryCellSize, 4, 2} {
		for profile := range 3 {
			result = append(result, MallCellSpec{MachinesPerCell: machines, Profile: profile})
		}
	}
	return result
}

func mallUnsupported(reason string) error {
	return &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "多工序制造组：" + reason}
}

// mallCellsEligible 仅接受小型、可分配的地面独立配方。其它输入仍由原候选执行。
func mallCellsEligible(input *PreparedInput) bool {
	if input == nil || input.policy == nil || input.policy.separateBelts {
		return false
	}
	r := input.request
	if input.policy.separateBelts || (r.Mode != 1 && r.Mode != 3) || r.Setting.EnableIntermediateBuffer ||
		r.Setting.EnableFlowMonitor || r.Setting.UseMixed || len(r.Plan.Targets) == 0 || len(r.Plan.Leftovers) != 0 ||
		r.Setting.RequestStationWarpers ||
		len(r.Plan.Productions) < 3 || r.Plan.MachineCount > mallFactoryLimit || !stationCellSurfaceAvailable(input) ||
		r.SurfaceLayout != nil && r.SurfaceLayout.polarRoot {
		return false
	}
	repeat := false
	for _, p := range r.Plan.Productions {
		if p.MachineCount < 1 || p.IncreasePoints != 0 || p.MachineType < 1 || p.MachineType > 2 ||
			p.Capacity == nil || p.Capacity.Basis != quant.ProductionCapacityBasisConfiguredFullLoad {
			return false
		}
		repeat = repeat || p.MachineCount > 1
	}
	return repeat || len(r.Plan.Targets) > 1
}

// mallMachineShares 尝试按规范边的原顺序，将整个下游需求分配给独占机器。
// 没有完整分割时，均分保留所有原机器和下游份额，物理转运可继续走真实带。
func mallMachineShares(machineCount int, fullPerMachine, total float64, demands []float64) []float64 {
	out := make([]float64, machineCount)
	for i := range out {
		out[i] = 1 / float64(machineCount)
	}
	if machineCount <= 1 || len(demands) < machineCount || !finitePositive(total) || !finitePositive(fullPerMachine) {
		return out
	}
	var cursor int
	whole := make([]float64, machineCount)
	for i, v := range demands {
		if !finitePositive(v) || v > fullPerMachine+1e-6 {
			return out
		}
		if whole[cursor] > 0 && (whole[cursor]+v > fullPerMachine+1e-6 || len(demands)-i == machineCount-cursor-1) {
			cursor++
			if cursor >= machineCount {
				return out
			}
		}
		whole[cursor] += v
	}
	if cursor != machineCount-1 {
		return out
	}
	sum := 0.
	for _, v := range whole {
		sum += v
	}
	if math.Abs(sum-total) > 1e-6 {
		return out
	}
	for i, v := range whole {
		out[i] = v / total
	}
	return out
}

func mallScaleRates(values []quant.ItemRate, share float64) []quant.ItemRate {
	result := slices.Clone(values)
	for i := range result {
		result[i].RatePerMinute *= share
	}
	return result
}

// planMallRows 先在既有规范图上取得真实机器份额，再按流向和连接权重组成局部单元。
func (b *builder) planMallRows(ctx context.Context, input *PreparedInput, limit int, fullRows bool) (periodicPlan, [][]int, error) {
	if !mallCellsEligible(input) || limit < 2 || limit > machineDirectMaxRows {
		return periodicPlan{}, nil, mallUnsupported("请求的设备、附件、纬带或单元容量超出范围")
	}
	facts := machineDirectFacts{names: map[*transportRow]int{}}
	byOwner := map[int][]float64{}
	nodeOwner := map[string]int{}
	for _, node := range b.flowGraph.Nodes {
		if node.Kind == "production" {
			nodeOwner[node.ID] = node.ProductionIndex
		}
	}
	for _, edge := range b.flowGraph.Edges {
		if owner, ok := nodeOwner[edge.SourceNodeID]; ok {
			byOwner[owner] = append(byOwner[owner], edge.RatePerMinute)
		}
	}
	var items []int
	for _, owner := range b.flowGraph.ProductionOrder {
		p := input.request.Plan.Productions[owner]
		r, err := datasetRecipeForProduction(input.dataset, p)
		if err != nil {
			return periodicPlan{}, nil, err
		}
		if len(r.Results) != 1 || recipeHasMachineRecycle(r) {
			return periodicPlan{}, nil, mallUnsupported("当前局部适配只接收无回流的单产物配方")
		}
		item := r.Results[0]
		full := productionItemRate(p.Capacity.GrossOutputs, item) / float64(p.MachineCount)
		rate := productionItemRate(p.Outputs, item)
		if !finitePositive(full) || !finitePositive(rate) || rate > full*float64(p.MachineCount)+1e-6 {
			return periodicPlan{}, nil, mallUnsupported("计划产物不能分配给已声明的整数设备")
		}
		shares := mallMachineShares(p.MachineCount, full, rate, byOwner[owner])
		if fullRows {
			// 可独立供料的整机先领满载份额，剩余一台领实际尾数。未受支持的取整方案沿用原分配。
			remaining := rate - full*float64(p.MachineCount-1)
			if finitePositive(remaining) && remaining <= full+1e-6 {
				for i := range shares {
					shares[i] = full / rate
				}
				shares[len(shares)-1] = remaining / rate
			}
		}
		for _, share := range shares {
			work := p
			work.MachineCount = 1
			work.ExactMachineCount *= share
			work.Inputs, work.Outputs = mallScaleRates(p.Inputs, share), mallScaleRates(p.Outputs, share)
			row := &transportRow{owner: owner, count: 1, info: work, recipe: r}
			facts.names[row] = len(facts.rows)
			facts.rows = append(facts.rows, row)
			items = append(items, p.MachineID)
		}
	}
	capacity := b.logistics.BeltCapacityPerMinute
	parts, err := planTransportAllocations(ctx, b.flowGraph, facts.rows, capacity, capacity, false, len(facts.rows) > 24)
	if err != nil {
		return periodicPlan{}, nil, err
	}
	plan := periodicPlan{copies: 1, facts: facts}
	for _, part := range parts {
		route := &transportRoute{edge: b.flowGraph.Edges[part.edge], rate: part.rate, inputRole: recipeInputRole}
		if part.from >= 0 {
			route.from = facts.rows[part.from]
			route.from.outputs = append(route.from.outputs, route)
		}
		if part.to >= 0 {
			route.to = facts.rows[part.to]
		}
		switch route.edge.FlowKind {
		case "internal":
			if route.from == nil || route.to == nil || route.from == route.to {
				return periodicPlan{}, nil, mallUnsupported("内部份额没有两个不同生产端")
			}
			plan.wires = append(plan.wires, machineDirectWire{part.from, part.to, route})
		case "external-input":
			if route.from != nil || route.to == nil {
				return periodicPlan{}, nil, mallUnsupported("外供原料缺少实际消费端")
			}
		case "target-output":
			if route.from == nil || route.to != nil {
				return periodicPlan{}, nil, mallUnsupported("目标未从真实生产机输出")
			}
		default:
			return periodicPlan{}, nil, mallUnsupported("物料用途超出当前组支持")
		}
		plan.routes = append(plan.routes, route)
	}
	if refineryMallMode(ctx) {
		plan = refineryMallReserveFurnaceShares(plan)
	}
	plan.facts.prototypes, err = b.machineDirectPrototypes(items)
	if err != nil {
		return periodicPlan{}, nil, err
	}
	if len(plan.wires) == 0 {
		return periodicPlan{}, nil, mallUnsupported("不存在可进行邻接分组的工序")
	}
	return plan, mallPartition(plan, limit), nil
}

// mallPartition 围绕高权重规范边生长有界连通组。同一实际设备只领一个分组。
func mallPartition(plan periodicPlan, limit int) [][]int {
	group := make([]int, len(plan.facts.rows))
	size := make([]int, len(group))
	for i := range group {
		group[i], size[i] = i, 1
	}
	wires := slices.Clone(plan.wires)
	sort.SliceStable(wires, func(i, j int) bool {
		a, c := wires[i], wires[j]
		// 独占边优先保留机对机，分流边交给同料带。
		s := func(w machineDirectWire) float64 {
			return 100/float64(len(w.route.from.outputs)) + w.route.rate
		}
		return s(a) > s(c)
	})
	for _, w := range wires {
		a, c := group[w.from], group[w.to]
		if a == c || size[a]+size[c] > limit {
			continue
		}
		for i, value := range group {
			if value == c {
				group[i] = a
			}
		}
		size[a] += size[c]
		size[c] = 0
	}
	var out [][]int
	index := map[int]int{}
	for i, root := range group {
		j, ok := index[root]
		if !ok {
			j = len(out)
			index[root] = j
			out = append(out, nil)
		}
		out[j] = append(out[j], i)
	}
	return out
}
