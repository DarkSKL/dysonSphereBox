package industryworkspace

// 文件职责：在供料端按长期份额发运时，单独估算每个收货槽对应的启动缺口。
// 使用：只有整种燃料的进口与设备耗量相符时才给出逐槽分批方案。边界：不挪用其它站的库存或改变任何外供合同。

import (
	"fmt"
	"math"
	"strings"

	"DysonSphereBox/helper/industryplan"
)

// startupBuffer 对应一座塔的一个实物收货槽。每个独立发货槽另行攒船，同一对端重复行只算一次整船。
type startupBuffer struct {
	slot      *freightSlot
	rate, gap float64
	shownRate float64 // 仅在生成说明时使用的补偿合计，点火和收货核验沿用原流量。
	rateLoss  float64
}

// freightBuffers 按实物塔对的分摊流量计算开机缺口。上游从零时起按 q 持续分货，满 C 即发，去程 L 分钟。
// 到货量为 C*floor(q*max(0,t-L)/C)，因此缺口不超过 C+q*L。这个界限要求无排队且按份额轮转。
func (b *Bundle) freightBuffers() map[freightKey][]startupBuffer {
	if b.freight == nil {
		return nil
	}
	type address struct {
		planet int64
		sheet  int
		tower  int32
		slot   int
	}
	addr := func(s *freightSlot) address { return address{s.tower.id, s.tower.sheet, s.tower.index, s.number} }
	type pair struct {
		from, to address
		item     int
	}
	result := map[freightKey][]startupBuffer{}
	positions := map[address]int{}
	seen := map[pair]bool{}
	for _, row := range b.freight.rows {
		l := row.lane
		if l == nil || row.from == nil || row.to == nil || row.from.tower == nil || row.to.tower == nil {
			return nil
		}
		src, dst := addr(row.from), addr(row.to)
		rate := l.rate * row.share
		if src.planet != l.key.from || dst.planet != l.key.to || row.from.item != l.key.item || row.to.item != l.key.item ||
			!(rate > 0 && l.cargo > 0 && l.seconds > 0) || math.IsInf(rate+l.cargo+l.seconds, 0) {
			return nil
		}
		k := freightKey{dst.planet, l.key.item}
		index, ok := positions[dst]
		if !ok {
			index = len(result[k])
			positions[dst] = index
			result[k] = append(result[k], startupBuffer{slot: row.to})
		}
		slots := result[k]
		if index >= len(slots) || slots[index].slot.item != l.key.item || addr(slots[index].slot) != dst {
			return nil
		}
		s := &slots[index]
		s.rate += rate
		s.shownRate, s.rateLoss = addGuideRate(s.shownRate, s.rateLoss, rate)
		s.gap += rate * l.seconds / 60
		p := pair{src, dst, l.key.item}
		if !seen[p] {
			s.gap += l.cargo
			seen[p] = true
		}
	}
	return result
}

// writeBufferedStart 逐槽上取整并为每台设备另留一件点火。只在能减少整星等齐备料时列出，不叠加两套数量。
func writeBufferedStart(out *strings.Builder, slots []startupBuffer, material string, count int, rate, wait float64) {
	if len(slots) == 0 || count <= 0 || !(rate > 0 && wait > 0) {
		return
	}
	total := float64(count)
	var incoming float64
	for _, s := range slots {
		total += math.Ceil(s.gap)
		incoming += s.rate
	}
	if !freightEqual(rate, incoming) || math.IsInf(total, 0) || math.IsNaN(total) || total >= math.Ceil(rate*wait/float64(count))*float64(count) {
		return
	}
	fmt.Fprintf(out, "  分批启动可选方案，%s合计 %.0f 件，含每台设备先装 1 件。以下按实际收货槽分别放在下游进料端或临时缓冲中，不占用远需仓。\n", material, total)
	for _, s := range slots {
		t := s.slot.tower
		fmt.Fprintf(out, "    第 %d 张图 #%d 第 %d 槽，%s备 %.0f 件，接收 %s 件/分钟。\n", t.sheet, t.index, s.slot.number, material, math.Ceil(s.gap), industryplan.DemandText(s.shownRate))
	}
	out.WriteString("  另一种做法是按最慢一支等齐首轮备料，两套数量只选一套。\n")
}
