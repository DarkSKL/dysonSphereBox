package industryplan

// 文件职责：消除固矿已接入本地物流塔后仍需跨星运送的可替代流量。
// 使用：充分开发完成工地扩采后，对现有收发合同做一次有界试排。
// 边界：已接入能力只用于提出候选。重新核对带、矿权、船机、电力与整单交付后才能采用。

import (
	"context"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// ReviewExpandedMining 职责：只在原合同完成正式施工和同堆扩采后，尝试用已接通的本地矿替代部分远运。
// 使用：制造压缩和收发分组前，用同一份已验蓝图同时作为比较基线和失败后备。
// 边界：报价时推迟了反向出带和追加矿机，不足以证明能保留矿路。仅允许重建调拨两端，不重选生产工地。
func ReviewExpandedMining(ctx context.Context, req Request, world World, prior Result, rebuild CommissionSite, progress func(Progress)) Result {
	if !req.DevelopFully || !req.Mining.MaximizeOutput || !enabled(req.EnableMining, true) || !enabled(req.EnableLogistics, true) ||
		ctx.Err() != nil || isMaterialQuote(ctx) || !prior.Verified || prior.Development == nil || !prior.Development.Completed ||
		len(prior.ResourceGaps) > 0 || len(prior.Routes) == 0 || len(prior.Actuals) != len(prior.Planets) || rebuild == nil {
		return prior
	}
	order, profile, err := normalize(req)
	if err != nil {
		return prior
	}
	seed := developmentSeed{request: order, profile: profile, base: prior.Plan, planets: make(map[int64]Planet, len(world.Planets))}
	for _, p := range world.Planets {
		seed.planets[p.ID] = p
	}
	old := make(map[int64]PlanetPlan, len(prior.Planets))
	for _, p := range prior.Planets {
		if _, ok := seed.planets[p.PlanetID]; !ok || p.MaterialQuote() {
			return prior
		}
		old[p.PlanetID] = p
	}
	if progress == nil {
		progress = func(Progress) {}
	}
	validate := func(c context.Context, p PlanetPlan) (PlanetActual, error) {
		if slices.Equal(old[p.PlanetID].Mines, p.Mines) {
			return PlanetActual{}, fmt.Errorf("本地调拨不能重排未改变采矿合同的星球 %d", p.PlanetID)
		}
		actual, err := rebuild(c, p, prior.Actuals[p.PlanetID])
		if err == nil {
			err = CheckSiteWitness(p, actual)
		}
		return actual, err
	}
	return seed.reviewRouteChange(ctx, world, prior, validate, progress, "route-local-mine", seed.localMineRoutes)
}

// localMineChange 为已有矿口记录一对等量的减采与增采，索引按原工地顺序记录。
type localMineChange struct {
	route                 int
	source, receiver      int
	amount, savedShipTime float64
	minimumMinutes        float64
}

// localMineEndpoint 拒绝缺少实物回执、混源、中转和预留库存的矿口。
func localMineEndpoint(site PlanetPlan, item int, source bool) (int, bool) {
	index := -1
	for i, m := range site.Mines {
		if m.ItemID != item {
			continue
		}
		if index != -1 || m.Kind != "solid" || (m.Source != "saved" && m.Source != "generated") ||
			m.Count < 1 || !finite(m.RatePerMinute) || !significant(m.RatePerMinute) {
			return 0, false
		}
		index = i
	}
	if index < 0 {
		return 0, false
	}
	found := false
	for _, p := range site.Ports {
		if p.ItemID != item {
			continue
		}
		if p.StorageItems != 0 {
			return 0, false
		}
		switch p.Kind {
		case "mining":
			if found || p.PeerPlanetID != 0 || !sameExchangeRate(p.RatePerMinute, site.Mines[index].RatePerMinute) {
				return 0, false
			}
			found = true
		case "import":
			if source {
				return 0, false
			}
		case "export":
			if !source {
				return 0, false
			}
		default:
			return 0, false
		}
	}
	return index, found
}

// coveredStock 优先读取本次施工回执。独立输入没有施工储量时保留既有矿口数据。
func coveredStock(actual PlanetActual, mine Mine) (int64, bool) {
	if count, ok := actual.CoveredMining[mine.ItemID]; ok {
		return count, true
	}
	if mine.CoveredItems != nil && actual.CoveredMining == nil {
		return *mine.CoveredItems, true
	}
	return 0, false
}

// CheckMiningCoverage 职责：核对本地替代后两端的有限矿可采时长。使用：扩采后换线试排和后续物流重排。
// 边界：只认本次实装覆盖量。未调拨的矿种和无限资源不新增约束，实装证据丢失则退回原案。
func CheckMiningCoverage(site PlanetPlan, actual PlanetActual) error {
	for _, mine := range site.Mines {
		if mine.minimumCoverageMinutes == 0 {
			continue
		}
		stock, ok := actual.CoveredMining[mine.ItemID]
		if !ok || stock <= 0 || !finite(mine.RatePerMinute) || mine.RatePerMinute <= 0 ||
			float64(stock)/mine.RatePerMinute < mine.minimumCoverageMinutes {
			return fmt.Errorf("星球 %d 物品 %d 调拨后的实际矿区无法保证原有 %g 分钟供给", site.PlanetID, mine.ItemID, mine.minimumCoverageMinutes)
		}
	}
	return nil
}

// localMineRoutes 每轮只改动收益最高的一条跨星航线，按当前船舱的额定载量调节每分钟流量。
// 两端矿机均继续开工，保留至少每分钟一船的远运，避免制造新的慢槽与低频派船。
func (seed *developmentSeed) localMineRoutes(ctx context.Context, _ World, book Result, blocked map[int64]bool, rows map[int64]PlanetPlan) (Result, []Route) {
	cargo := seed.profile.Cargo
	if !finite(cargo) || cargo <= 0 {
		return book, nil
	}
	var best localMineChange
	for i, r := range book.Routes {
		if ctx.Err() != nil {
			return book, nil
		}
		from, to, item := r.FromPlanetID, r.ToPlanetID, r.ItemID
		if from == to || blocked[from] || blocked[to] || !finite(r.RatePerMinute) || r.RatePerMinute < 2*cargo ||
			!finite(r.WarperRatePerMinute) || r.WarperRatePerMinute <= 0 || !finite(r.RoundTripSeconds) || r.RoundTripSeconds <= 0 {
			continue
		}
		src, ok := localMineEndpoint(rows[from], item, true)
		if !ok {
			continue
		}
		dst, ok := localMineEndpoint(rows[to], item, false)
		if !ok {
			continue
		}
		s, t := rows[from].Mines[src], rows[to].Mines[dst]
		a, b := book.Actuals[from].ConnectedMining[item], book.Actuals[to].ConnectedMining[item]
		if !finite(a) || !finite(b) || a < s.RatePerMinute-quant.FlowTolerance(a, s.RatePerMinute) || b <= t.RatePerMinute {
			continue
		}
		free := min(b-t.RatePerMinute, s.RatePerMinute-cargo, r.RatePerMinute-cargo)
		// 已知覆盖量时，不缩短这对供矿星中较早的枯竭时间。
		sourceStock, sourceKnown := coveredStock(book.Actuals[from], s)
		targetStock, targetKnown := coveredStock(book.Actuals[to], t)
		if sourceKnown != targetKnown {
			continue
		}
		var earliest float64
		if sourceKnown {
			earliest = min(float64(sourceStock)/s.RatePerMinute, float64(targetStock)/t.RatePerMinute)
			if !finite(earliest) || earliest <= 0 {
				continue
			}
			free = min(free, float64(targetStock)/earliest-t.RatePerMinute)
		}
		amount := math.Floor(free/cargo) * cargo
		saved := amount / cargo * r.RoundTripSeconds
		if amount > best.amount || (amount == best.amount && amount > 0 && saved > best.savedShipTime) {
			best = localMineChange{i, src, dst, amount, saved, earliest}
		}
	}
	if best.amount <= 0 {
		return book, nil
	}
	r := book.Routes[best.route]
	edited := book
	edited.Planets = slices.Clone(book.Planets)
	for i, p := range edited.Planets {
		j, delta := best.source, -best.amount
		if p.PlanetID == r.ToPlanetID {
			j, delta = best.receiver, best.amount
		} else if p.PlanetID != r.FromPlanetID {
			continue
		}
		p.Mines = slices.Clone(p.Mines)
		p.Ports = slices.Clone(p.Ports)
		if !shiftExchangePort(&p, r.ItemID, "mining", 0, delta) {
			return book, nil
		}
		m := &p.Mines[j]
		m.RatePerMinute += delta
		m.minimumCoverageMinutes = max(m.minimumCoverageMinutes, best.minimumMinutes)
		if m.CoveredItems != nil {
			minutes := float64(*m.CoveredItems) / m.RatePerMinute
			m.AvailableMinutes = &minutes
		}
		edited.Planets[i] = p
	}
	routes := slices.Clone(book.Routes)
	routes[best.route].RatePerMinute -= best.amount
	return edited, routes
}

// keepsConnectedMines 保护实接速率和有限矿去重储量，不允许以某种矿的增益抵消另一种的损失。
func keepsConnectedMines(before, after Result) bool {
	for _, site := range after.Planets {
		if CheckMiningCoverage(site, after.Actuals[site.PlanetID]) != nil {
			return false
		}
	}
	for id, actual := range before.Actuals {
		for item, stock := range actual.CoveredMining {
			if n, ok := after.Actuals[id].CoveredMining[item]; !ok || n < stock {
				return false
			}
		}
		for item, rate := range actual.ConnectedMining {
			got := after.Actuals[id].ConnectedMining[item]
			if !finite(rate) || !finite(got) || got+quant.FlowTolerance(rate, got) < rate {
				return false
			}
		}
	}
	return true
}
