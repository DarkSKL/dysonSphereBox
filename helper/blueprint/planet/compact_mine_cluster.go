package planet

// 文件职责：在矿塔被多个远端实接工区合计压满时记录一次成组移位。
// 使用：紧凑派机试排与获选图的后续实装。边界：不改供需合同，不移动矿塔和中继，不动跨区带路。

import (
	"cmp"
	"context"
	"crypto/sha256"
	"math"
	"slices"
	"strings"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// compactMineCluster 职责：把同一时刻的工区锚点和专用中继策略随选中的紧凑图保存。
// 使用：写入原 CompactFleet 的序列化键。边界：只读，不保存派机结论、实体切片或位置缓存。
type compactMineCluster struct {
	Item      int
	Receivers []compactMineAnchor
	Relays    []int
	Splits    []compactSplitHint `json:",omitempty"`
	Latitude  int                // 零表示原纬度，非零为整组刚体转动的中心纬度（度）。
}

// compactSplitHint 固定此前已摆下的分块尝试顺序。使用：塔位重建时消除模板缓存冷热对前序工区的影响。
// 边界：完整工序、设置、纬带必须相同，仍逐个工区重新验收。
type compactSplitHint struct {
	Row      int
	Region   string
	Contract [sha256.Size]byte
}

// noteSplit 只记录本轮成功落地的分块，不记录失败尝试。
func (p *compactFleetProbe) noteSplit(index int, region, identity string) {
	if p != nil && region != "" && identity != "" {
		p.splits = append(p.splits, compactSplitHint{Row: index, Region: region, Contract: sha256.Sum256([]byte(identity))})
	}
}

// splitRegion 限定一个相同工序的已验纬带，编号或合同变化时保留正常搜索。
func (r *CompactFleetRepair) splitRegion(index int, identity string) string {
	if r == nil || r.Mine == nil || r.Shift <= 0 {
		return ""
	}
	for _, split := range r.Mine.Splits {
		if split.Row == index && split.Contract == sha256.Sum256([]byte(identity)) {
			return split.Region
		}
	}
	return ""
}

// compactMineAnchor 职责：验证独立的单塔工区。使用：选址和回放都检查经纬、编号及实体数。
// 边界：多个工区可不连续，每一个必须自身连续，且没有指向外部的正反连接。
type compactMineAnchor struct {
	Module       string
	Tower, Count int
	Origin       Position
}

// observeMineCluster 职责：在实际专用中继也未解决矿料超额时定位最远的相邻制造工区。
// 使用：前一次中继隔离可使瓶颈换货，另存新建议，按最终退件货物选择。
// 边界：最多一次成组选址，共用原整图重排机会。供塔总量和补给完全沿用本次实测。
func (p *compactFleetProbe) observeMineCluster(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, b dispatchConflict) {
	if p.mineTried || catalog == nil || ctx.Err() != nil || input.Options.DroneCargo <= 0 || input.Options.DroneSpeed <= 0 {
		return
	}
	item, source, _ := blockedLocalCargo(b.slots, b.fleet)
	g := b.slots[item]
	if source < 0 || source >= len(req.Objects) || g == nil || g.unknown || !g.active || len(g.sources)*len(g.sinks) > 512 || p.item == item && p.repair != nil {
		return
	}
	peak, _ := localDronePeak(g.sources, b.fleet)
	if peak != source || !slices.ContainsFunc(req.mineCoverage, func(m MiningCoverage) bool {
		return m.ItemID == item && m.BuildingIndex+1 == source && m.RatePerMinute > 0
	}) {
		return
	}
	var receivers []int
	for _, d := range g.sinks {
		if d.rate <= 0 {
			continue
		}
		o := &req.Objects[d.tower]
		if isLocalRelay(&o.Building, item) {
			if !slices.Contains(input.Options.dedicatedRelays, item) {
				return
			}
			continue
		}
		if d.required > 0 && strings.HasPrefix(o.Module, "制造模块 ") {
			receivers = append(receivers, d.tower)
		}
	}
	if len(receivers) < 2 {
		return
	}
	p.mineTried = true
	arc := func(t int) float64 { return ilsDroneArc(req.Objects[source].First, req.Objects[t].First) }
	slices.SortFunc(receivers, func(a, b int) int {
		if n := cmp.Compare(arc(b), arc(a)); n != 0 {
			return n
		}
		return cmp.Compare(a, b)
	})
	first := receivers[0]
	anchor := req.Objects[first]
	c := &compactMineCluster{Item: item, Relays: slices.Clone(input.Options.dedicatedRelays), Splits: slices.Clone(p.splits)}
	r := &CompactFleetRepair{PlanetID: req.PlanetID, Module: anchor.Module, Tower: first, Origin: anchor.First, Mine: c}
	// 避免把星球另一侧的正常工区也带走。只考虑最远接带端周围三十度内的近邻。
	radius := ilsDroneArc(Position{}, Position{Longitude: math.Pi / 6})
	for _, at := range receivers {
		o := req.Objects[at]
		if ilsDroneArc(anchor.First, o.First) > radius {
			continue
		}
		c.Receivers = append(c.Receivers, compactMineAnchor{Module: o.Module, Tower: at, Origin: o.First})
		if len(c.Receivers) == 3 {
			break
		}
	}
	objects := r.mineObjects(req, true)
	if objects == nil {
		return
	}
	for _, s := range g.sources {
		if slices.ContainsFunc(g.sinks, func(d localDroneEndpoint) bool { return d.tower == s.tower }) {
			return
		}
	}
	if r.findMineSite(ctx, req, catalog, input.Options, b, objects) {
		p.mineRepair = r
	}
}

// mineObjects 职责：把各独立工区复制到临时表，按原编号保留带路和双端点。
// 使用：仅首次生成记录长度。边界：只认原赤道纬带的小型单塔工区，回放不能修改凭证。
func (r *CompactFleetRepair) mineObjects(req *Request, record bool) []Object {
	c := r.Mine
	if c.Item <= 0 || len(c.Receivers) < 2 || len(c.Receivers) > 3 || r.Limit != 0 {
		return nil
	}
	first := c.Receivers[0]
	if first.Module != r.Module || first.Tower != r.Tower || first.Origin != r.Origin {
		return nil
	}
	var objects []Object
	for i, a := range c.Receivers {
		for _, other := range c.Receivers[:i] {
			if other.Module == a.Module {
				return nil
			}
		}
		part := CompactFleetRepair{PlanetID: r.PlanetID, Module: a.Module, Tower: a.Tower, Origin: a.Origin}
		start, end, width := part.span(req)
		if width != 1000 || len(objects)+end-start > 3072 || !record && a.Count != end-start {
			return nil
		}
		if record {
			c.Receivers[i].Count = end - start
		}
		objects = append(objects, req.Objects[start:end]...)
	}
	return objects
}

// turnMineObjects 职责：复用制造模板的球面刚体变换。使用：原赤道没有空地时向南北转动。
// 边界：所有工区共用同一个转轴，两个端点和朝向一起转动，不能逐个改变纬度而拉伸带路。
func turnMineObjects(objects []Object, latitude int) {
	if latitude == 0 {
		return
	}
	step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	target := build.DensityLatitudeOption{LatitudeLow: float64(latitude), LatitudeHigh: float64(latitude)}
	turn := turnEquatorialModule(objects, target, float64(step))
	for i := range objects {
		o := &objects[i]
		o.First, o.Building.Yaw = turn(o.First, o.Building.Yaw)
		o.Second, o.Building.Yaw2 = turn(o.Second, o.Building.Yaw2)
	}
}

// moveMineCluster 职责：整组核齐后一次回放。使用：制造完工，收发货和供电尚未开始。
// 边界：不修改共享参数，任一旧编号失效时不移动任何工区，成图仍执行所有几何与运力检查。
func (r *CompactFleetRepair) moveMineCluster(req *Request) bool {
	if r.Shift < 1 || r.Shift > 1000 || r.Mine.Latitude < -36 || r.Mine.Latitude > 36 {
		return false
	}
	objects := r.mineObjects(req, false)
	if objects == nil {
		return false
	}
	turnMineObjects(objects, r.Mine.Latitude)
	rotateCompactModule(objects, r.Shift, 1000)
	for _, o := range objects {
		req.Objects[o.Building.Index] = o
	}
	return true
}
