package industryplan

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"sync"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

type expansionFreshSource struct {
	site       PlanetPlan
	peer       int64
	item       int
	rate       float64
	baseline   float64
	shipTime   float64
	result     Planet
	verified   float64
	ratedSlack float64
}

// largeFreshSourceShortfall 只在当前原矿实摆明显吃紧时触发一次增量探查，未达入口仍继续普通修复。
func largeFreshSourceShortfall(req Request, book Result, siteID int64, miss *SourcePlacementError) bool {
	if miss.ItemID != coalItemID && miss.ItemID != 1007 {
		return false
	}
	belt, err := transport.BeltCapacityPerMinute(req.ConstructionBeltLevel)
	if err != nil || belt <= 0 {
		return false
	}
	for _, site := range book.Planets {
		if site.PlanetID != siteID {
			continue
		}
		for _, mine := range site.Mines {
			if mine.ItemID == miss.ItemID && mine.RatePerMinute-miss.AvailableRatePerMinute >= 2*belt {
				return true
			}
		}
	}
	return false
}

// probeExpansionFreshSources 用同一候选其它矿的完整输入实查少量新矿口。仅成功的还原量进入新候选，旧候选及实际配船/供电终检不变。
func probeExpansionFreshSources(ctx context.Context, req Request, profile transport.VesselProfile, world World, policy assignment, book, previous Result, planets map[int64]Planet) (assignment, bool) {
	if world.CheckSourceSites == nil || !previous.Verified || !policy.retainedWorksites {
		return policy, false
	}
	belt, err := transport.BeltCapacityPerMinute(req.ConstructionBeltLevel)
	if err != nil || belt <= 0 {
		return policy, false
	}
	old := map[int64]PlanetPlan{}
	for _, site := range previous.Planets {
		old[site.PlanetID] = site
	}
	var tasks []expansionFreshSource
	var coalFallback []expansionFreshSource
	var idleCoal []expansionFreshSource
	coalNeed := 0.
	queued := make(map[int64]bool)
	for _, item := range [...]int{coalItemID, 1007} {
		var largest float64
		var peer int64
		for _, site := range book.Planets {
			for _, mine := range site.Mines {
				if mine.ItemID != item {
					continue
				}
				oldRate := policy.surveyedMining[item][site.PlanetID]
				if item == 1007 {
					for _, port := range previous.Actuals[site.PlanetID].Ports {
						if port.ItemID == item && port.Kind == "mining" {
							oldRate = max(oldRate, port.RatePerMinute)
						}
					}
				}
				if delta := mine.RatePerMinute - oldRate; delta > largest {
					largest, peer = delta, site.PlanetID
				}
			}
		}
		// 很小的剩余量走已有流程，不为它展开更多星球。这只是候选启发，不判定边界。
		if largest < 2*belt || peer == 0 {
			continue
		}
		// 矿源已有外运而无同星消费时，沿其当前最主要的实单目的地补量，而不是把矿送回一个纯出口星。
		for _, site := range book.Planets {
			if site.PlanetID != peer {
				continue
			}
			localUse := slices.ContainsFunc(site.Plan.Productions, func(row quant.Production) bool {
				return slices.ContainsFunc(row.Inputs, func(input quant.ItemRate) bool { return input.ItemID == item && significant(input.RatePerMinute) })
			})
			if !localUse {
				var top Route
				for _, route := range book.Routes {
					if route.ItemID == item && route.FromPlanetID == peer && route.RatePerMinute > top.RatePerMinute {
						top = route
					}
				}
				if top.ToPlanetID != 0 {
					peer = top.ToPlanetID
				}
			}
			break
		}
		if item == coalItemID && req.Mining.MaximizeOutput && req.Mining.FacilityID == 2316 {
			idleCoal = idleExpansionCoalSources(ctx, profile, world, policy, book, previous, old, planets, peer, largest, belt)
			if len(idleCoal) > 0 {
				coalNeed = largest
			}
		}
		var ranked, occupied []expansionFreshSource
		for _, site := range book.Planets {
			past, found := old[site.PlanetID]
			if !found || queued[site.PlanetID] || site.PlanetID == peer || !planets[site.PlanetID].Buildable || policy.excludedSources[resourceSite{site.PlanetID, item}] {
				continue
			}
			usesItem := func(m Mine) bool { return m.ItemID == item }
			index, pastIndex := slices.IndexFunc(site.Mines, usesItem), slices.IndexFunc(past.Mines, usesItem)
			if (index < 0) != (pastIndex < 0) {
				continue
			}
			body := planets[site.PlanetID]
			resourceIndex := slices.IndexFunc(body.Resources, func(r Resource) bool { return r.ItemID == item && (r.Count > 0 || !body.ResourcesKnown) })
			if resourceIndex < 0 {
				continue
			}
			if world.RemoteRules != nil {
				if _, banned := world.RemoteRules(site.PlanetID, peer, int64(item)); banned {
					continue
				}
			}
			destination := planets[peer]
			seconds, _, _, err := profile.VesselDispatch(distance(body, destination), body.dispatchRadius(), destination.dispatchRadius())
			if err != nil {
				continue
			}
			task := expansionFreshSource{site: site, peer: peer, item: item, rate: min(largest, 12*belt), shipTime: seconds}
			if index < 0 {
				ranked = append(ranked, task)
				continue
			}
			task.baseline = site.Mines[index].RatePerMinute
			if item != coalItemID || policy.surveyedMining[item][site.PlanetID]+1e-6 < task.baseline || slices.ContainsFunc(site.Mines[index+1:], usesItem) {
				continue
			}
			capacity, _, _ := resourceCapacity(req, body.Resources[resourceIndex], task.baseline+task.rate)
			if capacity-task.baseline >= belt {
				task.rate = min(task.rate, 3*belt)
				task.ratedSlack = capacity - task.baseline
				occupied = append(occupied, task)
			}
		}
		nearer := func(a, b expansionFreshSource) int {
			if a.shipTime < b.shipTime {
				return -1
			}
			if a.shipTime > b.shipTime {
				return 1
			}
			if a.site.PlanetID < b.site.PlanetID {
				return -1
			}
			if a.site.PlanetID > b.site.PlanetID {
				return 1
			}
			return 0
		}
		// 没有空白煤场时，少量复验已有工地：先按预计船时取近区，再留简单矿序的后备点。
		if len(ranked) == 0 && len(occupied) > 0 {
			slices.SortStableFunc(occupied, nearer)
			nearby := min(len(occupied), 2)
			ranked = slices.Clone(occupied[:nearby])
			remaining := occupied[nearby:]
			slices.SortStableFunc(remaining, func(a, b expansionFreshSource) int {
				if len(a.site.Mines) != len(b.site.Mines) {
					return len(a.site.Mines) - len(b.site.Mines)
				}
				return nearer(a, b)
			})
			ranked = append(ranked, remaining[:min(len(remaining), 2)]...)
			coalNeed = largest
			coalFallback = slices.Clone(remaining[min(len(remaining), 2):])
		}
		if len(ranked) == 0 || ranked[0].baseline == 0 {
			slices.SortStableFunc(ranked, nearer)
		}
		limit := 3
		if item == 1007 {
			limit = 2
		} else if len(ranked) > 0 && ranked[0].baseline > 0 {
			limit = 4
		}
		for _, task := range ranked[:min(limit, len(ranked))] {
			tasks = append(tasks, task)
			// 不将同一颗星的两个分开试摆所得当作可同时接通的余量。
			queued[task.site.PlanetID] = true
		}
	}
	if len(tasks) == 0 && len(idleCoal) == 0 {
		return policy, false
	}
	ctx = withMiningArtifacts(ctx, policy.miningWitnesses)
	runExpansionSourceTrials(ctx, req, world, planets, tasks)
	for _, task := range tasks {
		if task.item == coalItemID {
			coalNeed -= max(0, task.verified-task.baseline)
		}
	}
	if coalNeed >= 2*belt && len(idleCoal) > 0 && ctx.Err() == nil {
		// 同份量化分工没找到足量煤口，才启用最多三颗尚未施工的已查星。
		first := len(tasks)
		tasks = append(tasks, idleCoal[:min(3, len(idleCoal))]...)
		runExpansionSourceTrials(ctx, req, world, planets, tasks[first:])
		for _, task := range tasks[first:] {
			coalNeed -= task.verified
		}
	}
	if coalNeed >= 2*belt && len(coalFallback) > 0 && ctx.Err() == nil {
		// 近端没有补齐时才试第二批较大额定余量，且不重试刚试过或已分给其它矿种的星。
		evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
		slices.SortStableFunc(coalFallback, func(a, b expansionFreshSource) int {
			if evidence != nil {
				aFailed, bFailed := significant(evidence.failed[a.site.PlanetID]), significant(evidence.failed[b.site.PlanetID])
				if aFailed && !bFailed {
					return -1
				}
				if bFailed && !aFailed {
					return 1
				}
			}
			return cmp.Compare(b.ratedSlack, a.ratedSlack)
		})
		first := len(tasks)
		for _, task := range coalFallback {
			if !queued[task.site.PlanetID] {
				tasks = append(tasks, task)
			}
			if len(tasks)-first == 5 {
				break
			}
		}
		runExpansionSourceTrials(ctx, req, world, planets, tasks[first:])
	}
	if ctx.Err() != nil {
		return policy, false
	}
	changed := false
	for _, task := range tasks {
		if !significant(task.verified - task.baseline) {
			continue
		}
		planets[task.site.PlanetID] = task.result
		if !changed {
			policy.surveyedMining = maps.Clone(policy.surveyedMining)
			policy.sourceLimits = maps.Clone(policy.sourceLimits)
			if policy.surveyedMining == nil {
				policy.surveyedMining = map[int]map[int64]float64{}
			}
			policy.preferredMiningRoutes = maps.Clone(policy.preferredMiningRoutes)
			if policy.preferredMiningRoutes == nil {
				policy.preferredMiningRoutes = map[int][]Route{}
			}
		}
		rates := maps.Clone(policy.surveyedMining[task.item])
		if rates == nil {
			rates = map[int64]float64{}
		}
		rates[task.site.PlanetID] = task.verified
		policy.surveyedMining[task.item] = rates
		key := resourceSite{task.site.PlanetID, task.item}
		if limit, old := policy.sourceLimits[key]; old && limit < task.verified {
			policy.sourceLimits[key] = task.verified
		}
		policy.preferredMiningRoutes[task.item] = append(slices.Clone(policy.preferredMiningRoutes[task.item]), Route{FromPlanetID: task.site.PlanetID, ToPlanetID: task.peer, ItemID: task.item, RatePerMinute: task.verified - task.baseline})
		changed = true
	}
	return policy, changed
}

// idleExpansionCoalSources 仅把同任务内查过、两档都闲置的固定域星加入真实补采预检。
func idleExpansionCoalSources(ctx context.Context, profile transport.VesselProfile, world World, policy assignment, book, previous Result, old map[int64]PlanetPlan,
	planets map[int64]Planet, peer int64, shortage, belt float64) []expansionFreshSource {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if evidence == nil || previous.miningSnapshotID == "" || previous.miningSnapshotID != world.SnapshotID {
		return nil
	}
	destination, ok := planets[peer]
	if !ok {
		return nil
	}
	current := make(map[int64]bool, len(book.Planets))
	var demand, imports float64
	for _, site := range book.Planets {
		current[site.PlanetID] = true
		if site.PlanetID == peer {
			for _, row := range site.Plan.Productions {
				demand += recipeItemRate(row.Inputs, coalItemID)
			}
		}
	}
	for _, route := range book.Routes {
		if route.ItemID == coalItemID && route.ToPlanetID == peer {
			imports += route.RatePerMinute
		}
	}
	limit := min(shortage, max(demand, imports), 12*belt)
	if !current[peer] || limit < belt {
		return nil
	}
	var options []expansionFreshSource
	for _, domain := range world.Planets {
		id := domain.ID
		body, known := planets[id]
		_, used := old[id]
		hint := max(evidence.checked[id], evidence.scouted[id])
		if !known || !body.Buildable || used || current[id] || !finite(hint) || hint < belt ||
			policy.excludedSources[resourceSite{id, coalItemID}] {
			continue
		}
		if world.RemoteRules != nil {
			if _, banned := world.RemoteRules(id, peer, coalItemID); banned {
				continue
			}
		}
		seconds, _, _, err := profile.VesselDispatch(distance(body, destination), body.dispatchRadius(), destination.dispatchRadius())
		if err != nil {
			continue
		}
		options = append(options, expansionFreshSource{site: PlanetPlan{PlanetID: id}, peer: peer, item: coalItemID, rate: min(limit, hint), shipTime: seconds})
	}
	slices.SortFunc(options, func(a, b expansionFreshSource) int {
		if order := cmp.Compare(a.shipTime, b.shipTime); order != 0 {
			return order
		}
		return cmp.Compare(a.site.PlanetID, b.site.PlanetID)
	})
	return options
}

// runExpansionSourceTrials 在选定星域只派两个独立施工回调；地图写入留到所有回执回收之后。
func runExpansionSourceTrials(ctx context.Context, req Request, world World, planets map[int64]Planet, tasks []expansionFreshSource) {
	indices := make(chan int, len(tasks))
	for i := range tasks {
		indices <- i
	}
	close(indices)
	var workers sync.WaitGroup
	for range min(len(tasks), 2, max(1, world.LayoutWorkers)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range indices {
				if ctx.Err() != nil {
					return
				}
				task := &tasks[i]
				task.result = planets[task.site.PlanetID]
				if !task.result.ResourcesKnown && world.ResolveResources != nil {
					resources, known, err := world.ResolveResources(ctx, task.site.PlanetID)
					if err != nil || !known {
						continue
					}
					task.result.Resources, task.result.ResourcesKnown, task.result.resourcesChecked = resources, true, true
				}
				probeExpansionFreshSource(ctx, req, world.CheckSourceSites, task)
			}
		}()
	}
	workers.Wait()
}

func probeExpansionFreshSource(ctx context.Context, req Request, check func(context.Context, PlanetPlan) error, task *expansionFreshSource) {
	for _, resource := range task.result.Resources {
		if resource.ItemID != task.item {
			continue
		}
		capacity, unit, facility := resourceCapacity(req, resource, task.baseline+task.rate)
		unit = miningUnitWithOutlets(req, req.ConstructionBeltLevel, facility, unit)
		rate := min(capacity, task.baseline+task.rate)
		if !significant(rate-task.baseline) || !finite(unit) || unit <= 0 {
			return
		}
		for range 2 {
			plan := task.site
			row := Mine{ItemID: task.item, RatePerMinute: rate, FacilityID: facility, Kind: resource.Kind, Source: resource.Source, Count: int(math.Ceil(rate / unit)), SpeedMultiplier: req.Mining.SpeedMultiplier, FacilityMultiplier: req.Mining.FacilityMultiplier}
			plan.Mines = slices.Clone(plan.Mines)
			if i := slices.IndexFunc(plan.Mines, func(m Mine) bool { return m.ItemID == task.item }); i >= 0 {
				plan.Mines[i].RatePerMinute = rate
				plan.Mines[i].Count = max(plan.Mines[i].Count, row.Count)
			} else {
				plan.Mines = append(plan.Mines, row)
			}
			plan.Ports = append(slices.Clone(plan.Ports), Port{ItemID: task.item, Kind: "mining", RatePerMinute: rate - task.baseline})
			if err := check(ctx, plan); err == nil {
				task.verified = rate
				return
			} else {
				var miss *SourcePlacementError
				if !errors.As(err, &miss) || miss.ItemID != task.item || !significant(miss.AvailableRatePerMinute-task.baseline) || miss.AvailableRatePerMinute >= rate {
					return
				}
				rate = miss.AvailableRatePerMinute
			}
		}
		return
	}
}
