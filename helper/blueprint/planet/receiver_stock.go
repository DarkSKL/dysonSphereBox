package planet

// 文件职责：为紧凑工地的纯本需制造塔核对原带路、供方满载配送和整架库存。
// 使用：整星初图通过后只读原始派机和制造回执。边界：不改变物流分工、交付、库期、矿路、供电或飞船合同。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// receiverFeed 职责：记录供方已证实的本地供货槽；使用：按最远往返和最慢攒货估算；边界：远程供货不算第二个本地发货口。
type receiverFeed struct {
	at     Position // 供塔的实际地表位置。
	rate   float64  // 供方这项货物的每分钟份额。
	drones int      // 已由整塔多物品共同核过的配机数。
}

// receiverProof 职责：绑定纯本需塔与实接带口；使用：分图重编号后按位置核对；边界：仅在本次整案有效。
type receiverProof struct {
	at                    Position       // 只接受同一工地同一位置的实塔。
	item, cargo, capacity int            // 物品、单机件数和整槽件数。
	speed, rate, rated    float64        // 无人机速度、实需和制造瞬时额定量。
	ports                 uint16         // 发往制造行的十二个端口。
	feeds                 []receiverFeed // 所有实际供方均须负责派机。
}

// receiverCapacity 职责：按原图已核实的稳态供货份额计算单槽需要的完整批量。
// 使用：最长往返加满一架的最长攒货时间作为一次补货周期，另为每个供方留一架在途尾数及一架发单空位。
// 边界：流量为件/分钟，时间为游戏分钟；仅适用于满载、供方派机、已按合同供货，不能覆盖人为断供。
func receiverCapacity(r receiverProof, limit int) int {
	if r.cargo < 1 || r.cargo > limit || len(r.feeds) == 0 || !(r.rate > 0 && r.rated >= r.rate && r.speed > 0) ||
		math.IsInf(r.rated+r.speed, 0) {
		return 0
	}
	batch := float64(r.cargo)
	var cycle float64
	for _, f := range r.feeds {
		if !(f.rate > 0) || math.IsInf(f.rate, 0) || f.drones < 1 || f.drones > 100 {
			return 0
		}
		arc := ilsDroneArc(r.at, f.at)
		if !(arc > 0) || math.IsInf(arc, 0) {
			return 0
		}
		// 向上保留一个航程刻度，避免分图重投影的坐标尾差造成低估。
		round := droneTripMinutes(arc, r.speed) + 2.0/3600
		cycle = max(cycle, round+batch/min(r.rate, f.rate))
	}
	batches := math.Ceil(r.rated*cycle/batch) + float64(len(r.feeds)) + 1
	if !(batches >= 1 && batches <= float64(limit/r.cargo)) {
		return 0
	}
	// 只增加到整百件，不将各来源的不足一架仓位拼接计数。
	n := (int(batches)*r.cargo + 99) / 100 * 100
	if n > limit {
		return 0
	}
	return n
}

// receiverPorts 职责：在最终实体邻接表中核对单品制造塔。使用：整图和施工分图共用。
// 边界：单槽必须在首位，带流只能从塔到产线，拒绝隐含的回流、重复使用或没有实带的出带口。
func receiverPorts(b blueprint.Building, links []blueprint.Building, item int, rated float64) uint16 {
	p := b.Parameters
	if len(p) != 2048 || item <= 0 || item == fleetWarperItem || int(p[0]) != item || p[1] != 2 || p[2] != 0 || p[3] <= 0 ||
		p[321] != -100000000 || p[326] != 10 || p[330] != 0 || p[331] != 0 || p[332] != 0 || p[333] != 0 || p[334] != 0 ||
		b.InputObjIdx >= 0 || b.OutputObjIdx >= 0 || b.RecipeID > 0 {
		return 0
	}
	for _, v := range p[4:30] {
		if v != 0 {
			return 0
		}
	}
	var mask uint16
	var capacity float64
	for _, edge := range links {
		i := int(edge.InputFromSlot)
		if edge.InputObjIdx != b.Index || edge.OutputObjIdx == b.Index || i < 0 || i >= 12 || mask&(1<<i) != 0 ||
			len(edge.Parameters) == 0 || int(edge.Parameters[0]) != item || p[192+4*i] != 1 || p[193+4*i] != 1 {
			return 0
		}
		rate, err := transport.BeltCapacityPerMinute(int(edge.ItemID) - 2000)
		if err != nil {
			return 0
		}
		capacity += rate
		mask |= 1 << i
	}
	for i := 0; i < 12; i++ {
		if mask&(1<<i) == 0 && (p[192+4*i] != 0 || p[193+4*i] != 0) {
			return 0
		}
	}
	if !(rated > 0 && capacity >= rated) {
		return 0
	}
	return mask
}

// receiverRows 职责：汇总同一实塔的制造接带量；使用：输入来自已验模板边界；边界：排除特殊合同和任何非制造端口。
func receiverRows(req *Request, input ProductionRequest, actual *industryplan.PlanetActual) map[int]*receiverProof {
	exclude := map[int]bool{fleetWarperItem: true}
	for _, p := range input.Plan.Ports {
		switch p.Kind {
		case "import", "export", "mining":
		default:
			exclude[p.ItemID] = true
		}
		if p.StorageItems != 0 {
			exclude[p.ItemID] = true
		}
	}
	for _, p := range actual.Power.Sources {
		exclude[p.FuelItemID] = true
	}
	exclude[actual.Power.FuelItemID] = true
	blocked := map[int]bool{}
	// 中转枢纽必须保留星际站。只有唯一供塔已足额收货、末端不派机的独立料路才可换站。
	transfers := map[int]bool{}
	ends := map[int]IntakeEnd{}
	endItems := map[int]int{}
	for _, t := range req.intakeTransfers {
		if transfers[t.ItemID] || !receiverRelay(req, input, actual, t) {
			exclude[t.ItemID] = true
		}
		transfers[t.ItemID] = true
		blocked[t.Hub.tower] = true
		for _, d := range t.Ends {
			if _, used := ends[d.tower]; used || d.Drones != 0 {
				blocked[d.tower] = true
			}
			ends[d.tower] = d
			endItems[d.tower] = t.ItemID
		}
	}
	for _, f := range actual.Fleet {
		blocked[int(f.BuildingIndex)] = true
	}
	for _, s := range actual.InboundSinks {
		blocked[int(s.BuildingIndex)] = true
	}
	for _, m := range req.mineCoverage {
		blocked[m.BuildingIndex+1] = true
	}
	if actual.WarperFeed != nil {
		blocked[int(actual.WarperFeed.BuildingIndex)] = true
	}
	rows := map[int]*receiverProof{}
	for _, p := range req.manufacturingReceivers {
		i := p.BuildingIndex
		if blocked[i] {
			continue
		}
		if i < 0 || i >= len(req.Objects) || p.Kind != "external-input" || p.EdgeID == "" || exclude[p.ItemID] ||
			!(p.RatePerMinute > 0 && p.RatedPerMinute >= 0) || math.IsInf(p.RatePerMinute+p.RatedPerMinute, 0) ||
			req.receiverDispatch[i] != 0 || req.droneChargingMW[i] != 0 {
			blocked[i] = true
			delete(rows, i)
			continue
		}
		r := rows[i]
		if r == nil {
			r = &receiverProof{at: req.Objects[i].First, item: p.ItemID, cargo: input.Options.DroneCargo, speed: input.Options.DroneSpeed}
			rows[i] = r
		}
		if p.ItemID != r.item {
			blocked[i] = true
			delete(rows, i)
			continue
		}
		r.rate += p.RatePerMinute
		r.rated += max(p.RatePerMinute, p.RatedPerMinute)
	}
	for i, r := range rows {
		d, end := ends[i]
		if transfers[r.item] != end || end && (endItems[i] != r.item || !sailingEqual(d.Rate, r.rate)) {
			delete(rows, i)
		}
	}
	return rows
}

// receiverLinks 职责：收集指向候选塔和从塔起出的全部连接；使用：每幅图仅扫描一次；边界：不把边界流量当作带子数量。
func receiverLinks(rows map[int]*receiverProof, visit func(func(blueprint.Building))) map[int][]blueprint.Building {
	links := map[int][]blueprint.Building{}
	visit(func(b blueprint.Building) {
		if i := int(b.InputObjIdx); rows[i] != nil {
			links[i] = append(links[i], b)
		}
		if i := int(b.OutputObjIdx); rows[i] != nil {
			links[i] = append(links[i], b)
		}
	})
	return links
}

// confirmReceiver 职责：逐塔核对供方、机位、航程与货流；使用：原始星际塔整星派机已验收。
// 边界：所有可配对的正流量供方均须实际装机，不能靠分摊其他货物或假定最近塔必定派机。
func confirmReceiver(ctx context.Context, req *Request, i int, r *receiverProof, g *localCargoSlots, links []blueprint.Building, limit int) bool {
	b := req.Objects[i].Building
	if int(b.Index) != i || b.ItemID != 2104 || b.ModelIndex != 50 || r.at.Height != 0 ||
		g == nil || g.unknown || g.transferRate() < r.rate || len(g.sources) == 0 {
		return false
	}
	for _, t := range req.intakeTransfers {
		if t.ItemID == r.item && (len(g.sources) != 1 || g.sources[0].tower != t.Hub.tower) {
			return false
		}
	}
	r.ports = receiverPorts(b, links, r.item, r.rated)
	if r.ports == 0 || b.Parameters[320] < 200000 {
		return false
	}
	found := false
	for _, d := range g.sinks {
		if d.tower == i {
			if found || d.required != r.rate || d.rate != r.rate {
				return false
			}
			found = true
		}
	}
	if !found {
		return false
	}
	for _, s := range g.sources {
		if ctx.Err() != nil || s.tower == i || !(s.rate > 0 && req.droneChargingMW[s.tower] > 0) {
			return false
		}
		o := req.Objects[s.tower]
		p := o.Building.Parameters
		if o.Building.ItemID != 2104 || o.Building.ModelIndex != 50 || o.First.Height != 0 || len(p) != 2048 ||
			p[321] != -100000000 || p[326] != 100 || p[330] != 0 {
			return false
		}
		slot := stationSlot(&o.Building, r.item)
		if slot < 0 || p[slot*6+1] != 1 || int(p[slot*6+3]) < r.cargo {
			return false
		}
		r.feeds = append(r.feeds, receiverFeed{o.First, s.rate, req.receiverDispatch[s.tower]})
	}
	r.capacity = receiverCapacity(*r, limit)
	return r.capacity > 0 && r.capacity <= int(b.Parameters[3])
}
