package planet

// 文件职责：将本地余料落实到带路源塔和专用本需塔。使用：收货前保留本地份额，逐次配船后复算。
// 边界：仅使用本次必需工区的带口和矿路。直通、手供、进料、中继及可选扩采均不提供本地空仓。

import (
	"context"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
)

// localStockOrder 只读保存同一制造、采集前缀的实接余量。重排飞船时重新读首发船数和实物货槽。
type localStockOrder struct {
	item          int
	rate, minutes float64
	export        float64
	sources       []stockSource
	first, end    int // appendReceiving 新建仓区的半开区间。
}

// stockSource 按实物塔合并多带，rate 为扣除已分配直发后的本地产出上限。
type stockSource struct {
	tower int
	rate  float64
}

// stockSlot 仅认同一建筑的唯一实物槽。空位、普通物流塔、混合角色或无全星射程均不得代替专仓。
func stockSlot(req *Request, tower, item int) []int32 {
	if tower < 0 || tower >= len(req.Objects) {
		return nil
	}
	b := &req.Objects[tower].Building
	if b.ItemID != 2104 || b.ModelIndex != 50 || len(b.Parameters) != 2048 || b.Parameters[321] != -100000000 {
		return nil
	}
	var slot []int32
	for n := range 5 {
		p := b.Parameters[6*n : 6*n+6]
		if int(p[0]) == item {
			if slot != nil || p[3] <= 0 {
				return nil
			}
			slot = p
		}
	}
	return slot
}

// localStockBeforeReceiving 读取本地实接部分。后续收货会把端口更新成全额，此后不能从整单反推本地份额。
// 边界：旧接口无运输科技、仅报价、手动外送或同货另有领取合同时沿用原核验，不推断手动取货塔。
func localStockBeforeReceiving(req *Request, input ProductionRequest, actual *industryplan.PlanetActual) []localStockOrder {
	opt := input.Options
	if opt.DroneCargo <= 0 || !(opt.DroneSpeed > 0) || math.IsInf(opt.DroneSpeed, 0) || input.Plan.MaterialQuote() {
		return nil
	}
	var orders []localStockOrder
	for _, want := range input.Plan.Ports {
		if want.Kind != "storage" || want.StorageItems <= 0 || !(want.RatePerMinute > 0) {
			continue
		}
		o := localStockOrder{item: want.ItemID, minutes: float64(want.StorageItems) / want.RatePerMinute, first: len(req.Objects)}
		if !(o.minutes > 0) || math.IsInf(o.minutes, 0) {
			continue
		}
		var contracts int
		var ambiguous bool
		for _, p := range input.Plan.Ports {
			if p.ItemID != o.item {
				continue
			}
			switch p.Kind {
			case "storage":
				contracts++
			case "export":
				o.export += p.RatePerMinute
			case "mining", "import", "external":
			default:
				ambiguous = true
			}
			ambiguous = ambiguous || p.Kind != "storage" && p.StorageItems != 0
		}
		// 老单星接口可能只提供出口，不附带实物配船参数。
		if contracts != 1 || ambiguous || o.export > 0 && !slices.ContainsFunc(input.Plan.OutboundFleet, func(c industryplan.FleetCargo) bool {
			return c.ItemID == o.item && c.VesselLoad > 0 && c.TripsPerShipSecond > 0
		}) {
			continue
		}
		for _, p := range actual.Ports {
			if p.Kind == "storage" && p.ItemID == o.item && p.PeerPlanetID == want.PeerPlanetID {
				o.rate = min(want.RatePerMinute, p.RatePerMinute)
			}
		}
		if !(o.rate > 1e-8) || math.IsInf(o.rate, 0) {
			continue
		}
		// 边界已按工序净流限速。仅在必需矿机内扣本次矿单，不将末台过采计入本地仓。
		feeds := make(map[int]float64)
		for _, p := range req.localPorts {
			if p.ItemID == o.item && p.Kind != "external-input" && p.Kind != warperFeed && p.Kind != warperDemand && p.RatePerMinute > 0 {
				feeds[p.BuildingIndex] += p.RatePerMinute
			}
		}
		var mineLeft float64
		var mines int
		for _, m := range input.Plan.Mines {
			if m.ItemID == o.item {
				mines++
				mineLeft += m.RatePerMinute
			}
		}
		// 同货不同矿单的最后一台可能各自过采，切分边界不可由汇总量反推。
		if mines > 1 {
			continue
		}
		for _, m := range req.mineCoverage {
			if m.ItemID == o.item && mineLeft > 0 {
				q := min(mineLeft, m.RatePerMinute)
				feeds[m.BuildingIndex+1] += q
				mineLeft -= q
			}
		}
		keys := make([]int, 0, len(feeds))
		for i := range feeds {
			keys = append(keys, i)
		}
		slices.Sort(keys)
		var sum float64
		for _, i := range keys {
			slot := stockSlot(req, i, o.item)
			if slot == nil || slot[1] != 1 || slot[2] == 2 {
				ambiguous = true
				break
			}
			sent := req.exportFeeds[fleetFeed{req.Objects[i].Building.Index, o.item}]
			q := feeds[i] - sent
			if !(q >= -1e-8) || math.IsInf(q, 0) {
				ambiguous = true
				break
			}
			if q > 0 {
				o.sources = append(o.sources, stockSource{i, q})
				sum += q
			}
		}
		if !ambiguous && sum+1e-8 >= o.rate && len(o.sources) > 0 {
			orders = append(orders, o)
		}
	}
	return orders
}

// stockOverflow 将整单余料在不同本供塔间优先就地留存。使用：收货分仓前计算可达库存。
// 边界：分塔只影响已登记的本地余量，不减少制造消耗、手供或直通份额，实际装船后还须扣首发。
func (o localStockOrder) stockOverflow(req *Request) float64 {
	left := o.rate * o.minutes
	for _, s := range o.sources {
		if p := stockSlot(req, s.tower, o.item); p != nil && p[1] == 1 && p[2] != 2 {
			left -= min(float64(p[3]), s.rate*o.minutes)
		}
	}
	return max(0, left)
}

// mixedStockOverflow 防止混合来源在中间回执向下取整后为不足一件的尾数多开一座仓。
// 边界：调用者必须已经扣除了独立进口和手供的份额，不能用作远程仓容量。
func (req *Request) mixedStockOverflow(item int, original float64) float64 {
	for _, o := range req.localStock {
		if o.item == item {
			return min(original, o.stockOverflow(req))
		}
	}
	return original
}

// appendReceivingWithStock 记录收货阶段建立的仓区。专仓在此之后可能被其它货种借用，配船后再核对同货角色。
func appendReceivingWithStock(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual, catalog *placement.Catalog) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	req.localStock = localStockBeforeReceiving(req, input, actual)
	// 只调整全本地且无出口的原始回执。先按实接塔就地留存，避免所有余料都记在前几条带路。
	for _, o := range req.localStock {
		if err := ctx.Err(); err != nil {
			return err
		}
		if o.export > 0 {
			continue
		}
		for _, want := range input.Plan.Ports {
			if want.ItemID != o.item || want.Kind != "storage" || want.RatePerMinute != o.rate {
				continue
			}
			credit := want.StorageItems - int(math.Ceil(max(0, o.stockOverflow(req)-1e-8)))
			for i, old := range actual.Ports {
				if old.ItemID == o.item && old.Kind == want.Kind && old.PeerPlanetID == want.PeerPlanetID {
					actual.Ports[i].StorageItems = max(old.StorageItems, credit)
				}
			}
		}
	}
	if err := appendReceiving(ctx, req, input, actual, catalog); err != nil {
		return err
	}
	for i := range req.localStock {
		req.localStock[i].end = len(req.Objects)
	}
	return nil
}

// stockOpening 由同货总发运量除以每分钟满船次数还原有效单船件数。按实装整塔船数留首发仓位。
// 使用：分航程后用实际船时与各组满船频率，避免把全星船数或单货船时当作本站首发船数。
func stockOpening(o localStockOrder, actual *industryplan.PlanetActual) (map[int]float64, error) {
	if o.export <= 0 {
		return nil, nil
	}
	var trips float64
	vessels := make(map[int]float64)
	for _, station := range actual.Fleet {
		for _, c := range station.Cargo {
			if c.ItemID != o.item {
				continue
			}
			if !(c.VesselLoad > 0 && c.TripsPerShipSecond > 0) || station.Vessels <= 0 {
				return nil, fmt.Errorf("物品 %d 的首船预留缺少逐塔满船频率", o.item)
			}
			trips += 60 * c.VesselLoad * c.TripsPerShipSecond
			vessels[int(station.BuildingIndex)] = float64(station.Vessels)
		}
	}
	if !(trips > 0) || math.IsInf(trips, 0) {
		return nil, fmt.Errorf("物品 %d 的首船预留缺少实际船队", o.item)
	}
	cargo := o.export / trips
	if !(cargo > 0) || math.IsInf(cargo, 0) {
		return nil, fmt.Errorf("物品 %d 的满船载量无效", o.item)
	}
	for i, n := range vessels {
		vessels[i] = math.Ceil(n*cargo - 1e-8)
	}
	return vessels, nil
}

// finishLocalStock 只为现有实物无法承接的余量补塔。使用：每次配船后、派机和供电核验前。
// 边界：新塔不开放远供远需，机位重排由原有 restore 撤回整个后缀。不会改动本地回执或全星货量。
func finishLocalStock(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, actual *industryplan.PlanetActual) error {
	if len(req.localStock) == 0 {
		return ctx.Err()
	}
	var stationCount int
	var sites stationSites
	for _, x := range req.Objects {
		if x.Building.ItemID == 2104 {
			stationCount++
		}
	}
	for _, o := range req.localStock {
		fail := func(text string) error {
			return &Error{PlanetID: req.PlanetID, Item: o.item, Code: "PLANET_PORT", Message: text}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		staged, err := stockOpening(o, actual)
		if err != nil {
			return fail(err.Error())
		}
		var stores []int
		for i := o.first; i < o.end; i++ {
			if slot := stockSlot(req, i, o.item); slot != nil && slot[1] == 2 && slot[2] == 0 {
				stores = append(stores, i)
			}
		}
		opt := input.Options
		var searcher *fleetDispatch
		for {
			need, err := stockUncovered(ctx, req, o, stores, staged, opt.DroneCargo, opt.DroneSpeed)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return fail(err.Error())
			}
			if need <= 1e-8 {
				break
			}
			if err := search.Checkpoint(ctx); err != nil {
				return err
			}
			missing := func() error {
				cause := &Error{PlanetID: req.PlanetID, Item: o.item, Code: "PLANET_STORAGE_SITE",
					Message: fmt.Sprintf("本地余料仍缺 %.6g 件/分钟的整架仓位，无法补建可达的本需塔", need)}
				return &industryplan.StorageSiteError{ItemID: o.item, MissingStations: 1, Err: cause}
			}
			if opt.MiningStationLimit > 0 && stationCount >= opt.MiningStationLimit {
				return missing()
			}
			if searcher == nil {
				peers := make([]localDroneEndpoint, 0, len(o.sources))
				for _, s := range o.sources {
					peers = append(peers, localDroneEndpoint{tower: s.tower, rate: s.rate})
				}
				searcher = &fleetDispatch{req: req, rates: map[int]float64{o.item: o.rate},
					droneCargo: float64(opt.DroneCargo), droneSpeed: opt.DroneSpeed,
					relaySources: map[int][]localDroneEndpoint{o.item: peers}}
			}
			pos, ok := sites.take(ctx, req, catalog, searcher, o.item)
			if err := ctx.Err(); err != nil {
				return err
			}
			if !ok {
				return missing()
			}
			station := stationObject(nextObjectIndex(req.Objects), pos, o.item, 2, 0, opt.Setting.RequestStationWarpers)
			if int(station.Building.Parameters[3]) < opt.DroneCargo {
				return fail("本需塔单槽不足一架运输机载量")
			}
			stores = append(stores, len(req.Objects))
			req.Objects = append(req.Objects, station)
			stationCount++
		}
	}
	return ctx.Err()
}
