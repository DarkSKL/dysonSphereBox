package industryworkspace

// 文件职责：分别列出从空仓备货的首船、先在原发槽预存整轮货物后的航时及中转塔后面的本地末端。
// 使用：施工包和离线地图。边界：船机共享库存与充电，按配额轮发是估算条件，不能据此认定游戏保证到货。

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// departureStock 按整座发塔的单个实物货槽合计所有目的星的首轮整船，避免重复使用一个仓位。
type departureStock struct {
	slot        *freightSlot
	count       int
	cargo, rate float64
	priority    bool
}

func (s departureStock) quantity() float64 { return float64(s.count) * s.cargo }

// arrivalSchedule 保留货单首见顺序。只在发槽容得下全部首轮、且有一条慢支线时建议提前备齐。
func (b *Bundle) arrivalSchedule(cold startupTimes) ([]*freightSlot, []departureStock, map[startupSlot]bool) {
	var dest []*freightSlot
	var loads []departureStock
	pos := map[startupSlot]int{}
	used := map[startupSlot]bool{}
	slots := map[startupSlot]*freightSlot{}
	for _, r := range b.freight.rows {
		if r.from == nil || r.to == nil || r.lane == nil {
			continue
		}
		slots[startupAddress(r.from)] = r.from
		addr := startupAddress(r.to)
		if !used[addr] {
			used[addr] = true
			dest = append(dest, r.to)
		}
	}
	for _, lot := range b.startupLots(0) {
		slot := slots[lot.from]
		if slot == nil {
			continue
		}
		i, ok := pos[lot.from]
		if !ok {
			i = len(loads)
			pos[lot.from] = i
			loads = append(loads, departureStock{slot: slot, cargo: lot.cargo})
		}
		s := &loads[i]
		s.count++
		s.rate += lot.rate
		if lot.unavailable || lot.cargo != s.cargo {
			s.cargo = 0
		}
		if cold.receipts[lot.to].first > 60 {
			s.priority = true
		}
	}
	slices.SortStableFunc(dest, func(a, b *freightSlot) int {
		return cmp.Compare(cold.receipts[startupAddress(b)].first, cold.receipts[startupAddress(a)].first)
	})
	slices.SortStableFunc(loads, func(a, b departureStock) int {
		if a.priority != b.priority {
			if a.priority {
				return -1
			}
			return 1
		}
		return compareFreightSlot(a.slot, b.slot)
	})
	full := map[startupSlot]bool{}
	for _, s := range loads {
		if s.priority && s.cargo > 0 && s.quantity() <= float64(s.slot.capacity) {
			full[startupAddress(s.slot)] = true
		}
	}
	return dest, loads, full
}

// writeArrivalGuide 空仓与预存后两种时钟分列。预存来自正常上游，装船前仍须完成生产、点火、预充和补给。
func (b *Bundle) writeArrivalGuide(out *strings.Builder, item func(int) string, rates guideRates) {
	// 展示按实物分摊重算，保留原时钟中的备货量、等待时间及未取整的每船件数。
	sent, received := guideSlotRates(b.freight.rows)
	cold := b.startupShipments(0)
	dest, loads, full := b.arrivalSchedule(cold)
	prepared := b.startupDispatch(0, full)
	pooled := b.firstRound(0, nil, true)
	combined := b.firstRound(0, full, true)
	slow, late, after, shared, ready, unknown := 0, 0, 0, 0, 0, 0
	for k, t := range cold.receipts {
		if t.all < 0 {
			unknown++
		}
		if pooled.receipts[k].first > 60 {
			shared++
		}
		if combined.receipts[k].first > 60 {
			ready++
		}
		if t.first > 60 {
			slow++
		}
		if t.all > 60 {
			late++
		}
		if prepared.receipts[k].first > 60 {
			after++
		}
	}
	fmt.Fprintf(out, "\n首批到货与启运备货\n按上游满速、空仓起算，共 %d 个远程接收槽，首船超过一小时 %d 个，所有来源各送到一船超过一小时 %d 个。\n", len(cold.receipts), slow, late)
	if unknown > 0 {
		fmt.Fprintf(out, "有 %d 个槽缺少有效的来源或配船凭证。只列可核实的首船，未知时间留空，不计作到齐。\n", unknown)
	}
	out.WriteString("逐航向分开攒货是对照口径。同一塔内的同一实物发槽实际共用库存。共仓轮发按此槽的总产出攒满一船，按货单顺序每对收发槽各发一船。两种估算都要等待空船和返航。\n")
	fmt.Fprintf(out, "空仓共仓轮发时，首船超过一小时 %d 个槽。也可先用原定上游产出在 %d 个发货槽备齐首轮，另计备货时间。假设所选槽已备齐并统一启运，按航向分开备货仍超过一小时 %d 个槽，共仓轮发仍超过一小时 %d 个槽。\n", shared, len(full), after, ready)
	out.WriteString("收货塔不装船。预充后接通翘曲器并装入本地无人机。选用预存时，有建议量的发货塔先不装船。确认同塔各建议槽扣除本地和远程订单后仍有足额现货，接收仓可用，再给整塔一次装足船。同塔其余槽随塔启运，分批发货。上游供料或回程不能中断的塔直接按空仓分批发，无需等全线。\n")
	out.WriteString("表内首船发货地址、备齐、派船和去程只对应空仓逐航向估算，其余情形的首船可能来自不同的塔。备货时间按单槽满速净入库估算。点火、持续耗料和电力另行保障，不占用收货仓的在途预留。首船到达不代表各来源都已到齐。原版不保证按表轮换，补电排队和后续批次抢船还会延迟到货。以实际进料为准，不能从开工备料中扣减估算节省的时间。\n")
	w := csv.NewWriter(out)
	it := func(s *freightSlot) []string { return []string{strconv.Itoa(s.item), freightItemName(item(s.item))} }
	out.WriteString("\n【首批到货.csv】\n")
	_ = w.Write([]string{"接收星", "图序", "塔索引", "槽号", "经度", "纬度", "物品编号", "物品", "计划每分钟", "来源槽数", "每船件数", "空仓首船分钟", "空仓各来源首轮到齐分钟", "首船发货星", "发货图序", "发货塔索引", "发货槽", "备齐分钟", "派船分钟", "去程分钟", "预存后首船分钟", "预存后各来源首轮到齐分钟", "空仓共仓首船分钟", "空仓共仓各来源首轮到齐分钟", "预存共仓首船分钟", "预存共仓各来源首轮到齐分钟"})
	num := func(v float64) string {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return ""
		}
		return exactFreightRate(v)
	}
	for _, s := range dest {
		key := startupAddress(s)
		a, p := cold.receipts[key], prepared.receipts[key]
		row := append(freightAddress(s), it(s)...)
		row = append(row, rates.demand("arrivalItems", received[key]), strconv.Itoa(a.sources))
		if a.first <= 0 {
			_ = w.Write(append(row, make([]string, 16)...))
			continue
		}
		from := a.from
		u, v := pooled.receipts[key], combined.receipts[key]
		_ = w.Write(append(row, num(a.cargo), num(a.first), num(a.all),
			strconv.FormatInt(from.planet, 10), strconv.Itoa(from.sheet), strconv.Itoa(int(from.tower)), strconv.Itoa(from.number),
			num(a.ready), num(a.departure), num(a.first-a.departure), num(p.first), num(p.all), num(u.first), num(u.all), num(v.first), num(v.all)))
	}
	w.Flush()
	out.WriteString("【首批到货.csv 结束】\n\n【启运备货.csv】\n")
	_ = w.Write([]string{"发货星", "图序", "塔索引", "槽号", "经度", "纬度", "物品编号", "物品", "合计每分钟", "首轮目的槽数", "每船件数", "槽容量", "首轮合计件数", "建议先存件数", "满速攒够建议量分钟", "步骤"})
	for _, s := range loads {
		action := "正常备货"
		stock, wait := 0., 0.
		switch {
		case full[startupAddress(s.slot)]:
			stock = s.quantity()
			wait = stock / s.rate
			action = "等同塔各建议槽备齐再装船"
		case s.cargo <= 0:
			action = "核查配船与仓位"
		case s.quantity() > float64(s.slot.capacity):
			action = "随整塔启运后分批补货"
		}
		row := append(freightAddress(s.slot), it(s.slot)...)
		_ = w.Write(append(row, rates.demand("stagingItems", sent[startupAddress(s.slot)]), strconv.Itoa(s.count), num(s.cargo), strconv.Itoa(s.slot.capacity),
			rates.demand("stagingTotal", s.quantity()), rates.demand("stagingReserve", stock), num(wait), action))
	}
	w.Flush()
	out.WriteString("【启运备货.csv 结束】\n")
	if len(b.freight.transfers) == 0 {
		return
	}
	out.WriteString("\n本地中转按整塔配机，多货同塔只装一次。原版会在同货本供塔间选站。以下按参考中转塔供货，首批按每个改接末端各一架满载估算。整组数量只看一次，其他本需、兼用塔自身出带和等待补给期间的消耗另计。逐槽确认实收，机位不足以同时派出时分轮检查。\n\n【本地中转.csv】\n")
	_ = w.Write([]string{"中转星", "图序", "塔索引", "槽号", "经度", "纬度", "末端星", "末端图序", "末端塔索引", "末端槽号", "末端经度", "末端纬度", "物品编号", "物品", "中转本塔每分钟自用", "末端每分钟取料", "中转整塔实配架数", "末端整塔实配架数", "单架往返分钟", "末端首批至少件数", "本组末端数", "本组首批至少件数", "全由中转供货至少船数"})
	for _, d := range b.freight.transfers {
		row := append(freightAddress(d.hub), freightAddress(d.end)...)
		row = append(row, it(d.end)...)
		n := d.ends * d.cargo
		cargo := cold.receipts[startupAddress(d.hub)].cargo
		ships := ""
		if cargo > 0 {
			ships = num(math.Ceil(float64(n) / cargo))
		}
		_ = w.Write(append(row, rates.demand("relaySelf", d.supply.Rate), rates.demand("relayDemand", d.need.Rate), strconv.Itoa(d.supply.Drones), strconv.Itoa(d.need.Drones), num(d.need.RoundMinutes), strconv.Itoa(d.cargo), strconv.Itoa(d.ends), strconv.Itoa(n), ships))
	}
	w.Flush()
	out.WriteString("【本地中转.csv 结束】\n")
}
