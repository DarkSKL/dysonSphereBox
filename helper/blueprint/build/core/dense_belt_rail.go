package build

// 文件职责：把密铺近邻处同一条带上的弯头、升降及中间带节作为刚性组，沿两端已有直轨试排。
// 使用：既有密铺候选和单点调距均未消除近邻时。边界：不改高度、物料、接驳、机臂和外口；任何一处不成立均不得提交部分移动。

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
)

// largeRailAdjustment 职责：按请求中的大厂阈值授权刚性区段的联合错位。使用：规划与单测。边界：无配置或非法阈值保留原直轨搜索。
func largeRailAdjustment(req Request) bool {
	return req.search != nil && req.search.LargeLayoutThreshold > 0 && req.Plan.MachineCount >= req.search.LargeLayoutThreshold
}

// railUpgradeAvailable 职责：检查位移之外是否还有物理上允许升档的实体。使用：保留可调整的一级、二级带和爪。边界：不推断支路容量，三级爪不自动提到四级。
func railUpgradeAvailable(records []blueprint.Building) bool {
	for i := range records {
		switch records[i].ItemID {
		case 2001, 2002, 2011, 2012:
			return true
		}
	}
	return false
}

// clearancePairs 职责：一次遍历归并两套投影桶中的重复实体对。使用：为整体错位建立有限工作集。边界：中止或超过预算时放弃。
func clearancePairs(ctx context.Context, records []blueprint.Building, lanes []TransportLane) ([][2]int, error) {
	var pairs [][2]int
	_, _, overflow, err := scanDenseLocalPairs(ctx, records, lanes, func(a, b int) bool {
		key := [2]int{min(a, b), max(a, b)}
		if !slices.Contains(pairs, key) {
			pairs = append(pairs, key)
		}
		return len(pairs) <= 16
	})
	if err != nil || overflow {
		return nil, err
	}
	return pairs, nil
}

// clearanceParallel 职责：确认边已沿当前轴延伸。使用：确定可改变长度的切口。边界：禁用仍有另一水平分量的斜段和纯竖带。
func clearanceParallel(a, b, axis vector) bool {
	if axis.x != 0 {
		return a.x != b.x && a.y == b.y
	}
	return a.y != b.y && a.x == b.x
}

// railCut 职责：验证两端切口不反向、不新增偏轴或陡坡。使用：缩短时防止反转或新增过陡坡道。边界：保留球面和实际纬格的最终验证。
func railCut(anchor, old, next, axis vector, slope bool) (float64, bool) {
	if slope && old.x == anchor.x && old.y == anchor.y && old.z != anchor.z && clearanceParallel(anchor, next, axis) && clearanceBend(old, next, anchor) {
		return clearanceDistance(anchor, next) - clearanceDistance(anchor, old), true
	}
	if !clearanceParallel(anchor, next, axis) || (old.x-anchor.x)*(next.x-anchor.x)+(old.y-anchor.y)*(next.y-anchor.y) <= 0 || !clearanceBend(old, next, anchor) {
		return 0, false
	}
	delta := clearanceDistance(anchor, next) - clearanceDistance(anchor, old)
	if delta < -1e-6 && math.Abs(anchor.z-next.z) > .6*clearanceDistance(anchor, next) {
		return 0, false
	}
	return delta, true
}

// railShift 职责：记录一条可平移带段在固定接点间的完整变化。使用：单侧或双侧同时评估。边界：两个切口外的机器、机臂和其他轨道均不动。
type railShift struct {
	changes []beltAdjustment
	cost    float64
}

// railShiftFor 职责：从一个节点向两端扩展到第一对可伸缩的共轴切口。使用：弯头与升降柱整体移位。边界：不能越过端口、分叉或真实锚点，原位升降仅在备选中允许沿单轴缓入。
// 逻辑流：1. 暂移起点 => 2. 向两侧扩展至同轴切口 => 3. 限制位移与新增带长。
func (s *clearanceSearch) railShiftFor(start int, axis vector, step float64, slope bool) railShift {
	if !s.enabled[start] {
		return railShift{}
	}
	var out railShift
	move := func(i int, step float64) (beltAdjustment, bool) {
		r := s.records[i]
		p := r.LocalOffset
		p.X += float32(axis.x * step)
		p.Y += float32(axis.y * step)
		a := s.areas[r.AreaIndex]
		if !clearanceInside(p.X, r.LocalOffset.X, a.Width) || !clearanceInside(p.Y, r.LocalOffset.Y, a.Height) {
			return beltAdjustment{}, false
		}
		return beltAdjustment{i, r.LocalOffset, p}, true
	}
	origin, ok := move(start, step)
	if !ok {
		return railShift{}
	}
	out.changes = append(out.changes, origin)
	extra := 0.
	for _, before := range []bool{true, false} {
		m, shift := origin, step
		for {
			next := int(s.records[m.index].OutputObjIdx)
			if before {
				next = int(s.links.incoming[m.index])
			}
			if slices.ContainsFunc(out.changes, func(q beltAdjustment) bool { return q.index == next }) {
				return railShift{}
			}
			if d, ok := railCut(s.points[next], s.points[m.index], clearancePoint(m.after), axis, slope); ok {
				extra += d
				break
			}
			if !s.enabled[next] || len(out.changes) >= 16 {
				return railShift{}
			}
			// 同轴直段只需吸收超过单节伸缩量的余量，过弯或升降仍须刚性平移。
			if s.stretch && clearanceParallel(s.points[next], s.points[m.index], axis) {
				for k := .125; k < math.Abs(shift); k += .125 {
					partial := math.Copysign(k, shift)
					q, valid := move(next, partial)
					if !valid {
						continue
					}
					a, b := clearancePoint(q.after), clearancePoint(m.after)
					b.x -= a.x - s.points[next].x
					b.y -= a.y - s.points[next].y
					if d, cut := railCut(s.points[next], s.points[m.index], b, axis, false); cut {
						shift = partial
						extra += d
						break
					}
				}
			}
			var ok bool
			m, ok = move(next, shift)
			if !ok {
				return railShift{}
			}
			out.changes = append(out.changes, m)
		}
	}
	if extra > .20 {
		return railShift{}
	}
	out.cost = math.Abs(step)*.55 + .07*float64(len(out.changes)) + .65*extra
	return out
}

// railCandidates 职责：根据共轴带节长度生成有限错位提案。使用：先整体保留竖直柱，备选允许将原柱沿同轴缓入。边界：既有陡坡不能因缩短而更陡，位移不超过单区四分之三格、多区半格。
func (s *clearanceSearch) railCandidates(i int, slope bool) []railShift {
	options := []railShift{{}}
	if !s.enabled[i] {
		return options
	}
	bound := 6
	if len(s.areas) > 1 {
		bound = 4
	}
	for _, axis := range []vector{{x: 1}, {y: 1}} {
		for _, sign := range []float64{-1, 1} {
			for step := 1; step <= bound; step++ {
				q := s.railShiftFor(i, axis, sign*float64(step)/8, slope)
				if len(q.changes) > 0 {
					options = append(options, q)
				}
			}
		}
		for _, j := range []int{int(s.records[i].OutputObjIdx), int(s.links.incoming[i])} {
			a, b := s.points[i], s.points[j]
			if !clearanceParallel(a, b, axis) || a.z != b.z {
				continue
			}
			// 最小带距 .40 米，另留一毫米给最终单精度坐标。
			limit := (clearanceDistance(a, b) - .401) / (2 * math.Pi / 5)
			if limit < .125 || limit > float64(bound)/8 {
				continue
			}
			step := math.Copysign(limit, (b.x-a.x)*axis.x+(b.y-a.y)*axis.y)
			q := s.railShiftFor(i, axis, step, slope)
			if len(q.changes) > 0 {
				options = append(options, q)
			}
		}
	}
	return options
}

// railVicinity 职责：保留本次所有候选附近的设备和完整带向。使用：仅在局部子图上预筛转弯和异链重叠。边界：最终仍由全图同一套硬校验、路线度量和纬度范围复核。
type railVicinity struct {
	indices  []int
	slots    map[int]int
	belts    []blueprint.Building
	baseline LayoutMetrics
}

// railVicinityFor 职责：恢复候选错位范围附近的稀疏带图。使用：两端各保留额外的转向记忆和水平边界。边界：不通过二次坐标变换改变投影与接触判断。
func (s *clearanceSearch) railVicinityFor(ctx context.Context, first int, left, right []railShift) *railVicinity {
	lo := s.points[first]
	hi := lo
	for _, set := range [][]railShift{left, right} {
		for _, option := range set {
			for _, m := range option.changes {
				p := s.points[m.index]
				lo.x, lo.y = min(lo.x, p.x), min(lo.y, p.y)
				hi.x, hi.y = max(hi.x, p.x), max(hi.y, p.y)
			}
		}
	}
	h := &railVicinity{slots: map[int]int{}}
	zone := s.records[first].AreaIndex
	for k, p := range s.points {
		if p.x < lo.x-8 || p.x > hi.x+8 || p.y < lo.y-8 || p.y > hi.y+8 || s.records[k].AreaIndex != zone {
			continue
		}
		h.indices = append(h.indices, k)
		if surfaceIsBelt(s.records[k].ItemID) {
			h.slots[k] = len(h.belts)
			h.belts = append(h.belts, s.records[k])
		}
	}
	for k := range h.belts {
		r := &h.belts[k]
		r.Index = int32(k)
		if i, ok := h.slots[int(r.OutputObjIdx)]; ok {
			r.OutputObjIdx = int32(i)
		} else {
			r.OutputObjIdx = -1
		}
	}
	if !h.measure(ctx, &h.baseline) {
		return nil
	}
	return h
}

// measure 职责：复用实物带图中的转向与接触口径。使用：每个备选与同一邻域原位置对照。边界：仅供初筛，绝不复用统计给最终结果。
func (h *railVicinity) measure(ctx context.Context, m *LayoutMetrics) bool {
	m.BeltCount = len(h.belts)
	return measureConveyorChains(ctx, h.belts, nil, m) == nil && measureConveyorContacts(ctx, h.belts, m) == nil
}

// preservesRoutes 职责：排除用新增同高重线、短折或柱触换取局部净距的选择。使用：筛选有限联合候选。边界：最终成品再次检查全部实体。
func (h *railVicinity) preservesRoutes(ctx context.Context, moves []beltAdjustment) bool {
	for _, m := range moves {
		h.belts[h.slots[m.index]].LocalOffset = m.after
	}
	var next LayoutMetrics
	old := h.baseline
	ok := h.measure(ctx, &next)
	for _, m := range moves {
		h.belts[h.slots[m.index]].LocalOffset = m.before
	}
	return ok && next.BeltReversals <= old.BeltReversals && next.BeltNarrowReturns <= old.BeltNarrowReturns &&
		next.BeltTurns <= old.BeltTurns && next.BeltTightTurns <= old.BeltTightTurns &&
		next.BeltDiagonalEdges <= old.BeltDiagonalEdges && next.BeltDiagonalRuns <= old.BeltDiagonalRuns &&
		next.BeltCrossings <= old.BeltCrossings && next.BeltOverlapGrid <= old.BeltOverlapGrid+1e-6 && next.BeltVerticalContacts <= old.BeltVerticalContacts
}

// scoreRailPair 职责：同时试移两侧并核对新邻接、原位和预平滑间距。使用：优先少移、短移，备用方向避开分流器和机器。边界：仅维护临时坐标，不改端点和高度。
func (s *clearanceSearch) scoreRailPair(h *railVicinity, a, b int, moves []beltAdjustment, alternate bool) float64 {
	for _, m := range moves {
		s.points[m.index] = clearancePoint(m.after)
	}
	defer func() {
		for _, m := range moves {
			s.points[m.index] = clearancePoint(m.before)
		}
	}()
	smoothed := func(i int) vector { return denseBeltMergePoint(i, s.records, s.points, s.links) }
	gap := clearanceDistance(smoothed(a), smoothed(b))
	raw := clearanceDistance(s.points[a], s.points[b])
	if gap < .30 || raw < .30 {
		return math.Inf(1)
	}
	score := 2*max(0., .45-gap) + max(0., .47-raw)
	nearest := 3.
	for _, m := range moves {
		i := m.index
		point := s.points[i]
		projected := denseBeltPositionKeys(smoothed(i))
		for _, j := range h.indices {
			if i == j {
				continue
			}
			other := s.records[j]
			dist := clearanceDistance(point, s.points[j])
			if surfaceIsBelt(other.ItemID) {
				if dist < .30 {
					return math.Inf(1)
				}
				if dist < 2.1 && other.ModelIndex == s.records[i].ModelIndex {
					keys := denseBeltPositionKeys(smoothed(j))
					if keys[0] == projected[0] || keys[1] == projected[1] {
						return math.Inf(1)
					}
				}
			} else if alternate && other.ItemID == 2020 {
				score += 6 * max(0., 2.6-dist)
			} else if alternate && other.RecipeID > 0 {
				nearest = min(nearest, dist)
			}
		}
	}
	return score + 3*(3-nearest)
}

// pickRail 职责：联合对照一侧伸缩和双侧退让。使用：同一位置已有多个升降或弯头时同时解决。边界：两侧不得共享同一移动节点或互相伸缩的边界。
func (s *clearanceSearch) pickRail(ctx context.Context, a, b int, alternate bool) []beltAdjustment {
	left, right := s.railCandidates(a, false), s.railCandidates(b, false)
	if m := s.pickConnectedRail(ctx, a, b, alternate, left, right); len(m) > 0 {
		return m
	}
	supplement := func(i int) []railShift {
		options := s.railCandidates(i, true)
		for _, k := range []int{int(s.links.incoming[i]), int(s.records[i].OutputObjIdx)} {
			if k < 0 || k >= len(s.records) || s.records[i].AreaIndex != s.records[k].AreaIndex || !s.enabled[k] {
				continue
			}
			for _, candidate := range s.railCandidates(k, true)[1:] {
				if slices.ContainsFunc(candidate.changes, func(m beltAdjustment) bool { return m.index == i }) {
					continue
				}
				options = append(options, candidate)
			}
		}
		return options
	}
	return s.pickConnectedRail(ctx, a, b, alternate, supplement(a), supplement(b))
}

// pickConnectedRail 职责：联合比较互不交叠的错位方案。使用：按局部转弯与接触指标筛选最小代价方案。边界：不允许在同一带边上各自修改两端。
func (s *clearanceSearch) pickConnectedRail(ctx context.Context, a, b int, alternate bool, left, right []railShift) []beltAdjustment {
	if len(left)+len(right) == 2 {
		return nil
	}
	h := s.railVicinityFor(ctx, a, left, right)
	if h == nil {
		return nil
	}
	best := math.Inf(1)
	var chosen []beltAdjustment
	for _, u := range left {
		if ctx.Err() != nil {
			return nil
		}
		for _, v := range right {
			if ctx.Err() != nil {
				return nil
			}
			if len(u.changes)+len(v.changes) == 0 || u.cost+v.cost >= best {
				continue
			}
			overlap := false
			for _, i := range u.changes {
				for _, j := range v.changes {
					if i.index == j.index || s.records[i.index].OutputObjIdx == int32(j.index) || s.records[j.index].OutputObjIdx == int32(i.index) {
						overlap = true
					}
				}
			}
			if overlap {
				continue
			}
			moves := slices.Concat(u.changes, v.changes)
			score := u.cost + v.cost + s.scoreRailPair(h, a, b, moves, alternate)
			if score < best && h.preservesRoutes(ctx, moves) {
				best = score
				chosen = moves
			}
		}
	}
	return chosen
}

// internalRailIcon 职责：核实不带数量的纯物料图标是否在两段同料证据之间。使用：普通错位无解时仅试该图标所在带节。边界：入口侧必须有明确的同料物流，出口侧沿唯一同区链到生产线用量标记。
func internalRailIcon(doc blueprint.Document, summary *LogisticsSummary, i int) bool {
	if summary == nil || i < 0 || i >= len(doc.Buildings) {
		return false
	}
	b := doc.Buildings[i]
	if len(b.Parameters) != 2 || b.Parameters[0] <= 0 || b.Parameters[1] != 0 || b.FilterID != 0 {
		return false
	}
	s := newClearanceMask(doc, summary, i)
	if s == nil || !s.enabled[i] {
		return false
	}
	item := int(b.Parameters[0])
	items := denseBeltMaterials(len(s.records), summary.Lanes)
	if items[s.links.incoming[i]] != item || items[i] != 0 && items[i] != item {
		return false
	}
	k := int(b.OutputObjIdx)
	// 只接受无歧义的进料链。不可穿过另一处取放、带标记或分流。
	for n := 0; n < 16; n++ {
		if k < 0 || k >= len(s.records) || k == i {
			return false
		}
		r := s.records[k]
		if r.AreaIndex != b.AreaIndex || !surfaceIsBelt(r.ItemID) || items[k] != 0 && items[k] != item {
			return false
		}
		if !s.enabled[k] {
			if r.InputObjIdx >= 0 {
				return false
			}
			if len(r.Parameters) != 2 || r.Parameters[0] != b.Parameters[0] || r.Parameters[1] <= 0 {
				return false
			}
			// 数量标记自身可以是机臂取料点，但不得由其他支路补料。
			sources := 0
			for j := range s.records {
				if s.records[j].OutputObjIdx == int32(k) {
					sources++
				}
			}
			if sources != 1 {
				return false
			}
			matched := false
			for _, mark := range summary.RateAnnotations {
				if mark.BuildingIndex == i {
					return false
				}
				if mark.BuildingIndex == k {
					if mark.Direction != "input" || mark.ItemID != item {
						return false
					}
					matched = true
				}
			}
			return matched
		}
		k = int(r.OutputObjIdx)
	}
	return false
}

// planRailClearance 职责：在私有副本上对全图受影响的区段联合试排。使用：所有节点同次提交给统一精修。边界：只列出重新校验的候选，不能直接改写已验收蓝图。
// 逻辑流：1. 限定需要处理的异料近邻 => 2. 沿原轴选择可移动区段 => 3. 合并共用转角的两轴变化 => 4. 全图复核近邻后才提交候选。
func planRailClearance(ctx context.Context, doc blueprint.Document, summary *LogisticsSummary, alternate bool) []beltAdjustment {
	pairs, err := clearancePairs(ctx, doc.Buildings, summary.Lanes)
	if err != nil || len(pairs) == 0 {
		return nil
	}
	s := newClearanceSearch(doc, summary)
	if s == nil {
		return nil
	}
	var changes []beltAdjustment
	// 相邻两组在同一个转角处可以分别沿两条直轨退让。
	// 每轴至多调整一次，折成一次原位到终位的变更，再校验全图。
	bound := .75
	if len(s.areas) > 1 {
		bound = .50
	}
	for _, pair := range pairs {
		if ctx.Err() != nil {
			return nil
		}
		s.stretch = alternate
		block := s.pickRail(ctx, pair[0], pair[1], alternate)
		if len(block) == 0 && !s.stretch && ctx.Err() == nil {
			s.stretch = true
			block = s.pickRail(ctx, pair[0], pair[1], alternate)
		}
		if len(block) == 0 && ctx.Err() == nil {
			for _, i := range pair {
				if !s.enabled[i] && internalRailIcon(doc, summary, i) {
					s.enabled[i] = true
					block = s.pickRail(ctx, pair[0], pair[1], alternate)
					s.enabled[i] = false
					if len(block) > 0 {
						break
					}
				}
			}
		}
		if len(block) == 0 {
			return nil
		}
		for _, m := range block {
			i := m.index
			found := slices.IndexFunc(changes, func(prior beltAdjustment) bool { return prior.index == i })
			if found >= 0 {
				prior := changes[found]
				repeatX := prior.before.X != prior.after.X && m.before.X != m.after.X
				repeatY := prior.before.Y != prior.after.Y && m.before.Y != m.after.Y
				reach := math.Hypot(float64(m.after.X-prior.before.X), float64(m.after.Y-prior.before.Y))
				if prior.after != m.before || repeatX || repeatY || reach > bound+1e-5 {
					return nil
				}
				changes[found].after = m.after
			} else {
				if len(changes) >= 40 {
					return nil
				}
				changes = append(changes, m)
			}
			s.records[i].LocalOffset, s.records[i].LocalOffset2 = m.after, m.after
			s.points[i] = clearancePoint(m.after)
		}
	}
	if _, _, risk, err := denseLocalBeltPair(ctx, s.records, summary.Lanes); err != nil || risk {
		return nil
	}
	return changes
}

// straightClearanceSafe 职责：发现单点直轨错位引入的同层穿越和折返。使用：大厂若单点方案失效，转试连续区段。边界：只修改临时坐标，成品仍经全图复验。
func straightClearanceSafe(ctx context.Context, doc blueprint.Document, moves []beltAdjustment) bool {
	h := railVicinity{belts: slices.Clone(doc.Buildings), slots: make(map[int]int, len(moves))}
	for _, m := range moves {
		h.slots[m.index] = m.index
	}
	return h.measure(ctx, &h.baseline) && h.preservesRoutes(ctx, moves)
}
