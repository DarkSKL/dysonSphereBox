package industryworkspace

// 文件职责：从已验收发塔识别必然禁连的共塔货物，按原合同对发货星重新施工。
// 使用：同堆扩采之后、整理施工包之前。边界：不改航线或供电，整塔配对仍须由最终实物验收。

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/transport"
)

// blockedExports 职责：找出实物共塔后无法足额分流的货物对。使用：检查原始施工回执。边界：未知余量视作可用。
func blockedExports(plan *industryplan.Result) map[int64][][2]int {
	return analyzeExportTowers(context.Background(), plan, nil)
}

// exportShare 职责：累计同一发货星、同一货种与另一货物共塔的实装船时。使用：对每条去向按原派遣份额分摊。
// 边界：同一座塔的其他货物分别构成独立判据，不能相加重复计费。
type exportShare struct {
	load  float64
	first int32
	count int
}

// exportRoom 职责：记录排除同塔另一种货物后可接收的份额上界。使用：输出禁连凭证。
// 边界：fixed 按全星进口等比例分配，仅供定位。upper 允许本来源独占所有未禁连槽，不能按 fixed 退件。
type exportRoom struct {
	fixed, upper        float64
	first               int32
	excluded, remaining int
}

// exportReceiverRoom 职责：逐槽取带路速率和整船预订两个上限的交集。使用：对只有一条来路的货物也按同一公式核算。
// 边界：不扣其他来源可能占用的量；不明速率的仓全额按整船容量计。旧回执缺少航程时只判全部禁连。
func exportReceiverRoom(l *freightLane, c industryplan.InboundCargo, capacity int, slots []industryplan.InboundSink, co map[int32]map[int]bool, other int) (exportRoom, bool) {
	var room exportRoom
	unrated := capacity
	for _, s := range slots {
		if s.Batches <= 0 || s.Batches > unrated || !(s.RatePerMinute >= 0) {
			return room, false
		}
		unrated -= s.Batches
		if co[s.BuildingIndex][other] {
			if room.excluded == 0 {
				room.first = s.BuildingIndex
			}
			room.excluded++
			continue
		}
		if s.RatePerMinute == 0 {
			continue
		}
		room.remaining++
		if l.batches > 0 {
			room.upper += min(s.RatePerMinute/l.rate, float64(s.Batches)/float64(l.batches))
			room.fixed += min(s.RatePerMinute/c.RatePerMinute, float64(s.Batches)/float64(c.Batches))
		}
	}
	if capacity <= 0 || room.excluded == 0 {
		return room, false
	}
	if l.batches <= 0 {
		return room, unrated == 0 && room.remaining == 0
	}
	room.upper += float64(unrated) / float64(l.batches)
	room.fixed += float64(unrated) / float64(c.Batches)
	return room, true
}

// finalImportBatches 职责：核对预订后为满足站数下限而后补的远需槽。使用：只回读已发现缺口且有可能补塔的收货星建筑图。
// 边界：该步骤位于在途预订之后，只能增加容量。保存各货物的批次总量，不保留整图，读取失败不凭旧上限拆塔。
func finalImportBatches(ctx context.Context, parts []ConstructionPart, cargo map[int]industryplan.InboundCargo) map[int]int {
	capacity, err := transport.StationItemCapacity(2104)
	if err != nil {
		return nil
	}
	out := map[int]int{}
	for _, part := range parts {
		if part.Kind == "foundation" {
			continue
		}
		if ctx.Err() != nil {
			return nil
		}
		doc, _, err := blueprint.ReadVerifiedEnvelope(part.Code)
		if err != nil {
			return nil
		}
		for _, b := range doc.Buildings {
			if b.ItemID != 2104 {
				continue
			}
			if len(b.Parameters) != 2048 {
				return nil
			}
			for n := range 5 {
				s := b.Parameters[n*6:]
				if s[2] == 2 {
					item := int(s[0])
					out[item] += transport.SlotBatches(min(capacity, int(s[3])), cargo[item].Cargo)
				}
			}
		}
	}
	return out
}

// analyzeExportTowers 职责：按实测共塔组合求分流需求及其可用上限。使用：整单复核之后、逐星重建之前。
// 边界：只有独占相容槽仍不够的货物对才能触发重排；不替代完整的双向配对与最终核验。
// 逻辑流：1. 同源同目的同货先合并再取整 => 2. 按实配船时汇总共货份额 => 3. 核对实际可用槽并记录证据。
func analyzeExportTowers(ctx context.Context, plan *industryplan.Result, progress func(industryplan.Progress)) map[int64][][2]int {
	return inspectExportTowers(ctx, plan, progress, nil)
}

// inspectExportTowers 职责：按当前整单实物重新求禁连组合。使用：每轮完成后再检查供需两端。
// 边界：已尝试的组合不重复施工，联合约束仍可交由其他来源承担。
func inspectExportTowers(ctx context.Context, plan *industryplan.Result, progress func(industryplan.Progress), attempted map[int64][][2]int) map[int64][][2]int {
	floor := map[int64]int{}
	inbound := map[int64]map[int]industryplan.InboundCargo{}
	for _, site := range plan.Planets {
		floor[site.PlanetID] = site.StationCount
		inbound[site.PlanetID] = map[int]industryplan.InboundCargo{}
		for _, c := range site.Inbound {
			inbound[site.PlanetID][c.ItemID] = c
		}
	}
	var lanes []*freightLane
	index := map[laneKey]*freightLane{}
	for _, r := range plan.Routes {
		if !(r.VesselLoad > 0 && r.RatePerMinute > 0) {
			continue
		}
		k := laneKey{r.FromPlanetID, r.ToPlanetID, r.ItemID}
		l := index[k]
		if l == nil {
			l = &freightLane{key: k, seconds: r.OutboundSeconds}
			index[k] = l
			lanes = append(lanes, l)
		}
		if r.OutboundSeconds != l.seconds {
			l.seconds = 0
		}
		l.rate += r.RatePerMinute
	}
	totals := map[freightKey]float64{}
	shared := map[freightKey]map[int]exportShare{}
	slots := map[freightKey][]industryplan.InboundSink{}
	co := map[int64]map[int32]map[int]bool{}
	for id, actual := range plan.Actuals {
		co[id] = map[int32]map[int]bool{}
		for _, s := range actual.InboundSinks {
			k := freightKey{id, s.ItemID}
			slots[k] = append(slots[k], s)
			if co[id][s.BuildingIndex] == nil {
				co[id][s.BuildingIndex] = map[int]bool{}
			}
			co[id][s.BuildingIndex][s.ItemID] = true
		}
		for _, station := range actual.Fleet {
			for _, c := range station.Cargo {
				if !(c.VesselLoad > 0) {
					continue
				}
				k := freightKey{id, c.ItemID}
				totals[k] += c.VesselLoad
				for _, other := range station.Cargo {
					if other.ItemID == c.ItemID || !(other.VesselLoad > 0) {
						continue
					}
					if shared[k] == nil {
						shared[k] = map[int]exportShare{}
					}
					group := shared[k][other.ItemID]
					if group.count == 0 {
						group.first = station.BuildingIndex
					}
					group.load += c.VesselLoad
					group.count++
					shared[k][other.ItemID] = group
				}
			}
		}
	}
	blocked := map[int64][][2]int{}
	checked := map[int64]map[int]int{}
	for _, l := range lanes {
		if ctx.Err() != nil {
			return nil
		}
		k := l.key
		src, dst := freightKey{k.from, k.item}, freightKey{k.to, k.item}
		c := inbound[k.to][k.item]
		if c.Batches > 0 && c.RatePerMinute > 0 {
			l.batches, _ = transport.InboundBatches(l.rate, l.seconds, c.Cargo)
		}
		actual := plan.Actuals[k.to]
		for _, item := range slices.Sorted(maps.Keys(shared[src])) {
			if index[laneKey{k.from, k.to, item}] != nil {
				continue
			}
			group := shared[src][item]
			need := group.load / totals[src]
			capacity := actual.InboundCapacity[k.item]
			room, ok := exportReceiverRoom(l, c, capacity, slots[dst], co[k.to], item)
			if !ok || need <= room.fixed+1e-9 {
				continue
			}
			// 补齐站数后最多再加一座翘曲器补给塔。超过下限一座以上说明没有执行过补齐。
			if built, _ := actual.Artifact.(*verifiedConstruction); need > room.upper+1e-9 && built != nil && floor[k.to] > 0 && built.layout.StationCount <= floor[k.to]+1 {
				measured, found := checked[k.to]
				if !found {
					measured = finalImportBatches(ctx, built.parts, inbound[k.to])
					checked[k.to] = measured
				}
				if measured[k.item] < capacity {
					continue
				}
				if measured[k.item] > capacity {
					room, ok = exportReceiverRoom(l, c, measured[k.item], slots[dst], co[k.to], item)
					if !ok {
						continue
					}
				}
			}
			rebuild := need > room.upper+1e-9
			if progress != nil {
				kind := "export-pair-shared"
				if rebuild {
					kind = "export-pair-blocked"
				}
				reason := fmt.Sprintf("与物品 %d 共用 %d 座发货塔（首塔 #%d），船时 %g/%g，需 %g 件/分、%g 船；排除 %d 座共货收塔（首塔 #%d），余 %d 个限速槽，统一比例 %g，独占上限 %g，所需比例 %g", item, group.count, group.first, group.load, totals[src], need*l.rate, need*float64(l.batches), room.excluded, room.first, room.remaining, room.fixed, room.upper, need)
				progress(industryplan.Progress{Phase: "blueprint", PlanetID: k.from, Trace: &industryplan.ProgressTrace{Kind: kind, Reason: reason, ItemID: k.item, ToPlanetID: k.to}})
			}
			if !rebuild {
				continue
			}
			pair := [2]int{min(item, k.item), max(item, k.item)}
			if !slices.Contains(blocked[k.from], pair) {
				blocked[k.from] = append(blocked[k.from], pair)
			}
		}
	}
	contracts := make(map[laneKey]bool, len(index))
	for k := range index {
		contracts[k] = true
	}
	appendReverseExportPairs(plan, contracts, blocked)
	for id, pairs := range blocked {
		remaining := slices.DeleteFunc(pairs, func(pair [2]int) bool { return slices.Contains(attempted[id], pair) })
		if len(remaining) == 0 {
			delete(blocked, id)
		} else {
			blocked[id] = remaining
		}
	}
	// 预订后可能补塔。只有收货总上界已经不足，才核对缺口是否被新增实物补足。
	capacity := func(dst freightKey) int {
		actual := plan.Actuals[dst.id]
		n := actual.InboundCapacity[dst.item]
		built, _ := actual.Artifact.(*verifiedConstruction)
		if built == nil || floor[dst.id] <= 0 || built.layout.StationCount > floor[dst.id]+1 {
			return n
		}
		measured, found := checked[dst.id]
		if !found {
			measured = finalImportBatches(ctx, built.parts, inbound[dst.id])
			checked[dst.id] = measured
		}
		if measured[dst.item] < n {
			return -1
		}
		return measured[dst.item]
	}
	checkExportPools(ctx, plan, lanes, contracts, totals, slots, co, attempted, blocked, capacity, progress)
	for _, pairs := range blocked {
		slices.SortFunc(pairs, func(a, b [2]int) int { return slices.Compare(a[:], b[:]) })
	}
	return blocked
}

// checkExportSite 职责：核对新图实装与原合同。使用：完整施工和分图成功后。
// 边界：不以新机组、额外燃料或外接电网抵消重排代价，同堆实接能力逐货不减。
func checkExportSite(p industryplan.PlanetPlan, prior, next industryplan.PlanetActual, pairs [][2]int) error {
	base, _ := prior.Artifact.(*verifiedConstruction)
	built, _ := next.Artifact.(*verifiedConstruction)
	if base == nil || built == nil || len(built.parts) == 0 {
		return fmt.Errorf("缺少完整施工图")
	}
	if err := industryplan.CheckSiteWitness(p, next); err != nil {
		return err
	}
	if err := checkDedicatedReceipt(prior, next); err != nil {
		return err
	}
	if err := checkSailingSupplies(p, next, built.sailings); err != nil {
		return err
	}
	if built.layout.RequiredGridMW > base.layout.RequiredGridMW+1e-6 {
		return fmt.Errorf("外接电网由 %.6g MW 增至 %.6g MW", base.layout.RequiredGridMW, built.layout.RequiredGridMW)
	}
	if a, b := prior.Power, next.Power; (a == nil) != (b == nil) || a != nil &&
		(a.FacilityID != b.FacilityID || a.FuelItemID != b.FuelItemID || !slices.Equal(a.Sources, b.Sources) ||
			b.FuelRatePerMinute > a.FuelRatePerMinute || b.ExternalGridMW > a.ExternalGridMW || b.PowerMW < a.PowerMW) {
		return fmt.Errorf("原机组、燃料或供电合同发生变化")
	}
	if err := checkRetainedMining(base, built); err != nil {
		return err
	}
	want := make(map[int]industryplan.FleetCargo)
	got := make(map[int]float64)
	for _, c := range p.OutboundFleet {
		want[c.ItemID] = c
	}
	for _, station := range next.Fleet {
		var used float64
		for i, c := range station.Cargo {
			w, ok := want[c.ItemID]
			directed := len(next.SailingShares[station.BuildingIndex][c.ItemID]) > 0
			if !ok || !(c.VesselLoad > 0) || directed && !(c.MaxVesselMW > 0 && c.MaxVesselMW <= w.MaxVesselMW) || !directed && (c.MaxVesselMW != w.MaxVesselMW || c.FlowVesselMW != w.FlowVesselMW ||
				c.MaxTripEnergyMJ != w.MaxTripEnergyMJ || c.TripsPerShipSecond != w.TripsPerShipSecond ||
				!freightEqual(c.WarperRatePerMinute, w.WarperRatePerMinute*c.VesselLoad/w.VesselLoad)) {
				return fmt.Errorf("发货塔 #%d 物品 %d 的船时、充电或翘曲器补给不符", station.BuildingIndex, c.ItemID)
			}
			for _, other := range station.Cargo[:i] {
				if slices.Contains(pairs, [2]int{min(c.ItemID, other.ItemID), max(c.ItemID, other.ItemID)}) {
					return fmt.Errorf("发货塔 #%d 仍有禁连货物 %d、%d", station.BuildingIndex, c.ItemID, other.ItemID)
				}
			}
			used += c.VesselLoad
			got[c.ItemID] += c.VesselLoad
		}
		if used > float64(station.Vessels)+1e-9 {
			return fmt.Errorf("发货塔 #%d 需 %.6g 艘船时，实配 %d 艘", station.BuildingIndex, used, station.Vessels)
		}
	}
	for item, c := range want {
		if !freightEqual(got[item], c.VesselLoad) {
			return fmt.Errorf("物品 %d 需 %.6g 艘船时，实配 %.6g", item, c.VesselLoad, got[item])
		}
	}
	if len(want) == 0 && len(pairs) > 0 {
		return fmt.Errorf("缺少原发货合同")
	}
	return checkReverseExportPairs(next, pairs)
}

// reconcileExportTowers 职责：逐星重排已证实无法配对的发货塔。使用：复用整星施工、矿路和分图流程。
// 边界：每轮至少尝试一条新的物理约束，累计保留已通过的约束；普通退件保留原图，取消立即退出。
func reconcileExportTowers(ctx context.Context, plan *industryplan.Result,
	load func(context.Context, industryplan.PlanetPlan) (planet.ProductionRequest, error),
	build func(context.Context, planet.ProductionRequest, *planet.MiningWitness) (industryplan.PlanetActual, error),
	progress func(industryplan.Progress)) error {
	attempted := map[int64][][2]int{}
	accepted := map[int64][][2]int{}
	for {
		blocked := inspectExportTowers(ctx, plan, progress, attempted)
		if len(blocked) == 0 {
			return ctx.Err()
		}
		changed := false
		started := false
		completed := 0
		for _, p := range plan.Planets {
			id := p.PlanetID
			fresh := blocked[id]
			if len(fresh) == 0 {
				continue
			}
			if err := search.Checkpoint(ctx); err != nil {
				return err
			}
			started = true
			attempted[id] = append(attempted[id], fresh...)
			pairs := slices.Concat(accepted[id], fresh)
			slices.SortFunc(pairs, func(a, b [2]int) int { return slices.Compare(a[:], b[:]) })
			report := func(kind, reason string) {
				if progress != nil {
					progress(industryplan.Progress{Phase: "blueprint", PlanetID: id, Completed: completed, Total: len(blocked),
						Trace: &industryplan.ProgressTrace{Kind: kind, Reason: reason}})
				}
			}
			prior := plan.Actuals[id]
			base, _ := prior.Artifact.(*verifiedConstruction)
			if base == nil || len(base.parts) == 0 {
				completed++
				report("site-checked", "跳过发货塔重排，缺少原施工图")
				continue
			}
			if err := industryplan.CheckSiteWitness(p, prior); err != nil {
				completed++
				report("site-checked", fmt.Sprintf("跳过发货塔重排，原图合同复核失败。%v", err))
				continue
			}
			input, err := load(ctx, p)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				completed++
				report("site-checked", fmt.Sprintf("跳过发货塔重排，加载原工地失败。%v", err))
				continue
			}
			base.searchHints.restore(&input.Plan)
			input.Options.RequiredMiningOnly = base.requiredOnly
			input.Options.IsolateInbound = base.isolated
			input.Options.SingleVesselCargo = base.singleCargo
			input.Options.SeparateExportPairs = slices.Concat(input.Options.SeparateExportPairs, pairs)
			report("site-start", "重排无法配对的共塔发货槽")
			next, err := build(ctx, input, base.witness)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			completed++
			if err == nil {
				err = checkExportSite(p, prior, next, input.Options.SeparateExportPairs)
			}
			if err != nil {
				report("site-checked", fmt.Sprintf("发货塔重排未通过，保留原图待逐塔核验。禁连货物 %v，%v", pairs, err))
				continue
			}
			plan.Actuals[id] = next
			accepted[id] = pairs
			changed = true
			report("site-checked", "已按原合同分开发货塔")
		}
		if changed {
			plan.ReconcileExpandedFleet()
		}
		if !started {
			return ctx.Err()
		}
	}
}
