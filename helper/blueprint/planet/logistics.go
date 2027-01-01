package planet

// 文件职责：配置星际物流角色及核对端口能力；使用：已生成的实际塔路线和单星规划；边界：飞船及燃料由玩家实际配置。

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// localLogistics 职责：收集本地供需角色及不同实体间匹配的物品；使用：装配报告和旧塔相反角色查找；边界：不从远程库存推断。
func localLogistics(buildings []blueprint.Building) ([]int, map[int]uint8) {
	sources, sinks := map[int32]int32{}, map[int32]int32{}
	modes := map[int]uint8{}
	for _, b := range buildings {
		count := 0
		switch b.ItemID {
		case 2103:
			count = 4
		case 2104:
			count = 5
		case 2316:
			count = 1
		}
		if len(b.Parameters) < count*6 {
			continue
		}
		for slot := 0; slot < count; slot++ {
			item, role := b.Parameters[slot*6], b.Parameters[slot*6+1]
			if item <= 0 {
				continue
			}
			if role == 1 {
				sources[item] = b.Index
				modes[int(item)] |= 1
			} else if role == 2 {
				sinks[item] = b.Index
				modes[int(item)] |= 2
			}
		}
	}
	var items []int
	for item, source := range sources {
		if sink, found := sinks[item]; found && sink != source {
			items = append(items, int(item))
		}
	}
	slices.Sort(items)
	return items, modes
}

// configureRemoteGroup 职责：只为真实远程供需塔写入原版指定优先模式和 64 位专组；使用：整星最终编码；边界：不改纯本地塔。
func configureRemoteGroup(station *blueprint.Building, mask uint64) {
	if station.ItemID != 2104 || len(station.Parameters) != 2048 {
		return
	}
	for i := range 5 {
		base := i * 6
		if station.Parameters[base] != 0 && station.Parameters[base+2] != 0 {
			// 原版 BuildingParameters 按低字、高字恢复 remoteGroupMask，4 表示 Designated。
			station.Parameters[332] = int32(uint32(mask))
			station.Parameters[333] = int32(uint32(mask >> 32))
			station.Parameters[334] = 4
			return
		}
	}
}

// configureProductionPorts 职责：抵扣已有回执后分配制造塔的进出口并设置远程角色；使用：制造模块落位后；边界：矿机与电厂的本地总量不占制造边界，带速和新增库存仅分配一次。
func configureProductionPorts(plan industryplan.PlanetPlan, buildings []blueprint.Building, ports []build.BoundaryPort, prior ...industryplan.Port) ([]industryplan.Port, error) {
	return configureProductionFeeds(plan, buildings, ports, nil, prior...)
}

// configureProductionFeeds 在同一次边界扣账中把实际交给每个制造塔的出口速率回传给配船计算。
func configureProductionFeeds(plan industryplan.PlanetPlan, buildings []blueprint.Building, ports []build.BoundaryPort, feed func(int32, int, float64), prior ...industryplan.Port) ([]industryplan.Port, error) {
	return configureManufacturingTowers(plan, len(buildings), func(i int) *blueprint.Building {
		return &buildings[i]
	}, ports, feed, prior...)
}

// configureManufacturingTowers 职责：只索引当前制造边界实际引用的塔并重配远程角色。
// 使用：装配实体和独立建筑列表共用。边界：仍按原合同和带口次序抵扣，只对实际使用的无效端口报错。
func configureManufacturingTowers(plan industryplan.PlanetPlan, count int, at func(int) *blueprint.Building, ports []build.BoundaryPort, feed func(int32, int, float64), prior ...industryplan.Port) ([]industryplan.Port, error) {
	towers := make(map[int]*blueprint.Building, len(ports))
	for _, port := range ports {
		i := port.BuildingIndex
		if i < 0 || i >= count || towers[i] != nil {
			continue
		}
		b := at(i)
		if b.ItemID != 2104 || len(b.Parameters) != 2048 {
			continue
		}
		towers[i] = b
		for slot := 0; slot < 5; slot++ {
			base := slot * 6
			if b.Parameters[base+1] != 0 {
				b.Parameters[base+2] = 0
			}
		}
	}
	var actual []industryplan.Port
	left := make([]float64, len(ports))
	for i, port := range ports {
		left[i] = port.RatePerMinute
	}
	storageUsed := map[[2]int]float64{}
	for _, want := range plan.Ports {
		input := want.Kind == "import" || want.Kind == "external"
		output := want.Kind == "export" || want.Kind == "external-export" || want.Kind == "delivery" || want.Kind == "storage"
		if !input && !output {
			continue
		}
		covered, stored := 0.0, 0
		for _, old := range prior {
			if old.ItemID == want.ItemID && old.Kind == want.Kind && old.PeerPlanetID == want.PeerPlanetID {
				covered += old.RatePerMinute
				stored += old.StorageItems
			}
		}
		remaining := want.RatePerMinute - covered
		if remaining <= 1e-8 {
			continue
		}
		rate, capacity := 0.0, 0.0
		for i, port := range ports {
			if rate+1e-8 >= remaining {
				break
			}
			if port.ItemID != want.ItemID || (port.Kind == "external-input") != input || left[i] <= 0 {
				continue
			}
			target := port.BuildingIndex
			tower := towers[target]
			if tower == nil {
				return nil, &Error{PlanetID: plan.PlanetID, Item: want.ItemID, Code: "PLANET_PORT_ROUTE", Message: "已有制造端口未指向有效星际塔"}
			}
			slot := stationSlot(tower, want.ItemID)
			if slot < 0 {
				return nil, &Error{PlanetID: plan.PlanetID, Item: want.ItemID, Code: "PLANET_PORT_SLOT", Message: "制造端口在星际塔没有匹配物品槽"}
			}
			if want.Kind == "import" {
				tower.Parameters[slot*6+2] = 2
			}
			if want.Kind == "export" {
				tower.Parameters[slot*6+2] = 1
			}
			use := min(left[i], remaining-rate)
			if want.StorageItems > stored && use > 0 {
				key := [2]int{target, slot}
				available := float64(tower.Parameters[slot*6+3]) - storageUsed[key]
				added := storageCredit(want, use, available, float64(want.StorageItems-stored)-capacity)
				capacity += added
				storageUsed[key] += added
			}
			if feed != nil && want.Kind == "export" && use > 0 {
				feed(tower.Index, want.ItemID, use)
			}
			rate += use
			left[i] -= use
		}
		if rate > 0 {
			port := want
			port.RatePerMinute = covered + rate
			port.StorageItems = min(want.StorageItems, stored+int(math.Floor(capacity+1e-8)))
			actual = append(actual, port)
		}
	}
	return actual, nil
}

// stationSlot 职责：定位原版塔物品槽；使用：边界角色匹配；边界：物品不存在返回负数。
func stationSlot(tower *blueprint.Building, item int) int {
	for i := range 5 {
		if int(tower.Parameters[i*6]) == item {
			return i
		}
	}
	return -1
}

// stationObject 职责：创建标准星际塔记录；使用：独立物流或采矿转运；边界：单物品槽，燃料为补给请求。
func stationObject(index int32, p Position, item, local, remote int, fuel bool) Object {
	return stationObjectWithParams(index, p, item, local, remote, fuel, nil)
}

// stationObjectWithParams 只接受调用方独占的临时参数。复用前清空整张表，避免带入已淘汰布局的槽位或端口。
func stationObjectWithParams(index int32, p Position, item, local, remote int, fuel bool, params []int32) Object {
	if len(params) != 2048 {
		params = make([]int32, 2048)
	} else {
		clear(params)
	}
	capacity, _ := transport.StationItemCapacity(2104)
	params[0], params[1], params[2], params[3] = int32(item), int32(local), int32(remote), int32(capacity)
	if fuel && item != 1210 {
		params[6], params[8], params[9] = 1210, 2, 100
	}
	params[320], params[321], params[322] = 1000000, -100000000, 240000000
	params[323], params[324], params[325], params[326], params[327] = 1, 480000, 1, 10, 100
	params[330], params[331] = 1, 1
	return Object{First: p, Second: p, Item: item, Module: "星际转运", Building: blueprint.Building{
		Index: index, ItemID: 2104, ModelIndex: 50, InputObjIdx: -1, OutputObjIdx: -1, Parameters: params,
	}}
}

// nextObjectIndex 职责：取得新设施可用编号；使用：保留原生产模块引用；边界：所有新编号高于已有编号。
func nextObjectIndex(objects []Object) int32 {
	var index int32
	for i := range objects {
		index = max(index, objects[i].Building.Index+1)
	}
	return index
}

// extendOccupancy 职责：将已安放模块加入选址障碍；使用：后续设施的空间搜索；边界：新实体取水平包围，物流塔专用间距单独记录，已有存档范围保持原样。
func extendOccupancy(req Request, catalog *placement.Catalog) []Obstacle {
	size := len(req.Obstacles) + len(req.Objects)
	for i := range req.Objects {
		if req.Objects[i].First != req.Objects[i].Second {
			size++
		}
	}
	if size == 0 {
		return nil
	}
	// 制造等调用方随后还会把矿点接到尾部，保留容量但不提前改变可见的障碍范围。
	obstacles := append(make([]Obstacle, 0, size+len(req.minerals)), req.Obstacles...)
	visitObjectOccupancy(req.Objects, catalog, func(o Obstacle) { obstacles = append(obstacles, o) })
	return obstacles
}

// siteOccupancy 按存档、已落位实体、矿点的原顺序直接建索引，仅用于三类障碍合并选址的工序。
func (req *Request) siteOccupancy(catalog *placement.Catalog) obstacleIndex {
	index := newObstacleIndex(req.Obstacles)
	visitObjectOccupancy(req.Objects, catalog, index.add)
	for _, mineral := range req.minerals {
		index.add(mineral)
	}
	return index
}

// manufacturingObstacles 直接按存档、制造前缀、矿点的原顺序登记，避免复制整星端点。
// 前缀凭证只覆盖存档和已摆实体。矿点仍由专用判据逐项核验。
func manufacturingObstacles(req *Request, catalog *placement.Catalog, quote bool) obstacleIndex {
	index := newObstacleIndex(req.Obstacles)
	index.quote = quote
	index.manufacturingPrefix = validPlacementObstacles(req.Obstacles)
	index.addManufacturing(req.Objects, catalog)
	for _, mineral := range req.minerals {
		index.add(mineral)
	}
	return index
}

// addManufacturing 追加实体并逐端点维护前缀有效性。已有退件不能由后续有效实体覆盖。
func (idx *obstacleIndex) addManufacturing(objects []Object, catalog *placement.Catalog) {
	visitObjectOccupancy(objects, catalog, func(obstacle Obstacle) {
		idx.manufacturingPrefix = idx.manufacturingPrefix && validPlacementObstacle(obstacle)
		idx.add(obstacle)
	})
}

// visitObjectOccupancy 将首尾端点依次交给列表或索引，塔距与电力节点只登记首端。
func visitObjectOccupancy(objects []Object, catalog *placement.Catalog, add func(Obstacle)) {
	for i := range objects {
		o := &objects[i]
		radius := groundRadius(catalog, o.Building)
		station := int16(0)
		if placement.HasStationSpacing(o.Building.ItemID) {
			station = o.Building.ItemID
		}
		anchor := Obstacle{Position: o.First, Radius: radius, stationItem: station, plannedStation: station != 0}
		if placement.HasPowerNodeSpacing(o.Building.ItemID) {
			anchor.plannedPowerItem = o.Building.ItemID
		}
		add(anchor)
		if o.Second != o.First {
			add(Obstacle{Position: o.Second, Radius: radius})
		}
	}
}

// standaloneSite 找出常规独立塔候选，供可更换位置的辅助设施使用。
func (req *Request) standaloneSite(obstacles []Obstacle, catalog *placement.Catalog) (Position, bool) {
	return req.stationGridSite(context.Background(), obstacles, catalog, false)
}

// relaySite 记录供货端预计超出的机位数和按货量加权的航程。
type relaySite struct {
	position Position
	cost     float64
	overflow float64
}

// rankedRelaySites 优先让所有供货塔都能派出足够的无人机，再按总航程择近。
// 使用：同一轮配船中供货带口不变，连续补塔只计算一次。边界：实际多货共享机位仍在配船后复核。
func (a *fleetDispatch) rankedRelaySites(ctx context.Context, item int) []relaySite {
	if sites, ok := a.relaySites[item]; ok {
		return sites
	}
	peers := a.relaySources[item]
	if len(peers) == 0 {
		return nil
	}
	// 专用中继可能从任一供货塔取到整槽货。只按平均距离选址，会把远端满带塔推到机位上限之外。
	// 同一批货面对多个中继仅按最远一程记一次，已有其它货种的负载另计。
	reserved := make([]float64, len(peers))
	var pickup []droneDelivery
	if a.pickupFirst && a.droneCargo > 0 && a.droneSpeed > 0 {
		pickup = make([]droneDelivery, 0, len(peers))
	}
	for i, peer := range peers {
		tower := a.req.Objects[peer.tower].Building.Index
		for feed, load := range a.droneLoads {
			if feed.building == tower && feed.item != item {
				reserved[i] += load
			}
		}
	}
	latStep, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	var sites []relaySite
	for row := -225; row <= 225; row += 5 {
		if ctx.Err() != nil {
			return nil
		}
		lat := float64(float32(row) * float32(latStep))
		lonStep, _ := geometry.PasteLongitudeStep32(geometry.Radians(lat), geometry.Vanilla200)
		width := int(math.Round(2 * math.Pi / float64(lonStep)))
		for col := 0; col < width; col += 5 {
			p := Position{Latitude: lat, Longitude: float64(col) * float64(lonStep)}
			if pickup != nil {
				// 保留原进口后，新增中继要自行从各供货口取料。按最远端先占满的上界比价，
				// 不假定同货各中继按远程船时分摊矿机满带流量。
				load := dispatchLoadAt(a.req, p, -1, peers, a.rates[item], a.droneCargo, a.droneSpeed, pickup)
				if load < math.Inf(1) {
					sites = append(sites, relaySite{position: p, cost: load})
				}
				continue
			}
			var cost, overflow float64
			for i, peer := range peers {
				if peer.rate > 0 {
					flow := min(peer.rate, a.rates[item])
					arc := ilsDroneArc(p, a.req.Objects[peer.tower].First)
					cost += flow * arc
					if a.droneCargo > 0 && a.droneSpeed > 0 {
						required := reserved[i] + flow/a.droneCargo*droneTripMinutes(arc, a.droneSpeed)
						overflow = max(overflow, math.Ceil(required)+1-100)
					}
				}
			}
			if cost < math.Inf(1) {
				sites = append(sites, relaySite{p, cost, overflow})
			}
		}
	}
	// 等价候选保持原来的纬行、经列顺序，无需稳定排序反复搬动整张选址表。
	slices.SortFunc(sites, func(x, y relaySite) int {
		if order := cmp.Compare(x.overflow, y.overflow); order != 0 {
			return order
		}
		if order := cmp.Compare(x.cost, y.cost); order != 0 {
			return order
		}
		if order := cmp.Compare(x.position.Latitude, y.position.Latitude); order != 0 {
			return order
		}
		return cmp.Compare(x.position.Longitude, y.position.Longitude)
	})
	if a.relaySites == nil {
		a.relaySites = make(map[int][]relaySite)
	}
	a.relaySites[item] = sites
	return sites
}

// dedicatedRelaySite 职责：选择最近可建的专用中继。使用：同一轮配船只追加新塔，已冲突的位置无需重查。
// 边界：候选仅在本次配船内共享，每次仍按当前占地、塔距和地形实查，最终机位与电耗由成图复核。
func (a *fleetDispatch) dedicatedRelaySite(ctx context.Context, obstacles []Obstacle, catalog *placement.Catalog, item int) (Position, bool) {
	return a.indexedRelaySite(ctx, newObstacleIndex(obstacles), catalog, item)
}

// indexedRelaySite 保留本货物的航程排序。只读取本轮占用，命中后由补塔调用方登记。
func (a *fleetDispatch) indexedRelaySite(ctx context.Context, index obstacleIndex, catalog *placement.Catalog, item int) (Position, bool) {
	sites := a.rankedRelaySites(ctx, item)
	if len(sites) == 0 || ctx.Err() != nil {
		return Position{}, false
	}
	tower := Object{Building: blueprint.Building{ItemID: 2104, ModelIndex: 50}}
	radius := groundRadius(catalog, tower.Building)
	for i, site := range sites {
		if ctx.Err() != nil {
			return Position{}, false
		}
		p := site.position
		tower.First, tower.Second = p, p
		pt, err := world(p)
		if err == nil && !index.conflicts(pt, radius) && !index.stationConflict(pt, 2104) && !a.req.terrainConflict([]Object{tower}, catalog) {
			a.relaySites[item] = sites[i+1:]
			return p, true
		}
	}
	a.relaySites[item] = nil
	return Position{}, false
}

// stationGridSite 在指定交付时补查全部非极点整格；塔位仍须满足陆面、原有设施、矿点和塔间距要求。
func (req *Request) stationGridSite(ctx context.Context, obstacles []Obstacle, catalog *placement.Catalog, allRows bool) (Position, bool) {
	index := newObstacleIndex(obstacles)
	tower := Object{Building: blueprint.Building{ItemID: 2104, ModelIndex: 50}}
	towerRadius := groundRadius(catalog, tower.Building)
	latitudeStep, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	rows := []int{0, 25, -25, 65, -65, 100, -100, 150, -150, 190, -190}
	checkRow := func(row, stride int, skipRegular bool) (Position, bool) {
		latitude := float64(float32(row) * float32(latitudeStep))
		lonStep, _ := geometry.PasteLongitudeStep32(geometry.Radians(latitude), geometry.Vanilla200)
		width := int(math.Round(2 * math.Pi / float64(lonStep)))
		for col := 0; col < width; col += stride {
			if skipRegular && col%5 == 0 {
				continue
			}
			p := Position{Latitude: latitude, Longitude: float64(col) * float64(lonStep)}
			if stride == 1 && req.wet != nil {
				if water, known := req.wet(p); !known || water {
					continue
				}
			}
			tower.First, tower.Second = p, p
			pt, err := world(p)
			if err == nil && !index.conflicts(pt, towerRadius) && !index.stationConflict(pt, 2104) && !req.terrainConflict([]Object{tower}, catalog) {
				return p, true
			}
		}
		return Position{}, false
	}
	for _, row := range rows {
		if p, ok := checkRow(row, 5, false); ok {
			return p, true
		}
	}
	if allRows {
		for n := 0; n < 499 && ctx.Err() == nil; n++ {
			row := (n + 1) / 2
			if n%2 == 0 {
				row = -row
			}
			if p, ok := checkRow(row, 1, slices.Contains(rows, row)); ok {
				return p, true
			}
		}
	}
	return Position{}, false
}

// stationSites 职责：同轮专用中继与普通选址共享一个占位索引。使用：只追加独立星际塔的循环。
// 边界：成功即占位。移塔、删塔、回退和新一轮配船都必须重建，不得跨调用保留。
type stationSites struct {
	index obstacleIndex
	next  func(context.Context) (Position, bool)
}

// take 优先检查当前货物的中继位置，普通候选只向前搜索。已失败的格点不会因追加新塔变得可用。
func (s *stationSites) take(ctx context.Context, req *Request, catalog *placement.Catalog, relay *fleetDispatch, item int) (Position, bool) {
	if ctx.Err() != nil {
		return Position{}, false
	}
	if s.next == nil {
		s.index = req.siteOccupancy(catalog)
		s.next = req.stationGridSearchFrom(&s.index, catalog, true)
	}
	if relay != nil {
		if p, ok := relay.indexedRelaySite(ctx, s.index, catalog, item); ok {
			s.index.add(Obstacle{Position: p, Radius: groundRadius(catalog, blueprint.Building{ItemID: 2104, ModelIndex: 50}), stationItem: 2104, plannedStation: true})
			return p, true
		}
	}
	return s.next(ctx)
}

// stationGridSearch 为同一轮独立塔位创建私有索引和游标。返回的每个位点自动登记为新障碍。
func (req *Request) stationGridSearch(catalog *placement.Catalog, allRows bool) func(context.Context) (Position, bool) {
	index := req.siteOccupancy(catalog)
	return req.stationGridSearchFrom(&index, catalog, allRows)
}

// stationGridSearchFrom 在给定索引内连续选址，专用中继追加的障碍也必须在后续选址中生效。
func (req *Request) stationGridSearchFrom(index *obstacleIndex, catalog *placement.Catalog, allRows bool) func(context.Context) (Position, bool) {
	tower := Object{Building: blueprint.Building{ItemID: 2104, ModelIndex: 50}}
	towerRadius := groundRadius(catalog, tower.Building)
	latitudeStep, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	regular := []int{0, 25, -25, 65, -65, 100, -100, 150, -150, 190, -190}
	rows := len(regular)
	if allRows {
		rows += 499
	}
	row, col := 0, 0
	return func(ctx context.Context) (Position, bool) {
		for row < rows && ctx.Err() == nil {
			latitudeRow, stride, skipRegular := 0, 5, false
			if row < len(regular) {
				latitudeRow = regular[row]
			} else {
				n := row - len(regular)
				latitudeRow, stride = (n+1)/2, 1
				if n%2 == 0 {
					latitudeRow = -latitudeRow
				}
				skipRegular = slices.Contains(regular, latitudeRow)
			}
			latitude := float64(float32(latitudeRow) * float32(latitudeStep))
			lonStep, _ := geometry.PasteLongitudeStep32(geometry.Radians(latitude), geometry.Vanilla200)
			width := int(math.Round(2 * math.Pi / float64(lonStep)))
			for col < width {
				x := col
				col += stride
				if skipRegular && x%5 == 0 {
					continue
				}
				p := Position{Latitude: latitude, Longitude: float64(x) * float64(lonStep)}
				if stride == 1 && req.wet != nil {
					if water, known := req.wet(p); !known || water {
						continue
					}
				}
				tower.First, tower.Second = p, p
				pt, err := world(p)
				if err == nil && !index.conflicts(pt, towerRadius) && !index.stationConflict(pt, 2104) && !req.terrainConflict([]Object{tower}, catalog) {
					index.add(Obstacle{Position: p, Radius: towerRadius, stationItem: 2104, plannedStation: true})
					return p, true
				}
			}
			row, col = row+1, 0
		}
		return Position{}, false
	}
}

// receivingCopies 职责：给每种独立来源单独预留可达仓位；使用：本地余料、手供与进口分仓。
// 边界：直通交付至少保留一槽；只吸收按速率分仓时的浮点尾差，整船在途另行核算。
func receivingCopies(items float64, active bool, capacity int) int {
	if !active {
		return 0
	}
	return max(1, int(math.Ceil((items-1e-8)/float64(capacity))))
}

// appendReceiving 职责：分别配置本地溢出、玩家外供和星际进口可达的实际库容。使用：采矿和制造已登记实接量后。
// 边界：只分摊尚未结清的进口与外供，已在本地产线扣账的库存不能抵扣直通仓的份额。
// 逻辑流：1. 按来源和对端扣减已验流量 => 2. 核对剩余供需 => 3. 分来源建仓 => 4. 整单登记一次。
func appendReceiving(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual, catalog *placement.Catalog) error {
	if req.receivingImports == nil {
		req.receivingImports = make(map[int]float64)
	}
	var stations []blueprint.Building
	for _, object := range req.Objects {
		if object.Building.ItemID == 2103 || object.Building.ItemID == 2104 || object.Building.ItemID == 2316 {
			stations = append(stations, object.Building)
		}
	}
	_, localModes := localLogistics(stations)
	handled := map[int]bool{}
	var packed []warehouseReceipt
	slots, _ := transport.StationItemKindLimit(2104)
	usableSlots := slots
	if input.Options.Setting.RequestStationWarpers {
		usableSlots--
	}
	var nextSite func(context.Context) (Position, bool)
	for _, first := range input.Plan.Ports {
		if first.Kind != "import" && first.Kind != "external" || handled[first.ItemID] {
			continue
		}
		handled[first.ItemID] = true
		var incoming, demand []industryplan.Port
		var inboundRate, demandRate, directRate, manualRate float64
		var incomingStock, localStock float64
		warehouseOnly := input.Plan.PackStorage && usableSlots > 1 && first.ItemID != 1210 && localModes[first.ItemID] == 0
		for _, wanted := range input.Plan.Ports {
			if wanted.ItemID != first.ItemID {
				continue
			}
			if wanted.Kind != "import" && wanted.Kind != "storage" {
				warehouseOnly = false
			}
			left, storageLeft := wanted.RatePerMinute, wanted.StorageItems
			for _, existing := range actual.Ports {
				if existing.Kind == wanted.Kind && existing.ItemID == wanted.ItemID && existing.PeerPlanetID == wanted.PeerPlanetID {
					left -= existing.RatePerMinute
					storageLeft -= existing.StorageItems
				}
			}
			if left <= 1e-8 {
				continue
			}
			switch wanted.Kind {
			case "import", "external":
				inboundRate += left
				incoming = append(incoming, wanted)
				if wanted.Kind == "import" {
					directRate += left
				} else {
					manualRate += left
				}
			case "storage", "delivery":
				demandRate += left
				demand = append(demand, wanted)
				if wanted.StorageItems > 0 {
					// 本地实接量已经占用原库存。剩余速率分摊整段缓冲，只有本地溢出才另建本需仓。
					stock := float64(wanted.StorageItems) * (left / wanted.RatePerMinute)
					if localModes[wanted.ItemID]&1 != 0 {
						localStock += req.mixedStockOverflow(wanted.ItemID, max(0, float64(storageLeft)-stock))
					} else {
						// 旧直通仓已承接部分进口时，余下库容仍由同类来源承接，不能新增本地请求。
						stock = max(stock, float64(storageLeft))
					}
					incomingStock += stock
				}
			}
		}
		if len(demand) == 0 || !(inboundRate > 0) || math.Abs(inboundRate-demandRate) > 1e-8 {
			continue
		}
		capacity, _ := transport.StationItemCapacity(2104)
		manualCopies := receivingCopies(incomingStock*(manualRate/inboundRate), manualRate > 0, capacity)
		remoteCopies := receivingCopies(incomingStock*(directRate/inboundRate), directRate > 0, capacity)
		localCopies := receivingCopies(localStock, localStock > 1e-8, capacity)
		// 混合用途时，制造已消耗的进口不能再次分给独立交付槽。独立分支按其进口份额准备完整在途容量。
		var perDirect float64
		for _, cargo := range input.Plan.Inbound {
			if cargo.ItemID != first.ItemID || directRate <= 0 || directRate+1e-8 >= cargo.RatePerMinute {
				continue
			}
			perSlot := transport.SlotBatches(capacity, cargo.Cargo)
			if perSlot == 0 || cargo.Batches <= 0 {
				return &Error{PlanetID: req.PlanetID, Item: first.ItemID, Code: "PLANET_FLEET_ROUTE", Message: "独立交付仓不能预留整船进口"}
			}
			needed := max(1, int(math.Ceil(float64(cargo.Batches)*(directRate/cargo.RatePerMinute)/float64(perSlot))))
			remoteCopies = max(remoteCopies, needed)
			add := input.Options.ArrivalWarehouses[first.ItemID]
			if add < 0 || add > math.MaxInt-remoteCopies || input.Options.MiningStationLimit > 0 && remoteCopies+add > input.Options.MiningStationLimit {
				return &Error{PlanetID: req.PlanetID, Item: first.ItemID, Code: "PLANET_FLEET_SITE", Message: "追加直通仓超过可用塔位上限"}
			}
			remoteCopies += add
			perDirect = directRate / float64(remoteCopies)
			warehouseOnly = false
			break
		}
		if warehouseOnly && incomingStock > 0 && localCopies == 0 && manualCopies == 0 && remoteCopies > 0 {
			packed = append(packed, warehouseReceipt{item: first.ItemID, slots: remoteCopies, ports: append(incoming, demand...), imported: directRate})
			continue
		}
		copies := manualCopies + remoteCopies + localCopies
		for i := 0; i < copies; i++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			if nextSite == nil {
				nextSite = req.stationGridSearch(catalog, true)
			}
			p, ok := nextSite(ctx)
			if !ok {
				if err := ctx.Err(); err != nil {
					return err
				}
				cause := &Error{PlanetID: input.Plan.PlanetID, Item: first.ItemID, Code: "PLANET_PORT_SITE", Message: fmt.Sprintf("可施工纬度的整格中未找到同时满足陆面、占用与塔距的星际收货塔位置，还需 %d 座", copies-i)}
				if incomingStock > 0 || localStock > 0 {
					return &industryplan.StorageSiteError{ItemID: first.ItemID, MissingStations: copies - i, Err: cause}
				}
				return cause
			}
			local, remote := 0, 0
			if i >= manualCopies+remoteCopies {
				local = 2
			} else if i >= manualCopies {
				remote = 2
			}
			if remote == 2 && perDirect > 0 {
				if req.directImports == nil {
					req.directImports = map[fleetFeed]float64{}
				}
				req.directImports[fleetFeed{int32(len(req.Objects)), first.ItemID}] = perDirect
			}
			req.Objects = append(req.Objects, stationObject(nextObjectIndex(req.Objects), p, first.ItemID, local, remote, input.Options.Setting.RequestStationWarpers))
		}
		if directRate > 0 {
			req.receivingImports[first.ItemID] = directRate
		}
		for _, port := range append(incoming, demand...) {
			addActualPort(actual, port)
		}
	}
	if len(packed) > 0 {
		if nextSite == nil {
			nextSite = req.stationGridSearch(catalog, true)
		}
		if err := appendPackedReceiving(ctx, req, input, actual, nextSite, packed, slots, usableSlots); err != nil {
			return err
		}
		// 合并仓只有全部实装才登记。保留本次实际剩余量，不能从完整端口再次计入已使用的进口。
		for _, receipt := range packed {
			req.receivingImports[receipt.item] = receipt.imported
		}
	}
	// 进口塔已经落位；本地补仓仍只查常用纬线，单独建立游标并逐塔登记。
	firstStorage := len(req.Objects)
	var nextStorageSite func(context.Context) (Position, bool)
	for _, want := range input.Plan.Ports {
		if want.Kind != "storage" || want.StorageItems <= 0 {
			continue
		}
		for _, port := range actual.Ports {
			if port.Kind != "storage" || port.ItemID != want.ItemID || port.PeerPlanetID != want.PeerPlanetID ||
				port.RatePerMinute+1e-6 < want.RatePerMinute || port.StorageItems >= want.StorageItems {
				continue
			}
			capacity, _ := transport.StationItemCapacity(2104)
			for copies := 1 + (want.StorageItems-port.StorageItems-1)/capacity; copies > 0; copies-- {
				if err := ctx.Err(); err != nil {
					return err
				}
				if nextStorageSite == nil {
					nextStorageSite = req.stationGridSearch(catalog, false)
				}
				p, ok := nextStorageSite(ctx)
				if !ok {
					if err := ctx.Err(); err != nil {
						return err
					}
					cause := &Error{PlanetID: input.Plan.PlanetID, Item: want.ItemID, Code: "PLANET_STORAGE_SITE", Message: fmt.Sprintf("缺少本地仓储塔落点，还需 %d 座", copies)}
					return &industryplan.StorageSiteError{ItemID: want.ItemID, MissingStations: copies, Err: cause}
				}
				req.Objects = append(req.Objects, stationObject(nextObjectIndex(req.Objects), p, want.ItemID, 2, 0, input.Options.Setting.RequestStationWarpers))
			}
			addActualPort(actual, want)
			break
		}
	}
	if input.Options.NearbyFreight && len(req.Objects) > firstStorage {
		return preferNearbyStorage(ctx, req, input, actual, catalog, firstStorage)
	}
	return nil
}

// warehouseReceipt 职责：保存已核对的纯进口余料收支；使用：同星新仓分槽；边界：无生产、发货、供电或人工交付用途。
type warehouseReceipt struct {
	item     int                 // 独立物品及远程需求身份。
	slots    int                 // 该物品必须占用的不同塔数。
	ports    []industryplan.Port // 各对端进口和本星仓储的原始合同。
	imported float64             // 已扣除实接工序的本次直通进口量。
}

// appendPackedReceiving 职责：将纯进口余料分槽至实际独立塔；使用：自动单仓；
// 边界：同种货每塔一槽，单槽容量不变，翘曲器槽不覆盖，全部塔落位才登记原物流回执。
// 逻辑流：1. 记录各物品在轮转中的起点 => 2. 找到塔位后才填写该塔货槽 => 3. 无塔位时用已落位前缀计算缺槽。
func appendPackedReceiving(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual,
	nextSite func(context.Context) (Position, bool), receipts []warehouseReceipt, slots, usableSlots int) error {
	total, largest := 0, 0
	for _, receipt := range receipts {
		total += receipt.slots
		largest = max(largest, receipt.slots)
	}
	stackCount := transport.WarehouseTowerCount(total, largest, usableSlots)
	starts := make([]int, len(receipts))
	cursor := 0
	for j, receipt := range receipts {
		starts[j] = cursor
		cursor = (cursor + receipt.slots) % stackCount
	}
	capacity, _ := transport.StationItemCapacity(2104)
	items := make([]int, 0, usableSlots)
	for i := range stackCount {
		if err := ctx.Err(); err != nil {
			return err
		}
		p, ok := nextSite(ctx)
		if !ok {
			if err := ctx.Err(); err != nil {
				return err
			}
			// 缩量回执使用该物品的缺槽数。诊断另报整仓还缺的实际塔数，不将其误算到同一品种。
			item, most := 0, 0
			for j, receipt := range receipts {
				start := starts[j]
				end := start + receipt.slots
				// 区间若绕回塔首，只需把两段与已落位塔序号 [0,i) 的交集相加。
				placed := max(0, min(i, end)-start) + min(i, max(0, end-stackCount))
				if n := receipt.slots - placed; n > most {
					item, most = receipt.item, n
				}
			}
			cause := &Error{PlanetID: input.Plan.PlanetID, Item: item, Code: "PLANET_PORT_SITE",
				Message: fmt.Sprintf("集中收货仓缺少 %d 座可施工塔位，其中该物品缺 %d 个仓储槽", stackCount-i, most)}
			return &industryplan.StorageSiteError{ItemID: item, MissingStations: most, Err: cause}
		}
		items = items[:0]
		for j, receipt := range receipts {
			offset := i - starts[j]
			if offset < 0 {
				offset += stackCount
			}
			if offset < receipt.slots {
				items = append(items, receipt.item)
			}
		}
		storage := stationObject(nextObjectIndex(req.Objects), p, items[0], 0, 2, input.Options.Setting.RequestStationWarpers)
		params := storage.Building.Parameters
		offset := 1
		for slot := 1; slot < slots && offset < len(items); slot++ {
			base := slot * 6
			if params[base] == 0 {
				params[base], params[base+2], params[base+3] = int32(items[offset]), 2, int32(capacity)
				offset++
			}
		}
		req.Objects = append(req.Objects, storage)
	}
	for _, receipt := range receipts {
		for _, port := range receipt.ports {
			addActualPort(actual, port)
		}
	}
	return nil
}
