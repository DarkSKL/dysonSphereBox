package industryplan

// 文件职责：核对制造联产、燃料、跨星调拨、玩家提货与持续清运的同一份物料账。
// 使用：替代工艺通过整星验证后，以及最终发布前仍保有逐星施工回执时。
// 边界：按设计流量和已签收的真实端口复核，不能用仓容、飞船在途或额定满载代替永久消耗。

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// continuousSiteItem 职责：区分同货在不同星球的实际责任。使用：逐星限制提货和清运地点。
// 边界：跨星转运另核对双方和航线，不能当作最终需求。
type continuousSiteItem struct {
	planet int64
	item   int
}

// continuousFlow 职责：按件/分钟记录同星的连续供需。使用：合计分工和同货不同用途。
// 边界：actual 中超过目标的端口容量不计入可交付产品。
type continuousFlow struct {
	made, used, fresh, incoming, outgoing float64
	fuel, delivery, storage, removal      float64
}

// continuousEqual 职责：使用原规划的同物料误差界。使用：比较完整原始速率。边界：负数和非有限值一律失败。
func continuousEqual(a, b float64) bool {
	return finite(a) && finite(b) && a >= 0 && b >= 0 && math.Abs(a-b) <= quant.FlowTolerance(a, b)
}

// continuousStorageCovers 职责：复核按笔预留、按端口合并的余料仓。使用：终审按原始流量计算约定时长的件数。
// 边界：只容纳浮点累加尾差，上限为百万分之一件，实际回执与合同之间仍按整数足额核对。
func continuousStorageCovers(rate, minutes float64, items, sites int) bool {
	if minutes == 0 {
		minutes = defaultStorageMinutes
	}
	required := rate * minutes
	if items <= 0 || minutes < 0 || !finite(required) || required < 0 || required >= -float64(math.MinInt) {
		return false
	}
	// 先比较整数部分，避免把大于 2^53 的仓容转成浮点数时抹去一件的差额。
	whole, fraction := math.Modf(required)
	if int(whole) != items {
		return int(whole) < items
	}
	// 每星同货至多向同一仓口入库一次。合并至多做 N-1 次加法，逐笔与汇总各乘一次时长。
	ulp := math.Nextafter(required, math.Inf(1)) - required
	return fraction <= min(1e-6, (float64(sites)+1)*ulp)
}

// CheckContinuousDelivery 职责：核对同一批制造、动力与清运合同。使用：获选工地正式替换前或最终发布前。
// 边界：只覆盖本次施工和指定的外部条件。真实燃料利用率和玩家持续提货仍须运行验证。
// 逻辑流：1. 先分离玩家提货和自用目标 => 2. 按分星工序和已验端口重建收支 => 3. 逐航向核销中转 => 4. 复核全单清运和净交付。
func CheckContinuousDelivery(req Request, book Result) error {
	if !book.Verified || len(book.Planets) == 0 || !respectsExplicitStorage(req, book) {
		return fmt.Errorf("缺少已验工地或实际仓储位置与指定星球不符")
	}
	wanted := map[continuousSiteItem]float64{}
	main := book.AchievedTargets
	if len(main) == 0 {
		main = req.Quant.Targets
	}
	if len(req.TargetPlanetIDs) > 0 && len(req.TargetPlanetIDs) != len(main) {
		return fmt.Errorf("交付目标和指定星球行数不一致")
	}
	for i, t := range main {
		id := req.deliveryPlanet(i, t.ItemID)
		if id == 0 {
			id = book.CenterPlanetID
		}
		wanted[continuousSiteItem{id, t.ItemID}] += t.RatePerMinute
	}
	for _, t := range book.Plan.ByproductTargets {
		wanted[continuousSiteItem{book.CenterPlanetID, t.ItemID}] += t.RatePerMinute
	}
	removal := map[continuousSiteItem]float64{}
	supply := map[continuousSiteItem]float64{}
	for _, e := range book.External {
		key := continuousSiteItem{e.PlanetID, e.ItemID}
		switch e.Kind {
		case "surplus-removal":
			removal[key] += e.RatePerMinute
		case "input", "declared-input", "fuel-input", "collector-disabled", "mining-disabled":
			supply[key] += e.RatePerMinute
		case "resource-shortfall", "resource-data", "collector-placement":
			return fmt.Errorf("星球 %d 物品 %d 无已落实的持续来源", e.PlanetID, e.ItemID)
		}
	}
	type lane struct {
		from, to int64
		item     int
	}
	type journey struct{ rate, sent, received float64 }
	lanes := map[lane]journey{}
	for _, r := range book.Routes {
		if !finite(r.RatePerMinute) || r.RatePerMinute < 0 {
			return fmt.Errorf("物品 %d 航线用量无效", r.ItemID)
		}
		key := lane{r.FromPlanetID, r.ToPlanetID, r.ItemID}
		j := lanes[key]
		j.rate += r.RatePerMinute
		lanes[key] = j
	}
	totals := map[int]continuousFlow{}
	seen := map[int64]bool{}
	for _, site := range book.Planets {
		id := site.PlanetID
		actual, ok := book.Actuals[id]
		if !ok || seen[id] {
			return fmt.Errorf("星球 %d 缺少独立施工回执", id)
		}
		seen[id] = true
		if err := verifyPorts(site, actual); err != nil {
			return fmt.Errorf("星球 %d 物料端口复核失败：%w", id, err)
		}
		flows := map[int]continuousFlow{}
		for _, row := range site.Plan.Productions {
			for _, x := range row.Inputs {
				if !finite(x.RatePerMinute) || x.RatePerMinute < 0 {
					return fmt.Errorf("星球 %d 物品 %d 的消耗无效", id, x.ItemID)
				}
				f := flows[x.ItemID]
				f.used += x.RatePerMinute
				flows[x.ItemID] = f
			}
			for _, x := range row.Outputs {
				if !finite(x.RatePerMinute) || x.RatePerMinute < 0 {
					return fmt.Errorf("星球 %d 物品 %d 的产出无效", id, x.ItemID)
				}
				f := flows[x.ItemID]
				f.made += x.RatePerMinute
				flows[x.ItemID] = f
			}
		}
		ports := map[portKey]bool{}
		for _, p := range site.Ports {
			key := portKey{p.ItemID, p.Kind, p.PeerPlanetID}
			v := p.RatePerMinute
			if ports[key] || !finite(v) || v < 0 || p.StorageItems < 0 {
				return fmt.Errorf("星球 %d 物品 %d 端口无效或重复", id, p.ItemID)
			}
			ports[key] = true
			f := flows[p.ItemID]
			switch {
			case p.Kind == "import" || p.Kind == "external" && p.PeerPlanetID != 0:
				f.incoming += v
				key := lane{p.PeerPlanetID, id, p.ItemID}
				j := lanes[key]
				j.received += v
				lanes[key] = j
			case p.Kind == "export" || p.Kind == "external-export" && p.PeerPlanetID != 0:
				f.outgoing += v
				key := lane{id, p.PeerPlanetID, p.ItemID}
				j := lanes[key]
				j.sent += v
				lanes[key] = j
			case p.Kind == "mining" || p.Kind == "external":
				if p.Kind == "external" {
					source := continuousSiteItem{id, p.ItemID}
					if !continuousEqual(v, supply[source]) {
						return fmt.Errorf("星球 %d 物品 %d 外供未落实到实际入口", id, p.ItemID)
					}
					delete(supply, source)
				}
				f.fresh += v
			case p.Kind == "delivery":
				f.delivery += v
			case p.Kind == "power-fuel":
				f.fuel += v
			case p.Kind == "storage":
				if !enabled(req.EnableStorage, true) || !continuousStorageCovers(v, req.StorageMinutes, p.StorageItems, len(book.Planets)) {
					return fmt.Errorf("星球 %d 物品 %d 缺少约定时长的实际余料仓", id, p.ItemID)
				}
				f.storage += v
			case p.Kind == "external-export":
				if enabled(req.EnableStorage, true) {
					return fmt.Errorf("星球 %d 物品 %d 指定入库却改由外部清运", id, p.ItemID)
				}
				f.removal += v
			default:
				return fmt.Errorf("星球 %d 存在未识别的物料用途 %s", id, p.Kind)
			}
			flows[p.ItemID] = f
		}
		for _, item := range slices.Sorted(maps.Keys(flows)) {
			f := flows[item]
			key := continuousSiteItem{id, item}
			if !continuousEqual(f.delivery, wanted[key]) || !continuousEqual(f.removal, removal[key]) {
				return fmt.Errorf("星球 %d 物品 %d 的交付或清运责任不一致", id, item)
			}
			delete(wanted, key)
			delete(removal, key)
			if !continuousEqual(f.made+f.fresh+f.incoming, f.used+f.fuel+f.outgoing+f.delivery+f.storage+f.removal) {
				return fmt.Errorf("星球 %d 物品 %d 缺少连续来源或实际去向", id, item)
			}
			t := totals[item]
			t.delivery += f.delivery
			t.storage += f.storage
			t.removal += f.removal
			t.fuel += f.fuel
			totals[item] = t
		}
	}
	if len(wanted) > 0 || len(removal) > 0 || len(supply) > 0 {
		return fmt.Errorf("外供、提货或清运没有对应的实物端口")
	}
	for k, j := range lanes {
		if !continuousEqual(j.sent, j.rate) || !continuousEqual(j.received, j.rate) {
			return fmt.Errorf("物品 %d 从星球 %d 到 %d 的运输未能在两端核销", k.item, k.from, k.to)
		}
	}
	targets := map[int]float64{}
	for _, t := range book.Plan.Targets {
		targets[t.ItemID] += t.RatePerMinute
	}
	needs, left := continuityRates(book.EnergyNeeds), continuityRates(book.Plan.Leftovers)
	for _, list := range []map[int]float64{targets, needs, left} {
		for item := range list {
			if _, ok := totals[item]; !ok {
				totals[item] = continuousFlow{}
			}
		}
	}
	for _, item := range slices.Sorted(maps.Keys(totals)) {
		t := totals[item]
		// 燃料外供、旧版直接采煤和电池循环在本星收支内核销，不能重复扣量化中的自用目标。
		if !continuousEqual(t.delivery+needs[item], targets[item]) || !finite(t.fuel) || needs[item] > t.fuel+quant.FlowTolerance(t.fuel, needs[item]) {
			return fmt.Errorf("物品 %d 的能源自用量与玩家净提货未能分别结清", item)
		}
		if !continuousEqual(t.storage+t.removal, left[item]) {
			return fmt.Errorf("物品 %d 的持续余料没有足额清运出口", item)
		}
	}
	return nil
}
