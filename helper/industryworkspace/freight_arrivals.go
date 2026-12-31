package industryworkspace

// 文件职责：把需要独立攒满发船的实物货槽纳入接收端在途核算。
// 使用：逐塔配船及消纳上限均已确定时。边界：不借用落地库存、不挪用同货其它槽的整船零头。

import (
	"cmp"
	"context"
	"math"
	"slices"
)

// arrivalDemand 合并相同发收槽，独立计算各物理来源的去程峰值。即使一条星际航线分成多塔，也各自留足整船。
func arrivalDemand(rows []freightRow) map[*freightSlot]int {
	return arrivalOccupancy(rows, false)
}

// arrivalOccupancy 对无出带的余料分仓计入约定的空仓缓冲时间。每个物理来源的满船在途单和
// 已送达批次属于同一列船，在连续时间窗内合并后向上取整。普通进料口只计算去程。
func arrivalOccupancy(rows []freightRow, includeStorage bool) map[*freightSlot]int {
	type link struct{ src, dst *freightSlot }
	loads := map[link]float64{}
	for _, r := range rows {
		l := r.lane
		span := l.seconds
		if includeStorage && r.to != nil {
			span += r.to.storageSeconds
		}
		loads[link{r.from, r.to}] += l.rate * r.share * span / 60 / l.cargo
	}
	total := map[*freightSlot]int{}
	for p, q := range loads {
		total[p.dst] += int(math.Ceil(q))
	}
	return total
}

func (r freightRow) tripBatches() float64 {
	span := r.lane.seconds
	if r.to != nil {
		span += r.to.storageSeconds
	}
	return r.lane.rate * r.share * span / 60 / r.lane.cargo
}

// inboundLot 表示一座发货塔对一个目的星的确定供货份额。优先发往没有反向副作用的收货槽。
type inboundLot struct {
	freightRow
	slots []int
}
type arrivalRoom struct {
	slot       *freightSlot
	rate, book float64
	trips      int
}

// fit 先求连续的接带和航线预订上界，再精确回代独立整船数，避免反算除法把一船边界吞掉。
func (a arrivalRoom) fit(r freightRow) float64 {
	if a.trips <= 0 || a.rate <= 0 || a.book <= 0 {
		return 0
	}
	l := r.lane
	f := min(r.share, a.rate/l.rate, a.book/float64(l.batches))
	if r.share*l.rate <= a.rate+1e-10 && r.share*float64(l.batches) <= a.book+1e-12 {
		f = r.share
	}
	r.share = f
	r.to = a.slot
	if r.tripBatches() > float64(a.trips) {
		span := l.seconds
		if a.slot != nil {
			span += a.slot.storageSeconds
		}
		r.share = min(f, float64(a.trips)*l.cargo*60/span/l.rate)
		for r.tripBatches() > float64(a.trips) {
			r.share = math.Nextafter(r.share, 0)
		}
	}
	return r.share
}

// distributeArrivals 在同一收货星内按真实来源分配。每个货槽同时维护速率、原预订和独立在途三项余额。
func distributeArrivals(ctx context.Context, offers []freightRow, dst []*freightSlot, contracts map[laneKey]bool, perSlot int) ([]freightRow, []float64) {
	jobs := make([]inboundLot, len(offers))
	for i, r := range offers {
		if ctx.Err() != nil {
			return nil, nil
		}
		jobs[i].freightRow = r
		for j, d := range dst {
			ok, shared, _ := compatiblePair(r.from.tower, d.tower, contracts)
			if ok && !shared && d.reserve == 0 {
				jobs[i].slots = append(jobs[i].slots, j)
			}
		}
	}
	var jobsForReserve []int
	var empty freightSlot
	for j, d := range dst {
		empty.storageSeconds = max(empty.storageSeconds, d.storageSeconds)
		if d.reserve > 0 {
			jobsForReserve = append(jobsForReserve, j)
		}
	}
	slices.SortStableFunc(jobsForReserve, func(i, j int) int { return cmp.Compare(dst[i].reserve, dst[j].reserve) })
	var bestExtra []float64
	var bestRows []freightRow
	penalty := math.Inf(1)
	for order := 0; order < 6; order++ {
		if ctx.Err() != nil {
			return nil, nil
		}
		slices.SortStableFunc(jobs, func(x, y inboundLot) int {
			if v := cmp.Compare(len(x.slots), len(y.slots)); v != 0 {
				return v
			}
			switch order % 3 {
			case 0:
				return cmp.Compare(y.tripBatches(), x.tripBatches())
			case 1:
				return cmp.Compare(y.lane.rate*y.share, x.lane.rate*x.share)
			default:
				return cmp.Compare(x.tripBatches(), y.tripBatches())
			}
		})
		room := make([]arrivalRoom, len(dst))
		for j, s := range dst {
			room[j] = arrivalRoom{s, s.limit, float64(s.batches), s.batches}
		}
		rows := make([]freightRow, 0, len(jobs)+len(dst))
		var deferred []freightRow
		for _, o := range jobs {
			r := o.freightRow
			for r.share > shareNoise {
				best, portion := -1, 0.
				score := math.Inf(1)
				for _, j := range o.slots {
					a := room[j]
					f := a.fit(r)
					if f <= shareNoise {
						continue
					}
					// 优先整笔落地。等量候选先压紧剩余仓位，另一轮则优先填满有带路限制的收货槽。
					part := freightRow{r.lane, r.from, a.slot, f}
					left := float64(a.trips) - math.Ceil(part.tripBatches())
					if order >= 3 {
						left = a.rate - r.lane.rate*f
					}
					if f > portion || f == portion && left < score {
						best, portion, score = j, f, left
					}
				}
				if best < 0 {
					deferred = append(deferred, r)
					break
				}
				a := &room[best]
				row := freightRow{r.lane, r.from, a.slot, portion}
				rows = append(rows, row)
				a.trips -= int(math.Ceil(row.tripBatches()))
				a.rate -= row.lane.rate * portion
				a.book -= float64(row.lane.batches) * portion
				r.share -= portion
			}

		}
		var leftover []freightRow
		for _, o := range deferred {
			for _, j := range jobsForReserve {
				if o.share <= shareNoise {
					break
				}
				a := &room[j]
				if ok, shared, _ := compatiblePair(o.from.tower, a.slot.tower, contracts); !ok || shared {
					continue
				}
				f := a.fit(o)
				if f <= shareNoise {
					continue
				}
				part := freightRow{o.lane, o.from, a.slot, f}
				a.trips -= int(math.Ceil(part.tripBatches()))
				a.rate -= o.lane.rate * f
				a.book -= float64(o.lane.batches) * f
				o.share -= f
				rows = append(rows, part)
			}
			if o.share > shareNoise {
				leftover = append(leftover, o)
			}
		}
		deferred = leftover
		if len(deferred) == 0 {
			// 一条供货至少对应一个站对，达到下界后无需再换顺序。
			if len(rows) == len(jobs) {
				return rows, nil
			}
			if bestRows == nil || len(rows) < len(bestRows) {
				bestRows = rows
			}
			continue
		}
		if bestRows != nil || perSlot < 1 {
			continue
		}
		// 用虚拟空槽量出剩余速率，只有实物重建和全量复查成功后才允许发布。
		var extra []float64
		var amount float64
		free := arrivalRoom{}
		for _, o := range deferred {
			for o.share > shareNoise {
				if free.trips <= 0 || free.book <= shareNoise {
					free = arrivalRoom{&empty, math.Inf(1), float64(perSlot), perSlot}
					extra = append(extra, 0)
				}
				f := free.fit(o)
				if f <= shareNoise {
					if free.trips == perSlot {
						return nil, nil
					}
					free.trips = 0
					continue
				}
				part := freightRow{o.lane, o.from, free.slot, f}
				free.trips -= int(math.Ceil(part.tripBatches()))
				free.book -= float64(o.lane.batches) * f
				extra[len(extra)-1] += o.lane.rate * f
				amount += o.lane.rate * f
				o.share -= f
			}
		}
		// 少转运可以直接降低派机及供电开销。流量相同时才比较额外塔数。
		if amount < penalty-1e-8 || math.Abs(amount-penalty) <= 1e-8 && len(extra) < len(bestExtra) {
			bestExtra, penalty = extra, amount
		}
	}
	if bestRows != nil {
		return bestRows, nil
	}
	return nil, bestExtra
}
