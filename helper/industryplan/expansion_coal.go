package industryplan

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/transport"
)

type expansionCoalKey struct{}

// expansionCoalEvidence 分开保存同档单矿勘查、联合预检与失败前实接。不同工况下的容量不混作上界。
type expansionCoalEvidence struct {
	scouted map[int64]float64
	checked map[int64]float64
	failed  map[int64]float64
}

func newExpansionCoalEvidence() *expansionCoalEvidence {
	return &expansionCoalEvidence{scouted: map[int64]float64{}, checked: map[int64]float64{}, failed: map[int64]float64{}}
}

// expansionCoalBridge 在已有小步实物但下一步煤余量证据不足时，先复用刚通过的步幅。
// 比例只用来安排另一次完整试算，已查余量既不是物理总量也不会写入扩产上界。
func expansionCoalBridge(ctx context.Context, best Result, previous, low, next float64) float64 {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if evidence == nil || len(evidence.failed) == 0 || best.expansionSeed == nil || len(best.expansionSeed.coalFirstSites) == 0 ||
		!(previous >= 1 && previous < low && low <= previous*expansionTolerance && next > low*expansionTolerance) {
		return 0
	}
	return expansionCoalBridgeAt(ctx, best, low, next, low+(low-previous))
}

// expansionCoalBridgeAt 只比较实际煤余量与宽档需求，不写入可行或失败边界。
func expansionCoalBridgeAt(ctx context.Context, best Result, low, next, bridge float64) float64 {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if evidence == nil || !(low < bridge && bridge <= low*expansionTolerance && next > low*expansionTolerance) {
		return 0
	}
	var demand, connected, known float64
	for _, site := range best.Planets {
		for _, mine := range site.Mines {
			if mine.ItemID == coalItemID {
				demand += mine.RatePerMinute
			}
		}
		rate := best.Actuals[site.PlanetID].ConnectedMining[coalItemID]
		connected += rate
		known += max(0, max(evidence.checked[site.PlanetID], evidence.scouted[site.PlanetID])-rate)
	}
	known += max(0, connected-demand)
	wideNeed := demand * (next/low - 1)
	if demand <= 0 || !significant(known) || known >= wideNeed || !(bridge < next) {
		return 0
	}
	return bridge
}

func mergeExpansionCoalRates(out, rates map[int64]float64) {
	for id, rate := range rates {
		if id > 0 && finite(rate) && significant(rate) {
			out[id] = max(rate, out[id])
		}
	}
}

// observeExpansionCoalScout 保存已执行的独立煤矿勘查，不为扩产的旧工地另外扫星。
func observeExpansionCoalScout(ctx context.Context, item int, observed map[int64]float64) {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if item == coalItemID && evidence != nil && ctx.Err() == nil {
		mergeExpansionCoalRates(evidence.scouted, observed)
	}
}

// observeExpansionCoal 收集已经执行的联合预检反馈；不同星球只按各自实接量记录。
func observeExpansionCoal(ctx context.Context, first int64, cause error) {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if evidence == nil || cause == nil || ctx.Err() != nil {
		return
	}
	add := func(id int64, err error) {
		keep := func(item int, rate float64) {
			if id <= 0 || item != coalItemID || !finite(rate) || !significant(rate) {
				return
			}
			if prior := evidence.failed[id]; prior == 0 || rate < prior {
				evidence.failed[id] = rate
			}
		}
		var source *SourcePlacementError
		if errors.As(err, &source) {
			keep(source.ItemID, source.AvailableRatePerMinute)
			for _, row := range source.OtherMines {
				keep(row.ItemID, row.AvailableRatePerMinute)
			}
		}
	}
	add(first, cause)
	var batch *siteFeedbackBatch
	if errors.As(cause, &batch) {
		mergeExpansionCoalRates(evidence.checked, batch.surveyedMining[coalItemID])
		for _, other := range batch.others {
			add(other.planetID, other.err)
		}
	}
}

// expansionCoalRetry 仅给普通后备添加一个已有煤口优先候选。原分工不改，煤足不足仍由实际布置复核。
func expansionCoalRetry(ctx context.Context, policy assignment, prior *Result, planets map[int64]Planet) (assignment, bool) {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if evidence == nil || prior == nil || !prior.Verified || policy.retainedWorksites || policy.prioritySolid != 0 || len(policy.moves) != 0 {
		return policy, false
	}
	// 同星优先用已验证整星、联合预检、独立单矿的顺序，不把各来源相加。
	rates := maps.Clone(evidence.scouted)
	maps.Copy(rates, evidence.checked)
	for id, actual := range prior.Actuals {
		rate := actual.ConnectedMining[coalItemID]
		if finite(rate) && significant(rate) {
			rates[id] = rate
		}
	}
	mergeExpansionCoalRates(rates, policy.surveyedMining[coalItemID])
	for id := range rates {
		key := resourceSite{planetID: id, itemID: coalItemID}
		if !planets[id].Buildable || policy.excludedSources[key] {
			delete(rates, id)
		}
	}
	addedLimit := false
	for id, cap := range evidence.failed {
		key := resourceSite{planetID: id, itemID: coalItemID}
		if !planets[id].Buildable || policy.excludedSources[key] {
			continue
		}
		// 联合摆位失败和独立勘查是两种工况；只有前者用于试摆限额。
		// 限额不低于已验证的整星实接量，更大的未知矿区仍由原候选探索。
		cap = max(cap, prior.Actuals[id].ConnectedMining[coalItemID])
		if old, exists := policy.sourceLimits[key]; exists && old <= cap {
			continue
		}
		if !addedLimit {
			policy.sourceLimits = maps.Clone(policy.sourceLimits)
			if policy.sourceLimits == nil {
				policy.sourceLimits = map[resourceSite]float64{}
			}
			addedLimit = true
		}
		policy.sourceLimits[key] = cap
	}
	if len(rates) == 0 && !addedLimit {
		return policy, false
	}
	policy.surveyedMining = maps.Clone(policy.surveyedMining)
	if policy.surveyedMining == nil {
		policy.surveyedMining = map[int]map[int64]float64{}
	}
	if len(rates) > 0 {
		policy.surveyedMining[coalItemID] = rates
	}
	policy.prioritySolid = coalItemID
	return policy, true
}

// retainedCoalGrowth 沿用旧工地与直采航线，只给有联合失败回执的煤口增加试摆限额。
// 旧整星接通量只作保底优先额度，其他物品和无提示变体仍容许增长。
func retainedCoalGrowth(ctx context.Context, policy assignment, prior *Result, planets map[int64]Planet) (assignment, bool) {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if ctx.Err() != nil || evidence == nil || prior == nil || !prior.Verified || !policy.retainedWorksites || len(evidence.failed) == 0 {
		return policy, false
	}
	limits := maps.Clone(policy.sourceLimits)
	if limits == nil {
		limits = map[resourceSite]float64{}
	}
	changed := false
	for id, rate := range evidence.failed {
		key := resourceSite{planetID: id, itemID: coalItemID}
		if !planets[id].Buildable || policy.excludedSources[key] {
			continue
		}
		cap := max(rate, prior.Actuals[id].ConnectedMining[coalItemID])
		if limit, ok := limits[key]; !ok || cap < limit {
			limits[key] = cap
			changed = true
		}
	}
	if !changed {
		return policy, false
	}
	// 独立煤勘和联合通过量只参与优先排矿，不作新增矿区的上限。
	rates := maps.Clone(evidence.scouted)
	maps.Copy(rates, evidence.checked)
	maps.Copy(rates, policy.surveyedMining[coalItemID])
	policy.surveyedMining = maps.Clone(policy.surveyedMining)
	if policy.surveyedMining == nil {
		policy.surveyedMining = map[int]map[int64]float64{}
	}
	policy.surveyedMining[coalItemID] = rates
	policy.sourceLimits = limits
	return policy, true
}

type retainedExpansionSeed struct {
	policy        assignment
	coalGrowth    bool
	coalIncrement bool
}

// withRetainedCoalFallback 在继承已验采序的种子之后，保留原默认采序的同工地候选。
func withRetainedCoalFallback(seeds []retainedExpansionSeed) []retainedExpansionSeed {
	for _, seed := range seeds {
		if len(seed.policy.coalFirstSites) > 0 && !seed.coalIncrement && !seed.coalGrowth {
			seed.policy.coalFirstSites = nil
			seeds = append(seeds, seed)
		}
	}
	return seeds
}

// retainedCoalIncrement 只提供真实联合接通额度作为优先来源，不制造新上限，也不改其他原矿及制造工地。
func retainedCoalIncrement(ctx context.Context, policy assignment, prior *Result) (assignment, bool) {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if evidence == nil || prior == nil || !prior.Verified || !policy.retainedWorksites || len(policy.surveyedMining[coalItemID]) == 0 || ctx.Err() != nil {
		return policy, false
	}
	// 上个获选整星仍占有其铁、铜和其它设施。更早联合试摆量即使较大，也不能抬高这份实际合同的确认额度。
	// 需要增长时用当前矿序和全矿需求重验，由 probeRetainedCoalOrder 单独写入新候选。
	policy.measuredCoalLocal = measuredCoalLocal(*prior, policy.preferredMiningRoutes[coalItemID])
	return policy, true
}

// coalFirstOnSite 只变更本候选单星采集次序；源预检和整星施工拿到同一排列。
func coalFirstOnSite(site PlanetPlan) PlanetPlan {
	i := slices.IndexFunc(site.Mines, func(m Mine) bool { return m.ItemID == coalItemID && m.Kind == "solid" })
	if i > 0 {
		site.Mines = slices.Clone(site.Mines)
		coal := site.Mines[i]
		copy(site.Mines[1:i+1], site.Mines[:i])
		site.Mines[0] = coal
	}
	return site
}

func unsurveyedCoal(book Result, measured map[int64]float64) float64 {
	var missing float64
	for _, site := range book.Planets {
		for _, mine := range site.Mines {
			if mine.ItemID == coalItemID {
				missing += max(0, mine.RatePerMinute-measured[site.PlanetID])
			}
		}
	}
	return missing
}

// improvesRetainedCoalCoverage 优先试摆确实消耗了新增实测额度、且未知煤量更少的合同。
// 部分实测不证明整单可行，原候选不从队列移除，所有工地仍需核验。
func improvesRetainedCoalCoverage(before, trial Result, measured, updated map[int64]float64) bool {
	if (trial.Status != "ready" && trial.Status != "conditional") || len(trial.Planets) == 0 {
		return false
	}
	missing := unsurveyedCoal(trial, updated)
	return significant(unsurveyedCoal(before, measured)-missing) &&
		significant(unsurveyedCoal(trial, measured)-missing)
}

// probeRetainedCoalOrder 只在少量已有煤区尝试改变优先施工的矿种。
// 独立煤勘只筛试验点，所需铁、油、水与其它工地合同一律不删。通过的试量只作为下一候选的软提示。
func probeRetainedCoalOrder(ctx context.Context, policy assignment, book Result, planets map[int64]Planet, check func(context.Context, PlanetPlan) error, belt int) (assignment, bool) {
	evidence, _ := ctx.Value(expansionCoalKey{}).(*expansionCoalEvidence)
	if check == nil || evidence == nil || policy.measuredCoalLocal == nil || ctx.Err() != nil {
		return policy, false
	}
	measured := policy.surveyedMining[coalItemID]
	missing := unsurveyedCoal(book, measured)
	if !significant(missing) {
		return policy, false
	}
	if belt == 0 {
		belt = 3
	}
	lane, err := transport.BeltCapacityPerMinute(belt)
	if err != nil || lane <= 0 {
		return policy, false
	}
	type source struct {
		site     PlanetPlan
		original PlanetPlan
		room     float64
	}
	var sources []source
	for _, site := range book.Planets {
		if policy.excludedSources[resourceSite{site.PlanetID, coalItemID}] || !significant(measured[site.PlanetID]) {
			continue
		}
		index := slices.IndexFunc(site.Mines, func(m Mine) bool { return m.ItemID == coalItemID && m.Kind == "solid" })
		room := evidence.scouted[site.PlanetID] - measured[site.PlanetID]
		if index >= 0 && significant(room) {
			trial := coalFirstOnSite(site)
			if index == 0 {
				trial.Mines = slices.Clone(trial.Mines)
			}
			sources = append(sources, source{trial, site, room})
		}
	}
	slices.SortStableFunc(sources, func(a, b source) int {
		if a.room > b.room {
			return -1
		}
		if a.room < b.room {
			return 1
		}
		return 0
	})
	rates := maps.Clone(measured)
	first := maps.Clone(policy.coalFirstSites)
	if first == nil {
		first = map[int64]bool{}
	}
	changed := false
	waterTrials := 0
	for _, src := range sources[:min(3, len(sources))] {
		if ctx.Err() != nil || !significant(missing) {
			break
		}
		id := src.site.PlanetID
		extra := math.Ceil(missing/lane) * lane
		if src.room <= extra+lane {
			extra = src.room
		}
		for _, amount := range [...]float64{extra, extra - 2*lane, extra - 3*lane} {
			if !significant(amount) || ctx.Err() != nil {
				break
			}
			src.site.Mines[0].RatePerMinute = measured[id] + amount
			failure := check(ctx, src.site)
			coalFirst := src.original.Mines[0].ItemID != coalItemID || policy.coalFirstSites[id]
			var placement *SourcePlacementError
			if waterTrials < 2 && errors.As(failure, &placement) && placement.ItemID == 1000 {
				waterTrials++
				if displaced, ok := retainedCoalWaterSources(ctx, policy, src.site, book.Planets, planets, failure, check); ok {
					policy, failure = displaced, nil
					waterTrials = 2 // 新候选只信用这一组同时成立的水源试排。
				}
			}
			if errors.As(failure, &placement) && placement.ItemID != coalItemID && src.original.Mines[0].ItemID != coalItemID {
				// 煤提前可能让原先已接通的矿让位；沿用原矿序也能兑现增煤才入候选。
				unchanged := src.original
				unchanged.Mines = slices.Clone(unchanged.Mines)
				for i := range unchanged.Mines {
					if unchanged.Mines[i].ItemID == coalItemID {
						unchanged.Mines[i].RatePerMinute = src.site.Mines[0].RatePerMinute
						break
					}
				}
				if check(ctx, unchanged) == nil {
					failure, coalFirst = nil, false
				}
			}
			if failure == nil {
				rates[id] = src.site.Mines[0].RatePerMinute
				if coalFirst {
					first[id] = true
				}
				changed = true
				missing -= amount
				break
			}
		}
	}
	if significant(missing) && len(planets) > 0 {
		if additional := probeRetainedUnusedCoal(ctx, policy, book.Planets, planets, measured, lane, missing, check); len(additional) > 0 {
			maps.Copy(rates, additional)
			changed = true
		}
	}
	if ctx.Err() != nil || !changed {
		return policy, false
	}
	policy.surveyedMining = maps.Clone(policy.surveyedMining)
	policy.surveyedMining[coalItemID], policy.coalFirstSites = rates, first
	return policy, true
}

// retainedCoalWaterSources 只为发生联合占位冲突的候选试迁一段供水到已有工地。
// 两个源点均重验全部矿种。该回执只定试排额度，运输、燃料和整星实物继续由原流程核验。
func retainedCoalWaterSources(ctx context.Context, policy assignment, source PlanetPlan, sites []PlanetPlan, planets map[int64]Planet, cause error, check func(context.Context, PlanetPlan) error) (assignment, bool) {
	const water = 1000
	var failure *SourcePlacementError
	if len(planets) == 0 || !errors.As(cause, &failure) || failure.ItemID != water || !significant(failure.AvailableRatePerMinute) {
		return policy, false
	}
	index := slices.IndexFunc(source.Mines, func(m Mine) bool { return m.ItemID == water && m.Kind == "liquid" })
	if index < 0 {
		return policy, false
	}
	oldWater := source.Mines[index]
	displaced := oldWater.RatePerMinute - failure.AvailableRatePerMinute
	if !finite(displaced) || !significant(displaced) {
		return policy, false
	}
	trimmed := source
	trimmed.Mines = slices.Clone(source.Mines)
	trimmed.Mines[index].RatePerMinute = failure.AvailableRatePerMinute
	if check(ctx, trimmed) != nil || ctx.Err() != nil {
		return policy, false
	}
	var alternatives []PlanetPlan
	for _, site := range sites {
		if site.PlanetID == source.PlanetID || !planets[site.PlanetID].Buildable || policy.excludedSources[resourceSite{site.PlanetID, water}] ||
			!slices.ContainsFunc(planets[site.PlanetID].Resources, func(r Resource) bool { return r.ItemID == water && r.Kind == "liquid" }) {
			continue
		}
		alternatives = append(alternatives, site)
	}
	origin := planets[source.PlanetID]
	slices.SortStableFunc(alternatives, func(a, b PlanetPlan) int {
		return cmp.Compare(distance(origin, planets[a.PlanetID]), distance(origin, planets[b.PlanetID]))
	})
	for _, alternate := range alternatives[:min(2, len(alternatives))] {
		if ctx.Err() != nil {
			break
		}
		id := alternate.PlanetID
		alternate.Mines = slices.Clone(alternate.Mines)
		i := slices.IndexFunc(alternate.Mines, func(m Mine) bool { return m.ItemID == water && m.Kind == "liquid" })
		if i < 0 {
			// 保持旧工地所有矿种的次序，新增矿种从最后寻找空位。
			extra := oldWater
			extra.RatePerMinute = 0
			alternate.Mines = append(alternate.Mines, extra)
			i = len(alternate.Mines) - 1
		}
		need := alternate.Mines[i].RatePerMinute + displaced
		if limit, set := policy.sourceLimits[resourceSite{id, water}]; set && need > limit {
			continue
		}
		alternate.Mines[i].RatePerMinute = need
		// 试摆实际需要的星际出带。不在这里决定最终目标星与船运合同。
		if !slices.ContainsFunc(alternate.Ports, func(p Port) bool { return p.ItemID == water && p.Kind == "export" }) {
			alternate.Ports = append(slices.Clone(alternate.Ports), Port{ItemID: water, Kind: "export", RatePerMinute: displaced, PeerPlanetID: source.PlanetID})
		}
		if check(ctx, alternate) != nil || ctx.Err() != nil {
			continue
		}
		policy.sourceLimits = maps.Clone(policy.sourceLimits)
		if policy.sourceLimits == nil {
			policy.sourceLimits = map[resourceSite]float64{}
		}
		key := resourceSite{source.PlanetID, water}
		if old, set := policy.sourceLimits[key]; set && old < trimmed.Mines[index].RatePerMinute {
			return policy, false
		}
		policy.sourceLimits[key] = trimmed.Mines[index].RatePerMinute
		policy.surveyedMining = maps.Clone(policy.surveyedMining)
		if policy.surveyedMining == nil {
			policy.surveyedMining = map[int]map[int64]float64{}
		}
		waterRates := maps.Clone(policy.surveyedMining[water])
		if waterRates == nil {
			waterRates = map[int64]float64{}
		}
		waterRates[source.PlanetID], waterRates[id] = trimmed.Mines[index].RatePerMinute, need
		policy.surveyedMining[water] = waterRates
		return policy, true
	}
	return policy, false
}

// probeRetainedUnusedCoal 只在已冻结的制造星上实查少量新煤塔。
// 矿种清单只负责挑井，真正能加到下一候选的是同一合同下已摆过的量。
func probeRetainedUnusedCoal(ctx context.Context, policy assignment, sites []PlanetPlan, planets map[int64]Planet, measured map[int64]float64, lane, missing float64, check func(context.Context, PlanetPlan) error) map[int64]float64 {
	var template Mine
	for _, site := range sites {
		if i := slices.IndexFunc(site.Mines, func(m Mine) bool { return m.ItemID == coalItemID && m.Kind == "solid" }); i >= 0 {
			template = site.Mines[i]
			break
		}
	}
	if template.ItemID == 0 {
		return nil
	}
	observed := map[int64]float64{}
	attempted := 0
	for _, site := range sites {
		if attempted >= 2 || !significant(missing) || ctx.Err() != nil {
			break
		}
		id := site.PlanetID
		key := resourceSite{id, coalItemID}
		p := planets[id]
		if len(site.Mines) != 0 || len(site.Plan.Productions) == 0 || !p.Buildable || significant(measured[id]) || policy.excludedSources[key] ||
			!slices.ContainsFunc(p.Resources, func(r Resource) bool { return r.ItemID == coalItemID && r.Kind == "solid" }) {
			continue
		}
		peer := int64(0)
		for _, other := range sites {
			if other.PlanetID != id && slices.ContainsFunc(other.Ports, func(p Port) bool { return p.ItemID == coalItemID && p.Kind == "import" }) {
				peer = other.PlanetID
				break
			}
		}
		if peer == 0 {
			continue
		}
		need := min(3*lane, math.Ceil(missing/lane)*lane)
		if limit, ok := policy.sourceLimits[key]; ok {
			need = min(need, limit)
		}
		if !significant(need) {
			continue
		}
		attempted++
		mine := template
		mine.RatePerMinute, mine.Count = need, 1
		site.Mines = []Mine{mine}
		site.Ports = append(slices.Clone(site.Ports), Port{ItemID: coalItemID, Kind: "mining", RatePerMinute: need}, Port{ItemID: coalItemID, Kind: "export", RatePerMinute: need, PeerPlanetID: peer})
		if err := check(ctx, site); err != nil {
			var failure *SourcePlacementError
			if ctx.Err() != nil || !errors.As(err, &failure) || failure.ItemID != coalItemID || !significant(failure.AvailableRatePerMinute) || failure.AvailableRatePerMinute >= need {
				continue
			}
			need = failure.AvailableRatePerMinute
			site.Mines[0].RatePerMinute = need
			site.Ports[len(site.Ports)-1].RatePerMinute = need
			site.Ports[len(site.Ports)-2].RatePerMinute = need
			if check(ctx, site) != nil {
				continue
			}
		}
		if ctx.Err() != nil {
			break
		}
		observed[id] = need
		missing -= need
	}
	return observed
}

// nextRetainedExpansion 惰性量化一份能够结算的旧工地合同，其余旧工地变体留待实摆反馈后继续。
func nextRetainedExpansion(ctx context.Context, pending *[]retainedExpansionSeed, prior *Result, planets map[int64]Planet, evaluate func(assignment) Result) []evaluated {
	for len(*pending) > 0 && ctx.Err() == nil {
		entry := (*pending)[0]
		*pending = (*pending)[1:]
		if entry.coalGrowth {
			var ok bool
			entry.policy, ok = retainedCoalGrowth(ctx, entry.policy, prior, planets)
			if !ok {
				continue
			}
		}
		if entry.coalIncrement {
			var ok bool
			entry.policy, ok = retainedCoalIncrement(ctx, entry.policy, prior)
			if !ok {
				continue
			}
		}
		trial := evaluate(entry.policy)
		if (trial.Status != "ready" && trial.Status != "conditional") || len(trial.Planets) == 0 {
			continue
		}
		checked := evaluated{result: trial, policy: entry.policy}
		if len(entry.policy.miningWitnesses) == 0 {
			return []evaluated{checked}
		}
		// 原始矿区落位回放失败时，保留按相同合同重新实摆的候选。
		plain := checked
		plain.policy.miningWitnesses = nil
		return []evaluated{checked, plain}
	}
	return nil
}
