package planet

// 文件职责：保护可由已有进料带直接接收的进口份额，避免空槽出口中继提前占用整座塔。
// 使用：已有远供按实配船后、第一次允许新开出口中继之前。
// 边界：只缩小出口选塔范围，不写货槽、带速或收货凭证，仍由原收货和逐塔配对流程全量核验。

import (
	"context"
	"math"

	"DysonSphereBox/helper/transport"
)

// spareInboundBelt 记录真实塔号和单槽可直接消纳的进口量，使用施工对象下标与船单对照。
type spareInboundBelt struct {
	tower int
	rate  float64
}

// reserveSpareInboundBelts 优先保留原远需口，仅为不足的部分保护有进料带的同货本需口。
// 逻辑流：核对真实进口和带速 => 扣除已被直发占用的塔 => 依收货顺序保留足量候补 => 禁止新增共塔发船。
// 边界：已有直发不撤回，交付和仓储只能用原专仓，供需同货也不挪用远供槽。
func (a *fleetDispatch) reserveSpareInboundBelts(ctx context.Context, input ProductionRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if input.Plan.MaterialQuote() || len(input.Plan.Inbound) == 0 || len(a.holds) == 0 {
		return nil
	}
	split := make(map[int]bool)
	for _, pair := range input.Options.SeparateExportPairs {
		if pair[1] < 0 && a.rates[pair[0]] > 0 {
			split[-pair[1]] = true
		}
	}
	if len(split) == 0 {
		return nil
	}
	capacity, err := transport.StationItemCapacity(2104)
	if err != nil {
		return err
	}
	imports := make(map[int]float64)
	for _, p := range input.Plan.Ports {
		if p.Kind == "import" && split[p.ItemID] {
			imports[p.ItemID] += p.RatePerMinute
		}
	}
	belts := make(map[fleetFeed]float64)
	for _, p := range a.req.localPorts {
		if p.Kind == "external-input" && split[p.ItemID] {
			belts[fleetFeed{int32(p.BuildingIndex), p.ItemID}] += p.RatePerMinute
		}
	}
	protected := make(map[int]bool)
	for _, c := range input.Plan.Inbound {
		q, item := c.RatePerMinute, c.ItemID
		if !split[item] || c.Batches <= 0 || !(q > 0) || math.IsInf(q, 0) ||
			!(math.Abs(imports[item]-q) <= fleetEpsilon*max(1, q)) ||
			transport.SlotBatches(capacity, c.Cargo) == 0 || a.req.pureReceiving(c) {
			continue
		}
		var open, spare []spareInboundBelt
		var dedicated float64
		for _, h := range a.holds {
			if err := ctx.Err(); err != nil {
				return err
			}
			// 已分到船的真实出口保持不动，不能将其同塔带口当作还能直收的余量。
			if h.used > fleetEpsilon {
				continue
			}
			b := &a.req.Objects[h.object].Building
			if b.ItemID != 2104 || b.ModelIndex != 50 || len(b.Parameters) != 2048 {
				continue
			}
			n := stationSlot(b, item)
			if n < 0 {
				continue
			}
			p := b.Parameters[6*n:]
			batches := transport.SlotBatches(min(capacity, int(p[3])), c.Cargo)
			if batches == 0 {
				continue
			}
			limit := q * min(1, float64(batches)/float64(c.Batches))
			// 混合进口的专仓不可拿来补生产。只有原先实装的专仓可扣除本身签收的份额。
			if assigned := a.req.directImports[fleetFeed{int32(h.object), item}]; assigned != 0 {
				if p[1] == 0 && p[2] == 2 && assigned > 0 && assigned <= limit+fleetEpsilon {
					dedicated += assigned
				}
				continue
			}
			rate := belts[fleetFeed{b.Index, item}]
			if p[1] != 2 || !(rate > 0) || math.IsInf(rate, 0) {
				continue
			}
			slot := spareInboundBelt{tower: h.object, rate: min(rate, limit)}
			switch p[2] {
			case 2:
				open = append(open, slot)
			case 0:
				spare = append(spare, slot)
			}
		}
		if !(math.Abs(dedicated-a.req.receivingImports[item]) <= 1e-8) {
			continue
		}
		// 和 reserveInbound 相同，先核已开直连槽，再按施工顺序启用备选。
		left := q - dedicated
		for _, side := range [][]spareInboundBelt{open, spare} {
			for _, slot := range side {
				if left <= fleetEpsilon {
					break
				}
				protected[slot.tower] = true
				left -= slot.rate
			}
		}
	}
	if err := ctx.Err(); err != nil || len(protected) == 0 {
		return err
	}
	if a.excluded == nil {
		a.excluded = make(map[fleetFeed]bool)
	}
	// 增广路也可能把别的既有货物移入空塔。整塔共用一个船池，所有发货种类都要避开。
	for tower := range protected {
		for _, out := range a.cargo {
			a.excluded[fleetFeed{int32(tower), out.ItemID}] = true
		}
	}
	return nil
}
