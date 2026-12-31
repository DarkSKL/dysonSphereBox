package planet

// 文件职责：在分图重编号和写入站组后重新读取行星站及其可用供塔。
// 使用：首次采纳前与冻结施工说明前。边界：仅同一图内的真实出带有效，不借用原编号或其他星球的槽。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/factory/statistics/facts"
)

// receiverAt 职责：采用逐塔航线位置核验的角度范围；使用：重排编号后的实体对应；边界：不允许位置重复。
func receiverAt(a, b Position) bool {
	const tolerance = .002 * math.Pi / 180
	return math.Abs(math.Remainder(a.Longitude-b.Longitude, 2*math.Pi)) <= tolerance &&
		math.Abs(a.Latitude-b.Latitude) <= tolerance && a.Height == 0 && b.Height == 0
}

// VerifyReceivers 职责：比对成图的型号、库存、带口、供方和充电。使用：分图后及最终站组设置后分别调用。
// 边界：保持原始供需配对集合，任何漏塔、重塔、额外配对或电量偏差均返回错误，交由工地回退。
func (p *ProductionResult) VerifyReceivers(ctx context.Context, codes []string) error {
	if len(p.receivers) == 0 {
		return nil
	}
	device, err := facts.Load()
	if err != nil {
		return err
	}
	limit, ok := receiverModel(device)
	if !ok {
		return fmt.Errorf("缺少可核对的行星收货站原型")
	}
	seen := make([]bool, len(p.receivers))
	senders := map[int][]Object{}
	var joules int64
	for _, code := range codes {
		if err := ctx.Err(); err != nil {
			return err
		}
		doc, _, err := blueprint.ReadVerifiedEnvelope(code)
		if err != nil {
			return err
		}
		records := doc.Buildings
		var towers []blueprint.Building
		for _, b := range records {
			if b.ItemID == 2103 || b.ItemID == 2104 {
				towers = append(towers, b)
			}
		}
		if len(towers) == 0 {
			continue
		}
		doc.Buildings, doc.Reform = towers, nil
		objects, err := ProjectDocument(ctx, doc, p.Anchor, "行星站回放")
		if err != nil {
			return err
		}
		rows := map[int]*receiverProof{}
		for _, o := range objects {
			b := o.Building
			if len(b.Parameters) != 2048 {
				return fmt.Errorf("物流站 %d 参数不完整", b.Index)
			}
			if b.ItemID == 2104 {
				for j := 0; j < 5; j++ {
					if s := b.Parameters[6*j:]; s[0] > 0 && s[1] == 1 {
						senders[int(s[0])] = append(senders[int(s[0])], o)
					}
				}
				continue
			}
			var match *receiverProof
			for i := range p.receivers {
				r := &p.receivers[i]
				if !receiverAt(r.at, o.First) {
					continue
				}
				if seen[i] || match != nil {
					return fmt.Errorf("行星站 %d 的回放位置重复", b.Index)
				}
				seen[i], match = true, r
			}
			if match == nil || rows[int(b.Index)] != nil || b.ModelIndex != 49 || b.Parameters[320] != 200000 ||
				int(b.Parameters[3]) != match.capacity || receiverCapacity(*match, limit) != match.capacity {
				return fmt.Errorf("行星站 %d 型号、充电或接货仓位不一致", b.Index)
			}
			joules += int64(b.Parameters[320])
			rows[int(b.Index)] = match
		}
		if len(rows) == 0 {
			continue
		}
		links := receiverLinks(rows, func(visit func(blueprint.Building)) {
			for _, b := range records {
				visit(b)
			}
		})
		for _, b := range towers {
			if r := rows[int(b.Index)]; r != nil && receiverPorts(b, links[int(b.Index)], r.item, r.rated) != r.ports {
				return fmt.Errorf("行星站 %d 的制造出带或过滤已变化", b.Index)
			}
		}
	}
	if joules != p.Actual.PlanetaryChargeJoules {
		return fmt.Errorf("行星站预充总量未与实物对应")
	}
	for i, r := range p.receivers {
		sources := senders[r.item]
		if !seen[i] || len(sources) != len(r.feeds) {
			return fmt.Errorf("物品 %d 的收货站或供方数量不一致", r.item)
		}
		used := make([]bool, len(sources))
		for _, f := range r.feeds {
			found := false
			for k, s := range sources {
				if !receiverAt(s.First, f.at) {
					continue
				}
				b := s.Building
				n := stationSlot(&b, r.item)
				if used[k] || found || n < 0 || b.ModelIndex != 50 || b.Parameters[6*n+1] != 1 ||
					int(b.Parameters[6*n+3]) < r.cargo || b.Parameters[321] != -100000000 || b.Parameters[326] != 100 || b.Parameters[330] != 0 {
					return fmt.Errorf("物品 %d 的供塔位置、仓位或派机方式变化", r.item)
				}
				used[k], found = true, true
			}
			if !found {
				return fmt.Errorf("物品 %d 缺少原配机供塔", r.item)
			}
		}
	}
	return ctx.Err()
}
