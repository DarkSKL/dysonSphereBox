package planet

// 文件职责：在已实装的进料塔中减少需要各等一整船的小流量远需槽。
// 使用：仅在原图有完整后备时，于 appendEnergy 之后、configureFleetCharging 之前调用。
// 边界：不改船货、燃料、发电或外供合同。这里只生成候选，不能替代分图回读、逐航线重签和启动验收。

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// smallInboundGroup 对照实接带与本次预约。small 只列可撤的普通进料远需，排除独立交付。
type smallInboundGroup struct {
	cargo     industryplan.InboundCargo
	small     map[int]bool
	demand    map[int]float64
	relays    []int
	made      float64
	removed   float64
	receivers int
}

// smallInboundPlan 保存一个具体的合并位置。own 只允许原有燃料出带就地取用。
type smallInboundPlan struct {
	tower, slot int
	own         float64
}

// inboundStationOK 核对原版星际塔、标准全程派机范围和建筑编号。缺实物的槽不可作为首批库存。
func inboundStationOK(req *Request, i int) bool {
	if i < 0 || i >= len(req.Objects) {
		return false
	}
	o := &req.Objects[i]
	b := &o.Building
	return b.Index == int32(i) && b.ItemID == 2104 && b.ModelIndex == 50 && o.First.Height == 0 &&
		len(b.Parameters) == 2048 && b.Parameters[321] == -100000000
}

// collectSmallInbound 逐槽对照仓容、角色、出入带和整星净进口。允许本地产出，但不将其分给进口船。
// 一小时只用于试排顺序。独立交付、手工供料、矿点、仓储、额外补槽和同货出口仍走原图。
func collectSmallInbound(req *Request, input ProductionRequest, a *industryplan.PlanetActual, c industryplan.InboundCargo, capacity int) *smallInboundGroup {
	item := c.ItemID
	if item <= 0 || item == fleetWarperItem || !(c.RatePerMinute > 0) || !(c.Cargo > 0) ||
		c.Batches <= 0 || req.receivingImports[item] > 0 || len(input.Options.ArrivalRates[item]) != 0 ||
		input.Options.ArrivalWarehouses[item] != 0 || c.MissingBatches(*a) != 0 {
		return nil
	}
	for k := range req.directImports {
		if k.item == item {
			return nil
		}
	}
	for _, m := range req.mineCoverage {
		if m.ItemID == item {
			return nil
		}
	}
	for _, ports := range [][]industryplan.Port{input.Plan.Ports, a.Ports} {
		var incoming float64
		for _, p := range ports {
			if p.ItemID != item {
				continue
			}
			if p.Kind == "import" {
				incoming += p.RatePerMinute
			} else if p.Kind != "power-fuel" {
				return nil
			}
		}
		if !sailingEqual(incoming, c.RatePerMinute) {
			return nil
		}
	}
	g := &smallInboundGroup{cargo: c, small: map[int]bool{}, demand: map[int]float64{}}
	output := map[int]float64{}
	var used float64
	for _, p := range req.localPorts {
		if p.ItemID != item {
			continue
		}
		if !(p.RatePerMinute > 0) || !inboundStationOK(req, p.BuildingIndex) {
			return nil
		}
		switch p.Kind {
		case "external-input":
			g.demand[p.BuildingIndex] += p.RatePerMinute
			used += p.RatePerMinute
		case "target-output", "leftover", "external-output":
			output[p.BuildingIndex] += p.RatePerMinute
			g.made += p.RatePerMinute
		default:
			return nil
		}
	}
	if !sailingEqual(used, g.made+c.RatePerMinute) {
		return nil
	}
	book := map[int]industryplan.InboundSink{}
	var batches int
	for _, s := range a.InboundSinks {
		if s.ItemID != item {
			continue
		}
		i := int(s.BuildingIndex)
		if _, dup := book[i]; dup || s.Direct || s.Reserve != 0 || s.Batches <= 0 ||
			!(s.RatePerMinute > 0) || math.IsInf(s.RatePerMinute, 0) || !inboundStationOK(req, i) {
			return nil
		}
		book[i] = s
		batches += s.Batches
	}
	if batches != a.InboundCapacity[item] || len(book) < 2 {
		return nil
	}
	g.receivers = len(book)
	seen := 0
	for i := range req.Objects {
		b := &req.Objects[i].Building
		if b.ItemID != 2104 {
			continue
		}
		found := false
		for n := 0; n < 5 && 6*n+3 < len(b.Parameters); n++ {
			p := b.Parameters[6*n:]
			if int(p[0]) != item {
				continue
			}
			if found || !inboundStationOK(req, i) || int(p[3]) < input.Options.DroneCargo {
				return nil
			}
			found = true
			s, booked := book[i]
			if booked != (p[2] == 2) || booked && s.Batches != transport.SlotBatches(min(capacity, int(p[3])), c.Cargo) {
				return nil
			}
			switch {
			case p[1] == 2 && (p[2] == 0 || p[2] == 2) && g.demand[i] > 0 && output[i] == 0:
				seen++
				if booked {
					if s.Relay || s.RatePerMinute > g.demand[i] && !sailingEqual(s.RatePerMinute, g.demand[i]) {
						return nil
					}
					if 60*s.RatePerMinute < c.Cargo {
						g.small[i] = true
						g.removed += s.RatePerMinute
					}
				}
			case p[1] == 1 && p[2] == 0 && output[i] > 0 && g.demand[i] == 0:
				seen++
			case p[1] == 1 && booked && s.Relay && output[i] == 0 && g.demand[i] == 0:
				g.relays = append(g.relays, i)
			default:
				return nil
			}
			delete(book, i)
		}
	}
	if len(book) > 0 || seen != len(g.demand)+len(output) || len(g.small) == 0 {
		return nil
	}
	return g
}

// smallInboundPlans 优先原有中继，再试最远带口距离最短的空槽。仅纯进口燃料可让一座原带口兼转送。
// 不动原有隔离货槽、发货塔和补给专塔。既有中继和空槽均不占用原本地生产的出带槽。
func smallInboundPlans(req *Request, input ProductionRequest, a *industryplan.PlanetActual, g *smallInboundGroup) []smallInboundPlan {
	blocked := map[int]bool{}
	for _, s := range a.Fleet {
		blocked[int(s.BuildingIndex)] = true
	}
	if a.WarperFeed != nil {
		blocked[int(a.WarperFeed.BuildingIndex)] = true
	}
	item := g.cargo.ItemID
	var plans []smallInboundPlan
	var available []int
	for i := range req.Objects {
		if blocked[i] || !inboundStationOK(req, i) {
			continue
		}
		o := &req.Objects[i]
		b := &o.Building
		for n := range 5 {
			if b.Parameters[n*6] > 0 && b.Parameters[n*6+2] == 1 {
				blocked[i] = true
				break
			}
		}
		if blocked[i] {
			continue
		}
		if slices.Contains(g.relays, i) {
			plans = append(plans, smallInboundPlan{tower: i, slot: stationSlot(b, item)})
		} else if stationSlot(b, item) < 0 && stationSlot(b, 0) >= 0 {
			available = append(available, i)
		}
	}
	if len(g.small) >= 2 && len(available) > 0 {
		var peers []localDroneEndpoint
		for _, i := range slices.Sorted(maps.Keys(g.demand)) {
			peers = append(peers, localDroneEndpoint{tower: i, rate: g.demand[i]})
		}
		dispatch := fleetDispatch{req: req, rates: map[int]float64{item: g.removed}}
		if i, n := inboundFreeSlot(&dispatch, available, item, peers); i >= 0 && n >= 0 {
			plans = append(plans, smallInboundPlan{tower: i, slot: n})
		}
	}
	if len(g.relays) == 0 && g.made == 0 && a.Power.FuelItemID == item &&
		sailingEqual(a.Power.FuelRatePerMinute, g.cargo.RatePerMinute) {
		best := smallInboundPlan{tower: -1}
		for _, i := range slices.Sorted(maps.Keys(g.demand)) {
			b := &req.Objects[i].Building
			n := stationSlot(b, item)
			if blocked[i] || req.Objects[i].Module == isolatedInboundModule || n < 0 || b.Parameters[n*6+2] != 2 {
				continue
			}
			// 除兼用塔自身外只撤小份额。原有大份额直收不改成纯本需。
			remain := g.receivers - len(g.small)
			if !g.small[i] {
				remain--
			}
			if remain == 0 && g.demand[i] > best.own && g.demand[i] < g.cargo.RatePerMinute {
				best = smallInboundPlan{tower: i, slot: n, own: g.demand[i]}
			}
		}
		if best.tower >= 0 {
			plans = append(plans, best)
		}
	}
	return plans
}

// poolInboundSlots 仅撤去选中进料塔的远需。保留其它预约的原始顺序、上限、专仓标志和实物整船数。
func poolInboundSlots(req *Request, a *industryplan.PlanetActual, g *smallInboundGroup, plan smallInboundPlan, capacity int) (float64, bool) {
	c := g.cargo
	item := c.ItemID
	o := &req.Objects[plan.tower]
	slot := o.Building.Parameters[6*plan.slot:]
	if slot[0] == 0 {
		slot[0], slot[3] = int32(item), int32(capacity)
	}
	slot[1], slot[2] = 1, 2
	for i := range g.small {
		if i != plan.tower {
			b := &req.Objects[i].Building
			b.Parameters[6*stationSlot(b, item)+2] = 0
		}
	}
	batches := transport.SlotBatches(min(capacity, int(slot[3])), c.Cargo)
	hub := industryplan.InboundSink{
		BuildingIndex: int32(plan.tower), ItemID: item, Relay: true, Batches: batches,
		Longitude: math.Remainder(o.First.Longitude, 2*math.Pi) * 180 / math.Pi, Latitude: o.First.Latitude * 180 / math.Pi,
	}
	old := a.InboundSinks
	next := make([]industryplan.InboundSink, 0, len(old))
	raw, at := batches, -1
	var retained, otherRelays, prior float64
	for _, s := range old {
		if s.ItemID == item {
			i := int(s.BuildingIndex)
			if i == plan.tower {
				at = len(next)
				next = append(next, hub)
				prior = s.RatePerMinute
				continue
			}
			if g.small[i] {
				continue
			}
			raw += s.Batches
			retained += min(s.RatePerMinute, c.RatePerMinute*float64(s.Batches)/float64(c.Batches))
			if s.Relay {
				otherRelays += s.RatePerMinute
			}
		}
		next = append(next, s)
	}
	if at < 0 {
		at = len(next)
		next = append(next, hub)
	}
	// 本自产与进口共存时，原直收带口之和可超过进口总量。不能把真实毛消耗再记成进口。
	rate := min(c.RatePerMinute, prior+g.removed)
	if plan.own > 0 || retained == 0 {
		rate = c.RatePerMinute
	}
	if len(next) >= len(old) || batches <= 0 || rate <= 0 || rate < prior ||
		rate+retained+1e-8 < c.RatePerMinute || rate > float64(batches)*c.RatePerMinute/float64(c.Batches)+1e-8 {
		return 0, false
	}
	next[at].RatePerMinute = rate
	a.InboundSinks = next
	a.InboundCapacity = maps.Clone(a.InboundCapacity)
	a.InboundCapacity[item] = raw
	// 兼用燃料塔从同一仓就地出带，只有剩下部分飞行。其整船和入仓上限仍是全量。
	return g.made + min(c.RatePerMinute, rate+otherRelays) - plan.own, c.MissingBatches(*a) == 0
}

// poolInboundPower 只替换已核实的整星配送负荷。宽上界超限时恢复与燃料电厂相同的收紧后备。
// 逐站配机和充电不取收紧值，不增加既有外网实取，也不以持续负荷替代同时预充。
func poolInboundPower(req *Request, input ProductionRequest, a *industryplan.PlanetActual, previous float64) bool {
	power := *a.Power
	a.Power = &power
	power.RequiredMW += req.dronePowerMW - previous
	limit := power.PowerMW + min(req.requiredGridMW, power.ExternalGridMW)
	if power.RequiredMW > limit+1e-6 {
		upper := tightLocalDronePowerMW(req, input.Plan, a, input.Options.DroneCargo)
		if upper < req.dronePowerMW {
			power.RequiredMW += upper - req.dronePowerMW
			req.dronePowerMW = upper
			for i, note := range a.Warnings {
				if strings.HasPrefix(note, "本地无人机持续用电已预留 ") {
					if j := strings.Index(note, " MW（"); j >= 0 {
						a.Warnings[i] = fmt.Sprintf("本地无人机持续用电已预留 %.3f", upper) + note[j:]
					}
				}
			}
		}
	}
	if !(power.RequiredMW >= 0 && power.RequiredMW <= limit+1e-6) {
		return false
	}
	if power.ExternalGridMW > 0 {
		draw := max(0, power.RequiredMW-power.PowerMW)
		if draw > req.requiredGridMW {
			return false
		}
		req.requiredGridMW = draw
	}
	if configureFleetCharging(req, input.Plan, a) != nil {
		return false
	}
	joules := a.PlanetaryChargeJoules
	for _, r := range a.Charging {
		joules += int64(r.Joules)
	}
	return a.StartupReserveMW+float64(joules)*.00006 <= power.PowerMW+power.ExternalGridMW &&
		industryplan.CheckSiteWitness(input.Plan, *a) == nil
}

// tryInboundPlan 在本轮独占的建筑列表中临时替换整张塔参数。失败按引用还原，不依赖写入字段清单。
// 仅重算正式派机、电力和收货凭证。可选候选的退件不得反馈给制造拆分、缓存或其它工地。
func tryInboundPlan(ctx context.Context, base *Request, input ProductionRequest, actual *industryplan.PlanetActual, g *smallInboundGroup, plan smallInboundPlan, capacity int, towers []int) (ok bool) {
	trial, proof := *base, *actual
	original := make([][]int32, len(towers))
	for j, i := range towers {
		b := &trial.Objects[i].Building
		original[j] = b.Parameters
		b.Parameters = slices.Clone(b.Parameters)
	}
	defer func() {
		if !ok {
			for j, i := range towers {
				base.Objects[i].Building.Parameters = original[j]
			}
		}
	}()
	expected, valid := poolInboundSlots(&trial, &proof, g, plan, capacity)
	if !valid || !(expected > 0) || ctx.Err() != nil {
		return false
	}
	trial.droneChargingMW = nil
	trial.intakeDrones = map[int]int{}
	proof.Warnings, proof.Charging, proof.LocalFreight = nil, nil, nil
	if accountLocalFreight(&trial, input, &proof) != nil {
		return false
	}
	var measured float64
	for _, f := range proof.LocalFreight {
		if f.ItemID == g.cargo.ItemID {
			measured += f.RatePerMinute
		}
	}
	if !sailingEqual(measured, expected) || !poolInboundPower(&trial, input, &proof, base.dronePowerMW) || ctx.Err() != nil {
		return false
	}
	notes := slices.DeleteFunc(slices.Clone(actual.Warnings), func(note string) bool {
		return strings.HasPrefix(note, "本地无人机持续用电已预留 ") || strings.HasPrefix(note, "本星手动装入无人机的塔和数量为") ||
			strings.HasPrefix(note, "以下货物还有本地供需塔，尚无法从现有蓝图带路定出配送电耗")
	})
	proof.Warnings = append(notes, proof.Warnings...)
	t := intakeReceipt(&trial, input, g, plan)
	if len(t.Ends) == 0 || len(t.Ends) > math.MaxInt/t.Cargo {
		return false
	}
	// 同一货种可以由多座本供塔发货。首船抵达其中一座，不能代替逐个末端确认。
	proof.Warnings = append(proof.Warnings, fmt.Sprintf("物品 %d 改用本地中转。先按点火清单备料并预充，开机前核对首批到货表中 %d 个末端各实收至少 %d 件，合计至少 %d 件。兼用塔自身出带、点火和等待补给期间的消耗另计。", t.ItemID, len(t.Ends), t.Cargo, len(t.Ends)*t.Cargo))
	trial.intakeTransfers = append(trial.intakeTransfers, t)
	*base, *actual = trial, proof
	return true
}

// tryConsolidateInbound 按可撤小槽数优先试排，成功的货种保留到下一次整星联验。失败和取消不触碰调用方。
// 返回 true 表示已重算充电，仍须由调用方完成原版蓝图校验和全线验收。返回 false 时执行原充电流程。
func tryConsolidateInbound(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual) bool {
	if input.Plan.MaterialQuote() || actual.Power == nil || len(actual.InboundSinks) < 2 || ctx.Err() != nil ||
		input.Options.DroneCargo <= 0 || !(input.Options.DroneSpeed > 0) || industryplan.CheckSiteWitness(input.Plan, *actual) != nil {
		return false
	}
	capacity, err := transport.StationItemCapacity(2104)
	if err != nil {
		return false
	}
	input.Options.subdivision = nil
	var groups []*smallInboundGroup
	counts := map[int]int{}
	for _, s := range actual.InboundSinks {
		counts[s.ItemID]++
	}
	for _, c := range input.Plan.Inbound {
		if ctx.Err() != nil {
			return false
		}
		if counts[c.ItemID] >= 2 {
			if g := collectSmallInbound(req, input, actual, c, capacity); g != nil {
				groups = append(groups, g)
			}
			delete(counts, c.ItemID)
		}
	}
	slices.SortFunc(groups, func(a, b *smallInboundGroup) int {
		return cmp.Or(cmp.Compare(len(b.small), len(a.small)), cmp.Compare(a.cargo.ItemID, b.cargo.ItemID))
	})
	current, proof := *req, *actual
	current.intakeTransfers = nil
	var towers []int
	changed := false
	for _, g := range groups {
		for _, plan := range smallInboundPlans(&current, input, &proof, g) {
			if ctx.Err() != nil {
				return false
			}
			if towers == nil {
				// 只复制一次建筑表。各次试排仅复制可能被派机、充电和货槽设定改写的星际塔参数。
				current.Objects = slices.Clone(req.Objects)
				for i := range current.Objects {
					if current.Objects[i].Building.ItemID == 2104 {
						towers = append(towers, i)
					}
				}
			}
			if tryInboundPlan(ctx, &current, input, &proof, g, plan, capacity, towers) {
				changed = true
				break
			}
		}
	}
	if !changed || ctx.Err() != nil {
		return false
	}
	// 其它货种可能让整星派机方向改变。只采用最后一次整星回执，不累加前几轮派机。
	for i := range current.intakeTransfers {
		t := &current.intakeTransfers[i]
		t.Hub.Drones = current.intakeDrones[t.Hub.tower]
		for j := range t.Ends {
			d := &t.Ends[j]
			d.Drones = current.intakeDrones[d.tower]
			if d.Drones+t.Hub.Drones <= 0 || !(d.RoundMinutes > 0) || math.IsInf(d.RoundMinutes, 0) {
				return false
			}
		}
	}
	*req, *actual = current, proof
	return true
}
