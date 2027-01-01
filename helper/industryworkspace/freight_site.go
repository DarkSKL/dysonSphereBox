package industryworkspace

// 文件职责：在固定货单内挑选仍能保持原矿路产能的收发塔布局。
// 使用：核价后实装、收发分离和增补收货槽。边界：不同分工可以另选矿区，已验收的整星重建才逐矿种保底。

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

// checkRetainedMining 逐货核实最终接带速率，某一种矿的增量不能抵另一种的缺口。
func checkRetainedMining(base, built *verifiedConstruction) error {
	if base == nil || built == nil {
		return fmt.Errorf("缺少原图或新图的实装采集记录")
	}
	if len(base.layout.Mining) == 0 {
		return nil
	}
	delta := make(map[int]float64)
	for _, m := range base.layout.Mining {
		if !(m.RatePerMinute >= 0) || math.IsInf(m.RatePerMinute, 0) {
			return fmt.Errorf("原图物品 %d 的采集速率无效", m.ItemID)
		}
		delta[m.ItemID] -= m.RatePerMinute
	}
	for _, m := range built.layout.Mining {
		if !(m.RatePerMinute >= 0) || math.IsInf(m.RatePerMinute, 0) {
			return fmt.Errorf("新图物品 %d 的采集速率无效", m.ItemID)
		}
		delta[m.ItemID] += m.RatePerMinute
	}
	for _, m := range base.layout.Mining {
		if rate := delta[m.ItemID]; !(rate >= -1e-6) || math.IsInf(rate, 0) {
			return fmt.Errorf("物品 %d 的实接开采能力下降 %.6g 件/分", m.ItemID, -rate)
		}
	}
	return nil
}

// exportTrialKey 仅标记已有整案回退点的首轮发货塔拆分。真实补槽、收发隔离以及恢复原图后不能沿用。
type exportTrialKey struct{}

// buildFreightSite 对机位、供电退件和实接缩量使用同一组有界后备。
// 逻辑流：沿用原布局 => 必要时单设收货中继 => 固定工地的多工序布局再独立试一次。
// 边界：原图底线只适用于选定的分工，报价阶段可以按新合同回放部分矿路。候选通过后仍做整星终验。
func buildFreightSite(ctx context.Context, input planet.ProductionRequest, witness *planet.MiningWitness, base *verifiedConstruction,
	build func(context.Context, planet.ProductionRequest, *planet.MiningWitness) (industryplan.PlanetActual, error)) (industryplan.PlanetActual, error) {
	// 单货偏好已有可回退的原图，允许比较原有直连和独立收货选择，但不重复冷排制造模板。
	// 补仓、收发和航线实装也可能要求单货，只有偏好入口显式置位才缩短搜索。
	probe := input.Options.ProbeSeparateShipments && input.Options.SingleVesselCargo && base != nil &&
		len(input.Options.ArrivalRates) == 0 && len(input.Options.ArrivalWarehouses) == 0 && len(input.Options.SailingRoutes) == 0
	input.Options.ProbeSeparateShipments = probe
	input.Options.RepairFreightBlocks = true
	// 已验收的选择优先沿用。只在收发确实需要隔离时再比较另一种直连方向。
	compareInbound := base != nil && len(input.Plan.Inbound) > 0 && slices.ContainsFunc(input.Options.SeparateExportPairs, func(pair [2]int) bool { return pair[1] < 0 })
	if compareInbound {
		input.Options.PreferDirectInbound = base.preferDirectInbound
	}
	arrivals := base != nil && (len(input.Options.ArrivalRates) > 0 || len(input.Options.ArrivalWarehouses) > 0)
	attempt := func(c context.Context, in planet.ProductionRequest) (industryplan.PlanetActual, error, bool) {
		if err := c.Err(); err != nil {
			return industryplan.PlanetActual{}, err, false
		}
		actual, err := build(c, in, witness)
		// 固定工地在拆收发或补仓后已不能迁星。原模板被撤销或初筛超时，只说明快速布局失败。
		// 在本次实装的同一合同上恢复全部纬区与原模板候选。可选独立发货始终保留原图，无需冷排。
		var layout *industryplan.FactoryPlacementError
		var placement *planet.Error
		if err != nil && c.Err() == nil && !probe && !in.Options.ProbeArrivalLayout && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) &&
			(errors.As(err, &layout) || errors.As(err, &placement) && placement.Code == "PLANET_FACTORY_SITE") {
			in.Plan.CenterRegionsOnly, in.Plan.DeferFactoryFallback, in.Plan.RetryFactoryTemplates = false, false, true
			actual, err = build(planet.WithTemplateCache(c), in, witness)
		}
		if c.Err() != nil {
			return industryplan.PlanetActual{}, c.Err(), false
		}
		if err != nil {
			var overload *industryplan.LocalFleetError
			var power *industryplan.PowerLoadError
			var site *planet.Error
			return actual, err, errors.As(err, &overload) || errors.As(err, &power) || (arrivals || probe || compareInbound) && errors.As(err, &site) && site.Code == "PLANET_FLEET_SITE"
		}
		if base != nil {
			built, _ := actual.Artifact.(*verifiedConstruction)
			if err := checkRetainedMining(base, built); err != nil {
				return industryplan.PlanetActual{}, err, built != nil
			}
		}
		return actual, nil, false
	}
	finished := func(err error) bool {
		return err == nil || ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
	}
	// 只由首次实测决定是否需要后备。某个备选缺塔位、机位或留下矿量缺口，不能否定其他互不依赖的构型。
	type preference struct{ isolated, single, direct, nearby bool }
	initial := preference{input.Options.IsolateInbound, input.Options.SingleVesselCargo, input.Options.PreferDirectInbound, base != nil && base.nearbyFreight}
	choices := []preference{initial}
	add := func(choice preference) {
		if !slices.Contains(choices, choice) {
			choices = append(choices, choice)
		}
	}
	if len(input.Plan.Inbound) > 0 {
		// 可选的单货首轮没有找到合格布局，不代表完整搜索也失败。只在有多种实发货时保留该后备。
		canSplit := !probe && compareInbound && len(input.Plan.OutboundFleet) > 1
		if canSplit && !initial.single {
			other := initial
			other.single = true
			add(other)
		}
		// 在已核实收发禁连的工地，先试独立的短程中继，仍须按原合同验收整星。
		if !probe && compareInbound && len(input.Plan.OutboundFleet) > 0 {
			add(preference{true, initial.single, false, !initial.nearby})
			add(preference{false, initial.single, true, !initial.nearby})
		}
		if compareInbound && !initial.isolated {
			add(preference{false, initial.single, !initial.direct, initial.nearby})
		}
		if !initial.isolated || arrivals || canSplit {
			add(preference{!initial.isolated, initial.single, initial.direct, initial.nearby})
		}
		if arrivals && initial.single || canSplit {
			add(preference{initial.isolated, !initial.single, initial.direct, initial.nearby})
			add(preference{!initial.isolated, !initial.single, initial.direct, initial.nearby})
		}
		if compareInbound {
			for _, choice := range choices {
				choice.direct = !choice.direct
				add(choice)
			}
		}
	}
	// 先跑完已有候选和必要的冷模板后备，仍有退件时再补齐换分货策略与中继距离的组合。
	// 不增加首次报价或可选分货的试排次数，不把后备构型提前到已验证的原图之前。
	established := len(choices)
	if !probe && compareInbound && len(input.Plan.OutboundFleet) > 0 {
		for _, choice := range choices[:established] {
			choice.nearby = !choice.nearby
			add(choice)
		}
	}
	configured := func(choice preference) planet.ProductionRequest {
		in := input
		in.Options.NearbyFreight = choice.nearby
		in.Options.IsolateInbound, in.Options.SingleVesselCargo, in.Options.PreferDirectInbound = choice.isolated, choice.single, choice.direct
		return in
	}
	// 收发合同已固定，只把前一份成功的整块或实测拆分排到首位。设备及端口重建后仍须逐项复核。
	// 任何实际退件都恢复原有快试、完整摆放及冷模板顺序。原图不携带落点或派机通过标记。
	useLayout := !probe && base != nil && base.layout.FreightLayout != nil && (arrivals || compareInbound) &&
		!input.Plan.SinglePlanet && !buildcore.CandidateBudgetLimited(ctx)
	replayLayout := func(choice preference) (industryplan.PlanetActual, error) {
		in := configured(choice)
		in.Options.FreightLayout = base.layout.FreightLayout
		in.Options.ProbeArrivalLayout = true
		actual, err, _ := attempt(ctx, in)
		return actual, err
	}
	if useLayout {
		if actual, err := replayLayout(initial); finished(err) {
			return actual, err
		}
	}
	// 提前冷排过的收发方式在本组只做一次，其他候选仍可复用同组生成的模板。
	var fresh [2]struct {
		ctx   context.Context
		start preference
	}
	startCold := func(round int, choice preference) (industryplan.PlanetActual, error) {
		fresh[round].ctx, fresh[round].start = planet.WithTemplateCache(ctx), choice
		actual, err, _ := attempt(fresh[round].ctx, configured(choice))
		return actual, err
	}
	// 必需的收发隔离和补槽都会改变航距与用电。先在原工区试排，受阻时
	// 比较同样分货的近距中继，不为每种收发方式先重做整座工厂。各次均需按原额实接。
	// 这轮不替代必需重建的任何后备，也不把快速试排的退件作为原工地失败依据。
	if !probe && compareInbound && len(input.Plan.OutboundFleet) > 0 && len(input.Plan.Plan.Productions) > 1 &&
		input.Plan.CanRelocate && !input.Plan.SinglePlanet && !input.Plan.RetryFactoryTemplates && !buildcore.CandidateBudgetLimited(ctx) {
		blockedSupply, rebuildNearby := 0, false
		var originalDemand, nearbyDemand float64
		var lowDemand preference
		var crowdedItem int
		var repeatedOverload bool
		for _, choice := range choices[:established] {
			if choice.single != initial.single || choice != initial && choice.nearby == initial.nearby {
				continue
			}
			in := configured(choice)
			in.Options.ProbeArrivalLayout = true
			// 近距中继已经保留直收带口时，另一端的制造块仍可能离得太远。
			// 只有这种构型允许倒序落位一次。补槽优先复用同一批块已验收的方向。
			reversible := choice.nearby && choice.direct && !choice.isolated && len(in.Plan.BlockIDs) == len(in.Plan.Plan.Productions)
			replayed := false
			if reversible && choice == initial && len(base.freightBlocks) > 0 && !slices.Equal(base.freightBlocks, in.Plan.BlockIDs) {
				reversed := reverseFreightBlocks(in)
				if slices.Equal(base.freightBlocks, reversed.Plan.BlockIDs) {
					replayed = true
					actual, err, _ := attempt(ctx, reversed)
					if finished(err) {
						return actual, err
					}
				}
			}
			actual, err, retry := attempt(ctx, in)
			if finished(err) {
				return actual, err
			}
			// 同一货物的本供单独就超出机位时，只改发船的货种组合仍可能让原塔过载。
			// 两种收发方案都实测到该缺口，优先让独立收货与近距中继完成一次整星重排。
			var fleet *industryplan.LocalFleetError
			if errors.As(err, &fleet) && fleet.Capacity > 0 && fleet.Required > fleet.Capacity {
				if choice == initial {
					crowdedItem = fleet.ItemID
				} else if choice.nearby && choice.isolated == initial.isolated && choice.direct == initial.direct &&
					crowdedItem > 0 && fleet.ItemID == crowdedItem {
					repeatedOverload = true
				}
				if fleet.PeakInput == 0 && fleet.PeakOutput > 0 && fleet.PeakLoad > float64(fleet.Capacity-1) {
					if choice == initial {
						blockedSupply = fleet.ItemID
					} else if choice.isolated && choice.nearby && !choice.direct && blockedSupply > 0 && fleet.ItemID == blockedSupply {
						rebuildNearby = true
					}
				}
			}
			var power *industryplan.PowerLoadError
			if errors.As(err, &power) && power.MeasuredLayout && power.RequiredMW > 0 {
				if choice == initial {
					originalDemand = power.RequiredMW
				} else if choice.nearby && (nearbyDemand == 0 || power.RequiredMW < nearbyDemand) {
					nearbyDemand, lowDemand = power.RequiredMW, choice
				}
			}
			if reversible && !replayed && power != nil && power.MeasuredLayout && power.RequiredMW > 0 {
				actual, err, _ = attempt(ctx, reverseFreightBlocks(in))
				if finished(err) {
					return actual, err
				}
			}
			if !retry {
				break
			}
		}
		// 原收发方式缩短航程后仍在同一货种超机位，其他近距方案也有实测欠电。
		// 按其中最低实测负荷先冷排一次，避免逐个回放同一套超载工区。仍须实接原有矿量。
		if base.compact && repeatedOverload && !arrivals && !initial.nearby && !rebuildNearby && nearbyDemand > 0 {
			if actual, err := startCold(0, lowDemand); finished(err) {
				return actual, err
			}
		}
		// 缩短航程仍然欠电，先换制造模板复核原收发分工。避免顺次枚举十余种
		// 沿用旧工区的派船组合。将原有两组的首个冷排提前，失败后原图和联合分货仍可选。
		if base.compact && !initial.single && !initial.nearby && !arrivals && !rebuildNearby &&
			nearbyDemand > 0 && nearbyDemand < originalDemand {
			// 两组各自拥有独立缓存。首选保留原进料方向，然后才是近距分货。
			// 提前试过的首项不重复，后续备选仍能使用本组已经生成的模板。
			for round, group := range [][]preference{choices[:established], choices[established:]} {
				if len(group) == 0 || round > 0 && (!group[0].nearby || !group[0].single) {
					break
				}
				actual, err := startCold(round, group[0])
				if finished(err) {
					return actual, err
				}
				var rejected *industryplan.PowerLoadError
				if !errors.As(err, &rejected) || !rejected.MeasuredLayout {
					break
				}
				// 两种独立冷排都因实测欠电退件时，先让后续中转按真实航向改派，保留已验原图。
				// 实收补仓、联合再配平和原合同回放必须继续穷尽已有构型。
				if round == 1 && ctx.Value(exportTrialKey{}) == true && rejected.RequiredMW > 0 &&
					len(input.Options.SailingRoutes) == 0 && input.Options.ConsolidateIntakes {
					return actual, err
				}
			}
		}
		// 快试无解时才提前做完整重建。仍带原合同和矿路凭证，失败保留原顺序与冷模板后备。
		if rebuildNearby {
			nearby := preference{true, initial.single, false, true}
			// 双端都实测到同一货物超载时，按近距中继再装配一次此前验过的制造分块。
			if useLayout && nearby != initial {
				if actual, err := replayLayout(nearby); finished(err) {
					return actual, err
				}
			}
			actual, err, _ := attempt(ctx, configured(nearby))
			if finished(err) {
				return actual, err
			}
		}
	}
	var first error
	for round, group := range [][]preference{choices[:established], choices[established:]} {
		if len(group) == 0 {
			continue
		}
		trialCtx := ctx
		for pass := 0; pass < 2; pass++ {
			if pass > 0 {
				if probe || base == nil || len(input.Plan.Plan.Productions) < 2 {
					break
				}
				// 原工区的塔位可能只适合调整前的船单。保留矿路、取消信号和全局预算，重建本星的模板缓存。
				if fresh[round].ctx != nil {
					trialCtx = fresh[round].ctx
				} else {
					trialCtx = planet.WithTemplateCache(ctx)
				}
			}
			for _, choice := range group {
				if pass > 0 && fresh[round].ctx != nil && choice == fresh[round].start {
					continue
				}
				actual, err, retry := attempt(trialCtx, configured(choice))
				if finished(err) {
					return actual, err
				}
				if first == nil {
					if !retry {
						return actual, err
					}
					first = err
				}
			}
		}
	}
	// 首次整星交付尚未固定图纸。普通与独立收货都未通过时，先在原址缩短出口中继。
	// 机位冲突优先隔离收货；实测欠电则先沿用原进料口，避免为独立收货多走一段。
	// 只改变本次施工偏好，未通过时仍返回原退件。报价下界和取消信号都不能触发补试。
	if base == nil && len(input.Plan.OutboundFleet) > 0 {
		var blocked *industryplan.LocalFleetError
		var power *industryplan.PowerLoadError
		var alternatives []bool
		switch {
		case errors.As(first, &blocked) && blocked.Capacity > 0 && blocked.Required > blocked.Capacity:
			alternatives = []bool{len(input.Plan.Inbound) > 0}
		case errors.As(first, &power) && power.MeasuredLayout && power.RequiredMW > 0:
			alternatives = []bool{false}
			if len(input.Plan.Inbound) > 0 {
				alternatives = append(alternatives, true)
			}
		}
		for _, isolated := range alternatives {
			in := input
			in.Options.NearbyFreight = true
			in.Options.IsolateInbound = isolated
			actual, err, _ := attempt(ctx, in)
			if finished(err) {
				return actual, err
			}
		}
	}
	return industryplan.PlanetActual{}, first
}

// reverseFreightBlocks 从另一端安排先占近端塔位的制造块，不改变分工、配方或产量。
// 编号随当前工序移动。原流图带有行下标，交由制造布局按新顺序重建。
func reverseFreightBlocks(in planet.ProductionRequest) planet.ProductionRequest {
	in.Plan.BlockIDs = slices.Clone(in.Plan.BlockIDs)
	in.Plan.Plan.Productions = slices.Clone(in.Plan.Plan.Productions)
	slices.Reverse(in.Plan.BlockIDs)
	slices.Reverse(in.Plan.Plan.Productions)
	in.Plan.Plan.FlowGraph = nil
	return in
}
