package industryworkspace

// 文件职责：将星球合同拆到真实塔对并验收。使用：最终扩采和分图之后、发布工包之前。
// 边界：只分配既有船时和整船额度，玩家自行运输的无船合同仍在原施工说明列出。

import (
	"context"
	"errors"
	"fmt"
	"math"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// errArrivalPeak 用于区分可通过隔离站对消除的集中发运峰值和其他合同错误。
var errArrivalPeak = errors.New("集中发运超过接收槽整船容量")

// freightKey 职责：区分同货多地与同星多货。使用：收发端双向对账。边界：不拿同星的别种货物抵扣。
type freightKey struct {
	id   int64
	item int
}

// laneKey 职责：合并重复运输记录。使用：整船取整之前。边界：同一航线的去程时间必须一致。
type laneKey struct {
	from, to int64
	item     int
}

// freightLane 职责：保存星球对的合计工单。使用：分流前核对两端合同。边界：整船额度在同源的多座发送塔之间共享。
type freightLane struct {
	key                                        laneKey
	energy                                     float64 // 每次发船扣电，单位 MJ。
	orbitLow, orbitHigh                        float64 // 当前航向的派遣距离区间，供分图出口核对。
	rate, seconds, round, load, warpers, cargo float64
	batches                                    int
}

// freightRow 职责：记录一对真实货槽分担的比例。使用：逐塔复核和施工表。边界：份额为长期目标，单次仍需满船。
type freightRow struct {
	lane     *freightLane
	from, to *freightSlot
	share    float64
}

// freightEqual 职责：吸收拆分、汇总的浮点尾差。使用：速率与船时对账。边界：非有限值不能通过。
func freightEqual(a, b float64) bool {
	return !math.IsInf(a, 0) && !math.IsInf(b, 0) && math.Abs(a-b) <= 1e-9*max(1, math.Abs(a), math.Abs(b))
}

// freightLanes 职责：合并同源合同，并从收发两端的实物端口独立对账。使用：最终的换线、重签及拆图结果。
// 边界：无船的玩家运输不冒充物流塔航线。禁运在原版的配对检查中优先于指定站对。
func (b *Bundle) freightLanes() ([]*freightLane, error) {
	var lanes []*freightLane
	index := map[laneKey]*freightLane{}
	for _, route := range b.Report.Routes {
		if route.VesselLoad == 0 {
			continue
		}
		k := laneKey{route.FromPlanetID, route.ToPlanetID, route.ItemID}
		if _, banned := b.snapshot.RemoteAstroRules(k.from, k.to, int64(k.item)); banned {
			return nil, fmt.Errorf("存档禁止星球 %d 和 %d 之间运输物品 %d", k.from, k.to, k.item)
		}
		l := index[k]
		if l == nil {
			l = &freightLane{key: k, orbitLow: route.OrbitMinMeters, orbitHigh: route.OrbitMaxMeters, seconds: route.OutboundSeconds, round: route.RoundTripSeconds, energy: route.VesselEnergyMJ}
			index[k] = l
			lanes = append(lanes, l)
		}
		if k.from == k.to || !(route.RatePerMinute > 0 && route.VesselLoad > 0 && l.seconds > 0 && l.round >= l.seconds) ||
			l.orbitLow != route.OrbitMinMeters || l.orbitHigh != route.OrbitMaxMeters || l.seconds != route.OutboundSeconds || l.round != route.RoundTripSeconds || l.energy != route.VesselEnergyMJ {
			return nil, fmt.Errorf("星球 %d 至 %d 物品 %d 的航程参数不一致", k.from, k.to, k.item)
		}
		l.rate += route.RatePerMinute
		l.load += route.VesselLoad
		l.warpers += route.WarperRatePerMinute
	}
	sent, received := map[laneKey]float64{}, map[laneKey]float64{}
	for _, site := range b.Report.Planets {
		for _, p := range site.Ports {
			switch p.Kind {
			case "import":
				received[laneKey{p.PeerPlanetID, site.ID, p.ItemID}] += p.RatePerMinute
			case "export":
				sent[laneKey{site.ID, p.PeerPlanetID, p.ItemID}] += p.RatePerMinute
			}
		}
	}
	for _, l := range lanes {
		k := l.key
		if !freightEqual(sent[k], l.rate) || !freightEqual(received[k], l.rate) {
			return nil, fmt.Errorf("星球 %d 至 %d 物品 %d 合同 %g，实物发送 %g、接收 %g", k.from, k.to, k.item, l.rate, sent[k], received[k])
		}
		delete(sent, k)
		delete(received, k)
	}
	if len(sent)+len(received) > 0 {
		return nil, fmt.Errorf("施工图存在没有派船合同的远程端口")
	}
	return lanes, nil
}

// pairFreight 职责：将逐货种实配船时和接收余量约束同时施加到所有航线。使用：完整施工核验。边界：失败时不发布部分表格。
// 逻辑流：1. 绑定配船和接带点 => 2. 合并航线并还原去程整船预订 => 3. 匹配相容的站对 => 4. 逐槽复算总量。
func (b *Bundle) pairFreight(ctx context.Context) error {
	m := b.freight
	m.feeds = map[int64]*freightSlot{}
	lanes, err := b.freightLanes()
	if err != nil {
		return err
	}
	inbound := map[freightKey]industryplan.InboundCargo{}
	warpers := map[int64]float64{}
	for _, e := range b.Report.External {
		if e.Kind == "warpers" {
			warpers[e.PlanetID] += e.RatePerMinute
		}
	}
	for _, site := range b.Plan.Planets {
		actual := b.Plan.Actuals[site.PlanetID]
		if err := m.bindFleet(site, actual); err != nil {
			return err
		}
		if err := m.bindWarperFeed(site.PlanetID, actual, warpers[site.PlanetID], b.Request.Options.BeltLevel); err != nil {
			return err
		}
		for _, c := range site.Inbound {
			inbound[freightKey{site.PlanetID, c.ItemID}] = c
		}
	}
	// 指定站对和站组都不限制由哪一端派船。有船的收货端可自行去取货，不能借用已经签给出口的船时。
	if affected := m.sharedVesselDemand(); len(affected) != 0 {
		return affected
	}
	requested := map[freightKey]float64{}
	batches := map[freightKey]int{}
	loads := map[freightKey]float64{}
	contracts := map[laneKey]bool{}
	for _, l := range lanes {
		k := l.key
		dst := freightKey{k.to, k.item}
		l.cargo = inbound[dst].Cargo
		l.batches, err = transport.InboundBatches(l.rate, l.seconds, l.cargo)
		if err != nil {
			return fmt.Errorf("星球 %d 至 %d 物品 %d：%w", k.from, k.to, k.item, err)
		}
		if !freightEqual(l.rate*l.round/60/l.cargo, l.load) || l.warpers != 0 && !freightEqual(l.warpers, 2*l.rate/l.cargo) {
			return fmt.Errorf("星球 %d 至 %d 物品 %d 的船时或翘曲器与满载航程不符", k.from, k.to, k.item)
		}
		requested[dst] += l.rate
		batches[dst] += l.batches
		loads[freightKey{k.from, k.item}] += l.load
		contracts[k] = true
	}
	for k, c := range inbound {
		if batches[k] != c.Batches || !freightEqual(requested[k], c.RatePerMinute) {
			return fmt.Errorf("星球 %d 物品 %d 的去程预订与收货合同不一致", k.id, k.item)
		}
	}
	sources, sinks := map[freightKey][]*freightSlot{}, map[freightKey][]*freightSlot{}
	capacity, err := transport.StationItemCapacity(2104)
	if err != nil {
		return err
	}
	var mask uint64
	if b.Report.RemoteGroup > 0 {
		mask = uint64(1) << (b.Report.RemoteGroup - 1)
	}
	for _, s := range b.Report.Planets {
		for _, t := range m.towers[s.ID] {
			for i := range t.slots {
				slot := &t.slots[i]
				if slot.item == 0 || slot.remote == 0 {
					continue
				}
				if t.group != mask || t.priority != 4 || t.auto != 0 {
					return fmt.Errorf("星球 %d 第 %d 张塔 #%d 的指定航线、站组或自动补船设置与清单不符", t.id, t.sheet, t.index)
				}
				key := freightKey{t.id, slot.item}
				if slot.remote == 1 {
					if slot.load <= 0 && loads[key] > 0 {
						return fmt.Errorf("星球 %d 第 %d 张塔 #%d 的物品 %d 远供槽没有分配船时", t.id, t.sheet, t.index, slot.item)
					}
					if slot.load > 0 {
						sources[key] = append(sources[key], slot)
					}
				} else if c, ok := inbound[key]; ok && slot.remote == 2 {
					n := transport.SlotBatches(min(slot.capacity, capacity), c.Cargo)
					if slot.batches > 0 && slot.batches != n {
						return fmt.Errorf("星球 %d 物品 %d 的接带槽与实物容量不符", t.id, slot.item)
					}
					slot.batches = n
					if n > 0 && slot.limit > 0 {
						sinks[key] = append(sinks[key], slot)
					}
				}
			}
		}
	}
	if err := prepareDirectArrivals(sinks); err != nil {
		return err
	}
	// 分仓逐槽限制整个缓冲期的来货量。制造或燃料的实测带口不受仓储限速影响。
	for _, site := range b.Report.Planets {
		for _, p := range site.Ports {
			if p.Kind == "storage" && p.StorageItems > 0 && p.RatePerMinute > 0 {
				for _, s := range sinks[freightKey{site.ID, p.ItemID}] {
					if s.direct || s.local == 0 || s.local == 2 && math.IsInf(s.limit, 1) {
						s.storageSeconds = max(s.storageSeconds, 60*float64(p.StorageItems)/p.RatePerMinute)
						s.limit = min(s.limit, p.RatePerMinute*float64(min(s.capacity, capacity))/float64(p.StorageItems))
					}
				}
			}
		}
	}
	if mask == 0 {
		err := m.assignArrivals(ctx, lanes, sources, sinks, contracts, capacity)
		if err == nil {
			err = m.checkRows(lanes, sources)
		}
		if err != nil {
			// 优先复用已有的双向或多货站对，再决定是否建塔。联合配平也必须逐对预留整船。
			rows, retry := reallocateFreight(ctx, lanes, sources, sinks, loads, inbound, contracts)
			if retry == nil {
				m.rows = rows
				retry = m.checkRows(lanes, sources)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if retry != nil {
				m.rows = nil
				return fmt.Errorf("%w。现有站对复核未通过，%v", err, retry)
			}
		}
		return b.checkFreightRules(contracts)
	}
	// 原版站对不分运输方向。按首次出现次序合并星球对，避免回程货物相互放开未分配的槽。
	var order [][2]int64
	groups := map[[2]int64][]*freightLane{}
	for _, l := range lanes {
		k := [2]int64{min(l.key.from, l.key.to), max(l.key.from, l.key.to)}
		if len(groups[k]) == 0 {
			order = append(order, k)
		}
		groups[k] = append(groups[k], l)
	}
	for _, k := range order {
		rows, err := pairPlanetLanes(ctx, groups[k], sources, sinks, loads, inbound, contracts, true)
		if err != nil {
			return err
		}
		m.rows = append(m.rows, rows...)
	}
	if err := m.checkRows(lanes, sources); err != nil {
		return err
	}
	return b.checkFreightRules(contracts)
}

// checkRows 职责：对分流结果重新按合同、共享船时、翘曲器及每个货槽汇总。使用：发布前交叉验算。
// 边界：逐对独立整船与整线份额分别复核，不允许跨槽相抵或挪用独立仓的进口。
func (m *freightManifest) checkRows(lanes []*freightLane, sources map[freightKey][]*freightSlot) error {
	sum := map[*freightLane]float64{}
	load, warp := map[*freightSlot]float64{}, map[*freightSlot]float64{}
	sent := map[*freightSlot]float64{}
	trips, power := map[*freightSlot]float64{}, map[*freightSlot]float64{}
	directed := make(map[*freightSlot]map[int64]float64)
	rates, hours := map[freightKey]float64{}, map[freightKey]float64{}
	in, reserved := map[*freightSlot]float64{}, map[*freightSlot]float64{}
	for _, row := range m.rows {
		l, f := row.lane, row.share
		if row.to.tower.ships > 0 {
			return fmt.Errorf("星球 %d 收货塔 #%d 仍会主动派走发货船", row.to.tower.id, row.to.tower.index)
		}
		if !(f > shareNoise) || row.from.remote != 1 || row.to.remote != 2 || row.from.item != l.key.item || row.to.item != l.key.item ||
			row.from.tower.id != l.key.from || row.to.tower.id != l.key.to || float64(row.from.capacity) < l.cargo {
			return fmt.Errorf("物品 %d 的逐塔航线没有匹配的满载货槽", l.key.item)
		}
		sum[l] += f
		load[row.from] += f * l.load
		sent[row.from] += f * l.rate
		// 供需换配后再次对实物射程及曲速两端核对。非曲速船不能在轨道远端临时请求额外补给。
		if l.orbitHigh > 0 {
			t := row.from.tower
			if t == nil || !(l.orbitLow > 0 && l.orbitHigh >= l.orbitLow && t.warp > 0 && l.orbitHigh < float64(t.range100)*100) ||
				l.warpers > 0 && (t.mandatory != 1 || float64(t.warp) > l.orbitLow) || l.warpers == 0 && float64(t.warp) <= l.orbitHigh {
				return fmt.Errorf("星球 %d 至 %d 的发货塔射程或曲速设置无法覆盖公转范围", l.key.from, l.key.to)
			}
		}
		if len(row.from.sailings) > 0 {
			if directed[row.from] == nil {
				directed[row.from] = make(map[int64]float64)
			}
			directed[row.from][l.key.to] += f
		}
		if c := row.from.power; c.FlowVesselMW > 0 || len(row.from.sailings) > 0 {
			// 重签只能采用实际航向的单位船时峰值。逐条复查，避免用平均耗电掩盖短途密集派船。
			if len(row.from.sailings) > 0 && !(l.round > 0 && l.energy/l.round <= c.MaxVesselMW) {
				return fmt.Errorf("星球 %d 塔 #%d 的物品 %d 补能不足以支持实际航向", l.key.from, row.from.tower.index, l.key.item)
			}
			if !(l.energy > 0 && l.energy <= c.MaxTripEnergyMJ && l.cargo > 0 && c.TripsPerShipSecond > 0) {
				return fmt.Errorf("星球 %d 塔 #%d 的物品 %d 航次扣电或载量与充电合同不符", l.key.from, row.from.tower.index, l.key.item)
			}
			n := f * l.rate / 60 / l.cargo
			trips[row.from] += n
			power[row.from] += n * l.energy
		}
		warp[row.from] += f * l.warpers
		in[row.to] += f * l.rate
		reserved[row.to] += f * float64(l.batches)
	}
	for _, l := range lanes {
		key := freightKey{l.key.from, l.key.item}
		rates[key] += l.rate
		hours[key] += l.load
		if !freightEqual(sum[l], 1) {
			return fmt.Errorf("星球 %d 至 %d 的物品 %d 未完全分流", l.key.from, l.key.to, l.key.item)
		}
	}
	for key, slots := range sources {
		for _, s := range slots {
			if c := s.power; c.FlowVesselMW > 0 || len(s.sailings) > 0 {
				if !freightEqual(trips[s], c.TripsPerShipSecond*c.VesselLoad) || !(power[s] <= c.DispatchPowerMW()+1e-9) {
					return fmt.Errorf("星球 %d 第 %d 张塔 #%d 物品 %d 的实际发船频率或功率超出逐槽充电依据", s.tower.id, s.tower.sheet, s.tower.index, s.item)
				}
			}
			if len(s.sailings) > 0 {
				if err := checkSailingFractions(s, directed[s], sent[s], rates[key]*s.load/hours[key]); err != nil {
					return err
				}
			} else if hours[key] <= 0 || !freightEqual(sent[s], rates[key]*s.load/hours[key]) {
				return fmt.Errorf("星球 %d 第 %d 张塔 #%d 物品 %d 的实际发货量超出分配依据", s.tower.id, s.tower.sheet, s.tower.index, s.item)
			}
			if !freightEqual(load[s], s.load) || !freightEqual(warp[s], s.warpers) {
				return fmt.Errorf("星球 %d 第 %d 张塔 #%d 物品 %d 的船时或曲速补给与配船不符", s.tower.id, s.tower.sheet, s.tower.index, s.item)
			}
		}
	}
	if err := m.checkDirectArrivals(in); err != nil {
		return err
	}
	// 额外补槽、共组和联合再配平都要验证在途与原合同缓冲期的合计整船数。
	peaks := arrivalOccupancy(m.rows, true)
	for s, rate := range in {
		if peaks[s] > s.batches {
			return fmt.Errorf("星球 %d 第 %d 张塔 #%d 物品 %d %w，需 %d 船，实际仅容 %d 船", s.tower.id, s.tower.sheet, s.tower.index, s.item, errArrivalPeak, peaks[s], s.batches)
		}
		if rate > s.limit+1e-8 || reserved[s] > float64(s.batches)+1e-9 {
			return fmt.Errorf("星球 %d 第 %d 张塔 #%d 的物品 %d 需要 %g 件/分、%g 船，超出带口或槽容", s.tower.id, s.tower.sheet, s.tower.index, s.item, rate, reserved[s])
		}
	}
	return nil
}
