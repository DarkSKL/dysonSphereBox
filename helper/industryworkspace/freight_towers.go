package industryworkspace

// 文件职责：从实际施工分图提取星际塔及货槽。使用：归档前将整星配船、带口消纳和补给凭证绑定回分图。
// 边界：拆图会重编建筑索引，按实体位置唯一匹配。只保留必要参数，避免在任务中长期持有已解码的蓝图。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// freightManifest 职责：保存本次施工的逐塔证明。使用：两种导出共享同一份分流结果。边界：不参与候选复用。
type freightManifest struct {
	localEnds map[int64][]freightTower // 只在本地中转末端按分图定位，不能参与星际货运。
	transfers []intakeDelivery
	groups    map[*freightTower]uint64 // 按完整实物槽核验后写进蓝图的站组；未列入的仍按原图。
	towers    map[int64][]*freightTower
	rows      []freightRow
	feeds     map[int64]*freightSlot // 实装翘曲器本供接带点。
	conflicts []string               // 需要玩家撤掉的旧天体航线。
}

// freightTower 职责：定位分图中的原版星际塔。使用：供需匹配与玩家施工。边界：index 为分图内零基索引，并非游戏分配的物流站编号。
type freightTower struct {
	id                                      int64
	sheet                                   int
	index                                   int32
	charge                                  int32 // 原版参数 320，用于拆图后核对每帧补能。
	range100                                int32 // 原版参数 322，以百米为单位。
	lon, lat                                float64
	droneMinimum, droneAuto                 int32
	ships                                   int
	group                                   uint64
	launch, warp, mandatory, auto, priority int32
	ports                                   int // 尚可接入外供带的口数。
	slots                                   [5]freightSlot
	warpers                                 float64 // 此塔是否需要补给及用量，仅取各货种分摊之和。
}

// freightSlot 职责：区分实物方向、库存、配船与消费上限。使用：每个货槽有且仅有一份共享账。边界：无直接带路时由整星物流验收负责周转。
type freightSlot struct {
	sailings                              map[int64]float64       // 分航程后该发货槽对各目的星合同的份额，空白时由通用分流计算。
	power                                 industryplan.FleetCargo // 逐货种发船、占船和补能上限的原合同。
	quota                                 float64                 // 混合用途独立仓的原始份额，同一货物的独立仓可合计承接。
	direct                                bool                    // 指定的独立交付份额，不能当作生产中继重分配。
	reserve                               int                     // 已复核的额外到货入口。按原装入顺序分配集中发运时的尾部船次。
	relay                                 bool                    // 由施工凭证指定的中继，不根据塔模式推断带口用途。
	tower                                 *freightTower
	number, item, local, remote, capacity int
	load, warpers                         float64
	limit                                 float64 // 直接接带消纳或本供中转的速率上限。
	storageSeconds                        float64 // 无出带的余料仓在整船去程以外还要保留的时间。
	batches                               int     // 可容纳的整船数。
}

// readFreightTowers 职责：按同一原点投影施工张的星际塔。使用：标题和光标调整时，二者均不改变区域内偏移。
// 边界：仅投影塔，地基、带路和局部编号保持原样。
func readFreightTowers(ctx context.Context, site *PlanetSheet, sheet int, doc blueprint.Document) ([]*freightTower, error) {
	var towers []blueprint.Building
	for _, b := range doc.Buildings {
		if b.ItemID == 2104 {
			if len(b.Parameters) != 2048 {
				return nil, fmt.Errorf("星球 %d 第 %d 张图的星际塔 #%d 参数不完整", site.ID, sheet, b.Index)
			}
			towers = append(towers, b)
		}
	}
	if len(towers) == 0 {
		return nil, nil
	}
	doc.Buildings, doc.Reform = towers, nil
	anchor := planet.Position{Longitude: site.Longitude * math.Pi / 180, Latitude: site.Latitude * math.Pi / 180}
	objects, err := planet.ProjectDocument(ctx, doc, anchor, "逐塔航线")
	if err != nil {
		return nil, fmt.Errorf("星球 %d 第 %d 张图的星际塔投影失败：%w", site.ID, sheet, err)
	}
	rows := make([]*freightTower, 0, len(objects))
	for _, obj := range objects {
		p := obj.Building.Parameters
		t := &freightTower{id: site.ID, sheet: sheet, index: obj.Building.Index,
			lon: math.Remainder(obj.First.Longitude*180/math.Pi, 360), lat: obj.First.Latitude * 180 / math.Pi,
			group: uint64(uint32(p[332])) | uint64(uint32(p[333]))<<32, priority: p[334],
			droneMinimum: p[326], droneAuto: p[330], range100: p[322], launch: p[327], warp: p[324], mandatory: p[325], auto: p[331], charge: p[320]}
		for i := range 12 {
			if p[192+i*4] == 0 {
				t.ports++
			}
		}
		for i := range t.slots {
			s := p[i*6:]
			t.slots[i] = freightSlot{tower: t, number: i + 1, item: int(s[0]), local: int(s[1]), remote: int(s[2]), capacity: int(s[3]), limit: math.Inf(1)}
		}
		rows = append(rows, t)
	}
	return rows, nil
}

// slot 职责：按货物定位实体槽。使用：出站、收货及曲速补给。边界：拒绝同塔同货多槽歧义。
func (t *freightTower) slot(item int) *freightSlot {
	var result *freightSlot
	for i := range t.slots {
		if t.slots[i].item == item {
			if result != nil {
				return nil
			}
			result = &t.slots[i]
		}
	}
	return result
}

// atIntake 职责：统一星际塔及本地收货站的坐标比较。使用：仅按分图投影复位，跨接缝比较经度。
func (t *freightTower) atIntake(lon, lat float64) bool {
	return math.Abs(math.Remainder(t.lon-lon, 360)) <= .002 && math.Abs(t.lat-lat) <= .002
}

// locate 职责：将整星上报的经纬度映射回施工张。使用：重编索引后的船队和进料口对账。
// 边界：经度环绕，允许单精度投影误差，容差远小于塔间距。
func (m *freightManifest) locate(id int64, lon, lat float64) (*freightTower, error) {
	var found *freightTower
	for _, t := range m.towers[id] {
		if t.atIntake(lon, lat) {
			if found != nil {
				return nil, fmt.Errorf("星球 %d 的物流塔坐标重复", id)
			}
			found = t
		}
	}
	if found == nil {
		return nil, fmt.Errorf("星球 %d 的施工图缺少经度 %.5f°、纬度 %.5f°的物流塔", id, lon, lat)
	}
	return found, nil
}

// bindFleet 职责：核实真实派船塔、逐货物船时和曲速开关。使用：绑定施工张与最终配船表。
// 边界：手动指定站对仍须通过实体校验，同塔多槽共用船数，不向上重复取整。
func (m *freightManifest) bindFleet(site industryplan.PlanetPlan, actual industryplan.PlanetActual) error {
	id := site.PlanetID
	ships := 0
	for _, station := range actual.Fleet {
		t, err := m.locate(id, station.Longitude, station.Latitude)
		if err != nil {
			return err
		}
		if t.ships != 0 || station.Vessels < 1 || station.Vessels > min(10, site.VesselsPerStation) || t.auto != 0 || t.launch != 100 {
			return fmt.Errorf("星球 %d 的发货塔 #%d 配船或满载参数不符", id, station.BuildingIndex)
		}
		if len(site.OrbitRoutes) > 0 {
			var legs []planet.FleetWarpLeg
			for _, c := range station.Cargo {
				shares := actual.SailingShares[station.BuildingIndex][c.ItemID]
				before := len(legs)
				for _, r := range site.OrbitRoutes {
					if r.ItemID != c.ItemID || len(shares) > 0 && !(shares[r.ToPlanetID] > 0) {
						continue
					}
					if r.FromPlanetID != id || r.OrbitMaxMeters >= float64(t.range100)*100 {
						return fmt.Errorf("星球 %d 的发货塔 #%d 航程超过实际射程", id, station.BuildingIndex)
					}
					legs = append(legs, planet.FleetWarpLeg{MinDispatchMeters: r.OrbitMinMeters, MaxDispatchMeters: r.OrbitMaxMeters, UsesWarp: r.WarperRatePerMinute > 0})
				}
				if len(legs) == before {
					return fmt.Errorf("星球 %d 的发货塔 #%d 未取得实际出货航向", id, station.BuildingIndex)
				}
			}
			threshold, mandatory, ok := planet.StableWarpSetting(site, legs)
			if !ok || threshold != t.warp || mandatory != t.mandatory {
				return fmt.Errorf("星球 %d 的发货塔 #%d 实际曲速门槛与逐航向报价不符", id, station.BuildingIndex)
			}
		} else if site.WarpDisabled && (t.warp != math.MaxInt32 || t.mandatory != -1) ||
			!site.WarpDisabled && (t.warp != int32(math.Round(site.WarpDistance)) || t.mandatory != 1) {
			return fmt.Errorf("星球 %d 的发货塔 #%d 曲速设置与航程报价不符", id, station.BuildingIndex)
		}
		t.ships = station.Vessels
		ships += t.ships
		var load float64
		for _, c := range station.Cargo {
			s := t.slot(c.ItemID)
			if s == nil || s.remote != 1 || s.load != 0 || !(c.VesselLoad > 0) {
				return fmt.Errorf("星球 %d 的发货塔 #%d 缺少物品 %d 的独立远供槽或船时", id, station.BuildingIndex, c.ItemID)
			}
			s.load, s.warpers = c.VesselLoad, c.WarperRatePerMinute
			s.power = c
			s.sailings = actual.SailingShares[station.BuildingIndex][c.ItemID]
			if c.DirectRatePerMinute != 0 && (!(c.DirectRatePerMinute > 0) || s.local == 2 || len(s.sailings) == 0) {
				return fmt.Errorf("星球 %d 塔 #%d 的直供出带合同缺少对应的远供实槽或航向", id, station.BuildingIndex)
			}
			load += s.load
			t.warpers += s.warpers
		}
		if load <= 0 || load > float64(t.ships)+1e-9 {
			return fmt.Errorf("星球 %d 的发货塔 #%d 需 %g 艘船时，实配 %d 艘", id, station.BuildingIndex, load, t.ships)
		}
	}
	if ships != site.VesselCount {
		return fmt.Errorf("星球 %d 的逐塔配船合计 %d 艘，与合同 %d 艘不符", id, ships, site.VesselCount)
	}
	for _, sink := range actual.InboundSinks {
		t, err := m.locate(id, sink.Longitude, sink.Latitude)
		if err != nil {
			return err
		}
		s := t.slot(sink.ItemID)
		if s == nil || s.remote != 2 || sink.Relay && s.local != 1 || !math.IsInf(s.limit, 1) || !(sink.RatePerMinute >= 0) {
			return fmt.Errorf("星球 %d 的远需带口 #%d 与物品 %d 不符", id, sink.BuildingIndex, sink.ItemID)
		}
		s.limit, s.batches = sink.RatePerMinute, sink.Batches
		s.reserve = sink.Reserve
		s.relay = sink.Relay
		s.direct = sink.Direct
	}
	return nil
}

// bindWarperFeed 职责：将外供接带点及所有用料塔与航线总量核对。使用：按星计算实际所需的带口和补给流量。
// 边界：只消费既定翘曲器预算，本供及本需不产生额外的外供条件。
func (m *freightManifest) bindWarperFeed(id int64, actual industryplan.PlanetActual, rate float64, beltLevel int) error {
	var assigned float64
	for _, t := range m.towers[id] {
		if t.warpers <= 0 {
			continue
		}
		s := t.slot(1210)
		if s == nil || s.local != 2 || s.capacity <= 0 || t.mandatory != 1 {
			return fmt.Errorf("星球 %d 第 %d 张塔 #%d 没有可用的翘曲器本需槽", id, t.sheet, t.index)
		}
		assigned += t.warpers
	}
	if !freightEqual(rate, assigned) {
		return fmt.Errorf("星球 %d 逐塔曲速补给 %g 与外供 %g 不符", id, assigned, rate)
	}
	if rate == 0 {
		return nil
	}
	feed := actual.WarperFeed
	if feed == nil {
		return fmt.Errorf("星球 %d 缺少翘曲器补给点", id)
	}
	t, err := m.locate(id, feed.Longitude, feed.Latitude)
	if err != nil {
		return err
	}
	s := t.slot(1210)
	belt, err := transport.BeltCapacityPerMinute(max(1, beltLevel))
	if err != nil {
		return err
	}
	if s == nil || s.local != 1 || s.remote != 0 || s.capacity <= 0 || t.ships > 0 || float64(t.ports)*belt < rate {
		return fmt.Errorf("星球 %d 翘曲器补给塔的本供槽或空闲接带口不足", id)
	}
	m.feeds[id] = s
	return nil
}
