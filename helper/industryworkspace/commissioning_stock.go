package industryworkspace

// 文件职责：按实物收发槽计算蓄电器周转库存和满船首发时间。
// 使用：生成开工说明。边界：不改变长期分流、船队或外供，首轮只估算按表备货并优先发船的情形。

import (
	"cmp"
	"container/heap"
	"math"
	"slices"

	"DysonSphereBox/helper/transport"
)

// startupSlot 按施工图地址识别同一实物槽。缺少图纸信息的旧记录只能按原槽引用区分。
type startupSlot struct {
	planet int64
	sheet  int
	tower  int32
	number int
	legacy *freightSlot
}

// startupAddress 优先使用分图内的塔编号与槽号，不依赖内存中的副本地址。
func startupAddress(s *freightSlot) startupSlot {
	if s == nil || s.tower == nil || s.number < 1 {
		return startupSlot{legacy: s}
	}
	return startupSlot{planet: s.tower.id, sheet: s.tower.sheet, tower: s.tower.index, number: s.number}
}

// startupLot 表示同向同货的一对收发槽。rate 是合并后的配额，batches 仍是整条航线的凭证。
type startupLot struct {
	key                                laneKey
	from, to                           startupSlot
	rate, share, cargo, seconds, round float64
	batches, ships, capacity           int
	unavailable                        bool
}

// canStartLot 核对这一对槽能否独立发出并接收第一整船。老记录没有配船、容量时只作参考估算。
func canStartLot(row freightRow, physical bool) bool {
	l, src, dst := row.lane, row.from, row.to
	if !(l.rate > 0 && row.share > 0) || math.IsInf(l.rate*row.share, 0) || src == nil || dst == nil {
		return false
	}
	if (physical || src.capacity > 0) && float64(src.capacity) < l.cargo ||
		(physical || dst.capacity > 0) && float64(dst.capacity) < l.cargo {
		return false
	}
	if src.tower != nil && (physical || src.tower.launch != 0 || src.load > 0 || src.capacity > 0) {
		if src.tower.ships < 1 || src.tower.ships > 10 {
			return false
		}
	}
	if !physical {
		return true
	}
	return src.tower != nil && dst.tower != nil && src.number > 0 && dst.number > 0 &&
		src.tower.id == l.key.from && dst.tower.id == l.key.to && src.item == l.key.item && dst.item == l.key.item &&
		src.remote == 1 && dst.remote == 2 && src.load > 0 && src.tower.launch == 100 && !math.IsInf(l.round, 0) &&
		l.seconds > 0 && l.round >= l.seconds && l.cargo > 0
}

// startupLots 保留首见顺序，避免同时备齐的几批货因映射遍历顺序改变首发次序。
func (b *Bundle) startupLots(cargo float64, only ...laneKey) []startupLot {
	type pair struct {
		key      laneKey
		from, to startupSlot
	}
	var lots []startupLot
	positions := map[pair]int{}
	covered := map[laneKey]bool{}
	physical := b.freight != nil && b.freight.towers != nil
	if b.freight != nil {
		for _, row := range b.freight.rows {
			l := row.lane
			if l == nil || len(only) != 0 && !slices.Contains(only, l.key) {
				continue
			}
			covered[l.key] = true
			p := pair{l.key, startupAddress(row.from), startupAddress(row.to)}
			i, known := positions[p]
			if !known || row.from == nil || row.to == nil {
				i = len(lots)
				positions[p] = i
				lots = append(lots, startupLot{key: l.key, from: p.from, to: p.to})
			}
			v := &lots[i]
			v.rate += l.rate * row.share
			v.share += row.share
			v.batches = max(v.batches, l.batches)
			v.cargo = max(v.cargo, l.cargo)
			v.seconds = max(v.seconds, l.seconds)
			v.round = max(v.round, l.round)
			v.unavailable = v.unavailable || !canStartLot(row, physical)
			if row.from != nil && row.from.tower != nil {
				v.capacity = row.from.capacity
				v.ships = row.from.tower.ships
			}
		}
	}
	// 未留下拆塔记录的航线按每条原记录独立备船。玩家手动运输没有自动首发时刻。
	for _, r := range b.Report.Routes {
		k := laneKey{r.FromPlanetID, r.ToPlanetID, r.ItemID}
		if r.VesselLoad == 0 || covered[k] || len(only) != 0 && !slices.Contains(only, k) {
			continue
		}
		lots = append(lots, startupLot{key: k, rate: r.RatePerMinute, share: 1, cargo: cargo,
			seconds: r.OutboundSeconds, round: r.RoundTripSeconds, unavailable: physical || !(r.VesselLoad > 0)})
	}
	for i := range lots {
		if lots[i].cargo <= 0 {
			lots[i].cargo = cargo
		}
	}
	return lots
}

// accumulatorStock 分别计算空、满方向的首批和在途量。设备内两端各留一件，不能与航线周转共用。
func (b *Bundle) accumulatorStock(charge, discharge int64, count int, cargo float64) int {
	type stock struct {
		first, flying, booked, size int
	}
	lanes := map[laneKey]stock{}
	for _, v := range b.startupLots(cargo, laneKey{charge, discharge, 2207}, laneKey{discharge, charge, 2206}) {
		if !(v.cargo > 0 && v.cargo < float64(math.MaxInt)) {
			return -1
		}
		lag := v.seconds
		if lag <= 0 {
			lag = v.round
		}
		batches, err := transport.InboundBatches(v.rate, lag, v.cargo)
		if err != nil {
			// 缺航时的旧合同把整线预订按合并后的实物份额分摊取整，每对至少保留一船在途。
			booked := math.Ceil(float64(v.batches) * v.share)
			if !(booked >= 0 && booked < float64(math.MaxInt)) || v.rate > 0 && lag > 0 {
				return -1
			}
			batches = max(1, int(booked))
		}
		s := lanes[v.key]
		if batches > math.MaxInt-s.flying {
			return -1
		}
		s.first++
		s.flying += batches
		s.booked = max(s.booked, v.batches)
		s.size = max(s.size, int(math.Ceil(v.cargo)))
		lanes[v.key] = s
	}
	total := 2 * count
	for _, s := range lanes {
		if max(s.flying, s.booked) > (math.MaxInt-total)/s.size-s.first {
			return -1
		}
		total += (s.first + max(s.flying, s.booked)) * s.size
	}
	return total
}

// startupReceipt 是同一实物收槽的冷启动记录。首船按实际发槽、备齐和等船分别记录。
type startupReceipt struct {
	from                                      startupSlot
	first, all, ready, departure, cargo, rate float64
	sources                                   int
}

// startupTimes 分开记录首船和所有收发槽各到一船的时间。全部到齐为负表示至少一路无法确定首发。
type startupTimes struct {
	first, all map[freightKey]float64
	receipts   map[startupSlot]startupReceipt
	reference  bool
}

// startupDeparture 按物量备齐时间派船，同刻按原顺序取货。order 保留首次排序，满仓等待不能让同槽后批插队。
type startupDeparture struct {
	lot   startupLot
	ready float64
	order int
}

type startupQueue []startupDeparture

func (q startupQueue) Len() int { return len(q) }
func (q startupQueue) Less(i, j int) bool {
	if q[i].ready != q[j].ready {
		return q[i].ready < q[j].ready
	}
	return q[i].order < q[j].order
}
func (q startupQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *startupQueue) Push(x any)   { *q = append(*q, x.(startupDeparture)) }
func (q *startupQueue) Pop() any {
	last := len(*q) - 1
	v := (*q)[last]
	*q = (*q)[:last]
	return v
}

// startupSupply 保存同一发槽累计装出的货量和因等船满仓而未能入库的货量。
// 分航向的配额时钟仍独立，物理仓容、供料和等待损失只按实际发槽计算一次。
type startupSupply struct {
	rate, sent, lost float64
	stops            []startupStop
}

// startupStop 记录满仓时累计可入库量及其后的累计停产量。已进仓的几船保留原备齐顺序。
type startupStop struct{ through, lost float64 }

func (s *startupSupply) ready(cargo, planned float64) float64 {
	need := s.sent + cargo
	for len(s.stops) > 0 && s.stops[0].through < need {
		s.lost = s.stops[0].lost
		s.stops = s.stops[1:]
	}
	if s.lost == 0 {
		return planned
	}
	return max(planned, (need+s.lost)/s.rate)
}

func (s *startupSupply) dispatched(depart, cargo float64, capacity int) {
	// 到发船时能产出 rate×depart 件，早先送走 sent 件，塔内至多再装 capacity 件。
	// 已停产的部分不会在之后的批次中重新出现。
	through := s.sent + float64(capacity)
	lost := s.rate*depart - through
	if lost > s.lost && (len(s.stops) == 0 || lost > s.stops[len(s.stops)-1].lost) {
		s.stops = append(s.stops, startupStop{through, lost})
	}
	s.sent += cargo
}

// startupShipments 按发槽和目的星各自备货，同一配额可在目的星各收货槽间轮发。
// 同塔各槽共享实配船，按备齐顺序派遣，返航前不可再用。未模拟后续批次、补电排队或游戏实际选站。
func (b *Bundle) startupShipments(cargo float64) startupTimes {
	return b.startupDispatch(cargo, nil)
}

// startupDispatch 仅对整轮货量确能预存在同一发槽的情形免去备货等待。
// 每一船仍要占用实配船位并经过同样的去程和返航，整塔其它货物会参与竞争。
func (b *Bundle) startupDispatch(cargo float64, staged map[startupSlot]bool) startupTimes {
	return b.firstRound(cargo, staged, false)
}

// firstRound 默认按目的星份额各自备货。可另算同一实物发槽跨目的星共用现货，
// 此时仍需对每条物理连接各送出一整船；不挪用其它发槽，不挤掉回程，不能作为点火保证。
func (b *Bundle) firstRound(cargo float64, staged map[startupSlot]bool, pooled bool) startupTimes {
	type source struct {
		key  laneKey
		slot startupSlot
	}
	group := func(v startupLot) source {
		key := v.key
		if pooled && v.from.number > 0 {
			key.to = 0
		}
		return source{key, v.from}
	}
	lots := b.startupLots(cargo)
	times := startupTimes{first: map[freightKey]float64{}, all: map[freightKey]float64{}, receipts: map[startupSlot]startupReceipt{}}
	rates := map[source]float64{}
	buffers := map[startupSlot]*startupSupply{}
	for _, v := range lots {
		if v.to != (startupSlot{}) {
			r := times.receipts[v.to]
			r.sources++
			r.rate += v.rate
			times.receipts[v.to] = r
		}
		if !v.unavailable {
			rates[group(v)] += v.rate
			if v.capacity > 0 && v.from.number > 0 && !staged[v.from] {
				if buffers[v.from] == nil {
					buffers[v.from] = &startupSupply{}
				}
				buffers[v.from].rate += v.rate
			}
		}
	}
	unavailable := func(v startupLot) {
		times.all[freightKey{v.key.to, v.key.item}] = -1
		if v.to != (startupSlot{}) {
			r := times.receipts[v.to]
			r.all = -1
			times.receipts[v.to] = r
		}
	}
	orders := map[source]int{}
	var queue startupQueue
	for _, v := range lots {
		if v.unavailable {
			unavailable(v)
			continue
		}
		src := group(v)
		orders[src]++
		rate, n := rates[src], orders[src]
		if v.from == (startupSlot{}) {
			rate, n = v.rate, 1
		}
		if v.seconds <= 0 {
			v.seconds = v.round
			times.reference = true
		}
		ready := float64(n) * v.cargo / rate
		if !(rate > 0 && v.cargo > 0 && v.seconds > 0 && ready > 0) || math.IsInf(rate+v.cargo+v.seconds+ready, 0) {
			unavailable(v)
			continue
		}
		if staged[v.from] {
			ready = 0
		}
		queue = append(queue, startupDeparture{lot: v, ready: ready})
	}
	slices.SortStableFunc(queue, func(a, b startupDeparture) int { return cmp.Compare(a.ready, b.ready) })
	for i := range queue {
		queue[i].order = i
	}
	// 已按备齐时间排序，天然满足最小堆顺序。只在前船等到满仓时推迟后批，再让同塔其它槽竞争空船。
	fleets := map[startupSlot][]float64{}
	for len(queue) > 0 {
		d := queue[0]
		v, depart := d.lot, d.ready
		buffer := buffers[v.from]
		if buffer != nil {
			if at := buffer.ready(v.cargo, depart); at > depart {
				queue[0].ready = at
				heap.Fix(&queue, 0)
				continue
			}
		}
		heap.Pop(&queue)
		k := freightKey{v.key.to, v.key.item}
		if v.ships > 0 && v.ships <= 10 && v.round >= v.seconds && v.from.number > 0 {
			tower := v.from
			tower.number = 0
			ships := fleets[tower]
			if ships == nil {
				ships = make([]float64, v.ships)
				fleets[tower] = ships
			}
			next := slices.Index(ships, slices.Min(ships))
			depart = max(depart, ships[next])
			ships[next] = depart + v.round/60
		} else {
			times.reference = true
		}
		if buffer != nil {
			buffer.dispatched(depart, v.cargo, v.capacity)
		}
		arrival := depart + v.seconds/60
		if v.to != (startupSlot{}) {
			r := times.receipts[v.to]
			if r.first == 0 || arrival < r.first {
				r.from, r.first, r.ready, r.departure, r.cargo = v.from, arrival, d.ready, depart, v.cargo
			}
			if r.all >= 0 {
				r.all = max(r.all, arrival)
			}
			times.receipts[v.to] = r
		}
		if times.first[k] == 0 || arrival < times.first[k] {
			times.first[k] = arrival
		}
		if times.all[k] >= 0 {
			times.all[k] = max(times.all[k], arrival)
		}
	}
	return times
}

// firstShipments 返回每种物资首轮全部到齐的等待分钟数。
func (b *Bundle) firstShipments(cargo float64) map[freightKey]float64 {
	return b.startupShipments(cargo).all
}
