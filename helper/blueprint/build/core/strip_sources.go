package build

// 文件职责：组装冶炼和化工上游条带。使用：按原料及产出约束选择候选布局。边界：只提交通过实际几何核验的布局。

import (
	"context"
	"fmt"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

type stripSourceStage struct {
	owner, count int
	production   productionLine
	recipe       quant.Recipe
	raw, dose    materialRate
	outputs      []materialRate
}

type stripSourceRack struct {
	unit stripUnit
	line *line
}

func stripSourceError(reason string) error {
	return &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "上游熔炼化工块：" + reason}
}

// buildStripSources commits all entities and machine registrations together.
// The returned ports are the only external boundary. Power belongs to the caller.
func (b *builder) buildStripSources(ctx context.Context, input *PreparedInput, plan stripCasimirPlan) (stripUnit, error) {
	var empty stripUnit
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if input == nil || input.graph == nil || b.setting.UseMixed || b.setting.EnableFlowMonitor {
		return empty, stripSourceError("缺少纯料及规范量化图")
	}
	smelter, err := stripSourcePlan(input, plan.smelt, 9, 1, []int{plan.crystal})
	if err != nil {
		return empty, err
	}
	chemical, err := stripSourcePlan(input, plan.chemical, 3, 4, []int{plan.casimir, plan.casimir})
	if err != nil {
		return empty, err
	}
	dose := productionSprayItem(smelter.production)
	if dose == 0 || dose != productionSprayItem(chemical.production) {
		return empty, stripSourceError("两道工序须使用同一实际供剂")
	}
	capacity, err := transport.BeltCapacityRat(b.setting.BeltLv)
	if err != nil {
		return empty, err
	}
	for _, stage := range []stripSourceStage{smelter, chemical} {
		if exact.Cmp(stage.raw, capacity) > 0 || slices.ContainsFunc(stage.outputs, func(rate materialRate) bool { return exact.Cmp(rate, capacity) > 0 }) {
			return empty, stripSourceError("一条实物原料或产物带容量不足")
		}
	}
	if exact.Cmp(exact.Add(smelter.dose, chemical.dose), capacity) > 0 {
		return empty, stripSourceError("共享供剂带容量不足")
	}
	var selected []*line
	var failure error
	bestArea := 441
	rowLimit := b.setting.productionRowLimit(smelter.production.MachineType)
	for _, banks := range []struct {
		columns                int
		shortSouth, thirdInGap bool
	}{{5, false, false}, {6, false, false}, {7, false, false}, {5, true, false}, {6, true, false}, {7, true, false}, {3, false, false}, {3, false, true}} {
		if banks.columns > rowLimit {
			continue
		}
		for _, format := range []int{0, 1, 2} {
			for _, shortOutlet := range []bool{false, true} {
				if err := ctx.Err(); err != nil {
					return empty, err
				}
				unit, lines, err := b.tryStripSourceRacks(ctx, smelter, chemical, banks.columns, banks.shortSouth, shortOutlet, banks.thirdInGap, format, bestArea)
				if err != nil {
					if failure == nil {
						failure = err
					}
					continue
				}
				area := stripSourceArea(unit.entities)
				if area < bestArea {
					empty, selected, bestArea = unit, lines, area
				}
			}
		}
	}
	if len(selected) == 0 {
		if failure == nil {
			return empty, stripSourceError("排长与占地限制下没有可装配的炉排")
		}
		return empty, failure
	}
	b.all = append(b.all, empty.entities...)
	b.machineLines = append(b.machineLines, selected...)
	return empty, nil
}

func (b *builder) tryStripSourceRacks(ctx context.Context, smelter, chemical stripSourceStage, columns int, shortSouth, shortOutlet, thirdInGap bool, format, limit int) (stripUnit, []*line, error) {
	local, err := newBuilder(b.setting)
	if err != nil {
		return stripUnit{}, nil, err
	}
	local.generationCtx = ctx
	local.policy = &assemblyPolicy{density: densityStandard, mode: 4, groundRowGeometry: true, sharedSupply: true, neighborPacking: true}
	facts, err := loadAssemblyFacts()
	if err != nil {
		return stripUnit{}, nil, err
	}
	var a stripSourceRack
	if thirdInGap {
		six := smelter
		six.count = 6
		six.raw = exact.MustQuo(exact.Mul(smelter.raw, exact.Int(2)), exact.Int(3))
		six.outputs = []materialRate{exact.MustQuo(exact.Mul(smelter.outputs[0], exact.Int(2)), exact.Int(3))}
		a, err = local.buildStripSmeltBank(six, facts.geometry[1], 3, 3, false, true, shortOutlet)
	} else if columns == 3 {
		a, err = local.buildStripSmeltFold(ctx, smelter, facts.geometry[1])
	} else {
		a, err = local.buildStripSmeltBank(smelter, facts.geometry[1], columns, smelter.count-columns, shortSouth, true, shortOutlet)
	}
	if err != nil {
		return stripUnit{}, nil, err
	}
	first := a.line

	local.all = nil
	local.owner = chemical.owner
	g, ok := planShortMachineRack(chemical.production, chemical.recipe, local.setting, local.policy)
	if format == 1 {
		g, ok, err = local.ribbonChemicalRack(chemical.production, chemical.recipe)
	} else if ok {
		if format == 2 {
			g.paired = false
		}
		g, err = local.ribbonRackPitch(g, chemical.production)
	}
	if err != nil {
		return stripUnit{}, nil, err
	}
	if !ok {
		return stripUnit{}, nil, stripSourceError("化工厂没有可装配的三道实际料轨")
	}
	last, err := local.buildShortMachineRack(chemical.production, chemical.recipe, chemical.count, g)
	if err != nil {
		return stripUnit{}, nil, err
	}
	c, err := local.finishStripSourceRack(chemical, last, true, shortOutlet)
	if err != nil {
		return stripUnit{}, nil, err
	}
	dose := productionSprayItem(smelter.production)
	unit, err := local.placeSourceRacks(ctx, a, c, dose, exact.Add(smelter.dose, chemical.dose), limit)
	if err != nil {
		return stripUnit{}, nil, err
	}
	if thirdInGap {
		unit, err = local.fitStripThirdRow(ctx, unit, first, smelter, facts.geometry[1], limit)
		if err != nil {
			return stripUnit{}, nil, err
		}
	}
	root := unit.ports[len(unit.ports)-1].tip
	for _, line := range []*line{first, last} {
		line.coaterInput = root
		if err := local.annotateLineProductionRates(line); err != nil {
			return stripUnit{}, nil, err
		}
	}
	return unit, []*line{first, last}, nil
}

// stripSourcePlan checks the scaled configured dose and all actual recipe
// tracks against their original normative edges.
func stripSourcePlan(input *PreparedInput, owner, count, kind int, outputs []int) (stripSourceStage, error) {
	s := stripSourceStage{owner: owner, count: count}
	p := input.request.productions
	if owner < 0 || owner >= len(p) {
		return s, stripSourceError("产线下标越界")
	}
	s.production = p[owner]
	r, err := datasetRecipeForProduction(input.dataset, s.production)
	if err != nil {
		return s, err
	}
	s.recipe = r
	if s.production.MachineType != kind || s.production.MachineCount < count || len(r.Items) != 1 ||
		len(r.Results) != len(outputs) || recipeHasMachineRecycle(r) || s.production.Capacity == nil ||
		s.production.Capacity.Basis != quant.ProductionCapacityBasisConfiguredFullLoad {
		return s, stripSourceError("配方没有相应的单原料满载实体")
	}
	nodes := map[int]string{}
	for _, node := range input.graph.Nodes {
		if node.Kind == "production" {
			nodes[node.ProductionIndex] = node.ID
		}
	}
	node := nodes[owner]
	if node == "" {
		return s, stripSourceError("缺少实际生产节点")
	}
	share := exact.Frac(int64(count), int64(s.production.MachineCount))
	rate := func(edgeside map[int]materialRate, item int, from, to, kind string) (materialRate, error) {
		want := edgeside[item]
		actual := exact.Zero()
		for _, e := range input.graph.Edges {
			if e.ItemID == item && e.FlowKind == kind && (from == "" || e.SourceNodeID == from) &&
				(to == "" || e.TargetNodeID == to) {
				actual = exact.Add(actual, edgeAmount(e))
			}
		}
		if !exact.IsPositive(want) || !exact.Equal(actual, want) {
			return exact.Zero(), stripSourceError(fmt.Sprintf("物料 %d 的规范边和配置毛流不一致", item))
		}
		return exact.Mul(want, share), nil
	}
	s.raw, err = rate(s.production.facts.ConfiguredGrossInputs, r.Items[0], "", node, "external-input")
	if err != nil {
		return s, err
	}
	s.dose, err = rate(s.production.facts.ConfiguredGrossInputs, productionSprayItem(s.production), "", node, "external-input")
	if err != nil {
		return s, err
	}
	for i, item := range r.Results {
		if nodes[outputs[i]] == "" {
			return s, stripSourceError("缺少产物真实下游")
		}
		flow, err := rate(s.production.facts.ConfiguredGrossOutputs, item, node, nodes[outputs[i]], "internal")
		if err != nil {
			return s, err
		}
		s.outputs = append(s.outputs, flow)
	}
	return s, nil
}
