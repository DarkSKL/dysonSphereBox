package build

// 文件职责：把多组重复工艺板的出线接到实体带口。
// 使用：两侧各自引出、允许同轴爬坡，用同层正交通道穿越机排；边界：每条通路仍须通过带端方向、净距及重复板的接缝复核。

import (
	"context"
	"math"
	"sort"
)

type stripCurve struct {
	via    []vector
	length float64
}

func stripCurveDistance(p, q vector) float64 {
	return math.Sqrt((q.x-p.x)*(q.x-p.x) + (q.y-p.y)*(q.y-p.y) + 1.13*(q.z-p.z)*(q.z-p.z))
}
func stripForward(p, u vector, d, z float64) vector { return vector{p.x + d*u.x, p.y + d*u.y, z} }
func stripCurveParts(via []vector) []vector {
	points := []vector{via[0]}
	for i := 1; i < len(via); i++ {
		p, q := via[i-1], via[i]
		m := stripCurveDistance(p, q)
		if m < 1e-8 {
			continue
		}
		n := max(1, int(math.Ceil(m/1.56-1e-8)))
		for j := 1; j <= n; j++ {
			if j == n {
				points = append(points, q)
				continue
			}
			k := float64(j) / float64(n)
			points = append(points, vector{p.x + k*(q.x-p.x), p.y + k*(q.y-p.y), p.z + k*(q.z-p.z)})
		}
	}
	return points
}

func stripStraightEnds(src, dst stripPort, points []vector) bool {
	if len(points) < 2 {
		return false
	}
	a, b := stripPortExit(src), stripPortExit(dst)
	d0, d1 := points[1], points[len(points)-2]
	dx, dy := d0.x-src.tip.a.x, d0.y-src.tip.a.y
	ex, ey := d1.x-dst.tip.a.x, d1.y-dst.tip.a.y
	return dx*a.x+dy*a.y > .93*math.Hypot(dx, dy) && ex*b.x+ey*b.y > .93*math.Hypot(ex, ey)
}

// stripAxisAligned 职责：检查同一布局平面的控制线。使用：工艺板与备用升降接驳共用；边界：可同时改变一个平面坐标和高度，不把纯升降判为斜带。
func stripAxisAligned(points []vector) bool {
	for i := 1; i < len(points); i++ {
		if conveyorSkew(points[i-1], points[i]) > 0 {
			return false
		}
	}
	return true
}

// stripCurveChoices 职责：用切向引线与一至三段正交通道连接两个真实端口。使用：依物理距离与转向代价选取首条可建路线。边界：不移动已固定的设备和行内取放点。
// 逻辑流：1. 引出两侧切线 => 2. 同高直连或换道 => 3. 排除方向无效与重复路径 => 4. 按路长及转向排序。
func stripCurveChoices(w stripWire, limited bool) []stripCurve {
	a, c := w.from.tip.a, w.to.tip.a
	u, v := stripPortExit(w.from), stripPortExit(w.to)
	out := []stripCurve{}
	seen := map[[9]vector]bool{}
	add := func(corners ...vector) {
		line := []vector{a}
		for _, q := range corners {
			if stripCurveDistance(line[len(line)-1], q) > .02 {
				line = append(line, q)
			}
		}
		if stripCurveDistance(line[len(line)-1], c) > .02 {
			line = append(line, c)
		}
		if limited && !conveyorTemplateGradeClear(line) || !stripAxisAligned(line) || !stripStraightEnds(w.from, w.to, line) || !hubStreetRailTurns(line) {
			return
		}
		var key [9]vector
		copy(key[:], line)
		key[8].x = float64(len(line))
		if seen[key] {
			return
		}
		seen[key] = true
		dist := 0.
		for i := 1; i < len(line); i++ {
			dist += stripCurveDistance(line[i-1], line[i])
		}
		out = append(out, stripCurve{line, dist + measureConveyorMotion(line).penalty()})
	}
	// 两端都沿各自实物切线引出。只有坐标对齐时才允许一段直达。
	bridge := func(s0, s1, t1, t0 vector, wide bool) {
		if s1.x == t1.x || s1.y == t1.y {
			add(s0, s1, t1, t0)
			return
		}
		z := s1.z
		add(s0, s1, vector{s1.x, t1.y, z}, t1, t0)
		add(s0, s1, vector{t1.x, s1.y, z}, t1, t0)
		if !wide {
			return
		}
		for _, p := range [...]float64{(s1.x + t1.x) / 2, min(s1.x, t1.x) - 2, max(s1.x, t1.x) + 2} {
			add(s0, s1, vector{p, s1.y, z}, vector{p, t1.y, z}, t1, t0)
		}
		for _, p := range [...]float64{(s1.y + t1.y) / 2, min(s1.y, t1.y) - 2, max(s1.y, t1.y) + 2} {
			add(s0, s1, vector{s1.x, p, z}, vector{t1.x, p, z}, t1, t0)
		}
	}
	if a.x == c.x || a.y == c.y {
		add()
	}
	heights := []float64{0, 2, 4.3, 6.4, 8.5, 11, 14}
	slopes := []float64{0, .48, 1.05}
	if limited {
		heights = []float64{0, .5, 1, 1.5, 2, 4.3, 6.4, 8.5, 11, 14}
		slopes = []float64{2, 2.5, 3}
	}
	for _, lead := range [...]float64{.65, 1.1, 2.3, 3.6, 5.1} {
		s0, t0 := stripForward(a, u, lead, a.z), stripForward(c, v, lead, c.z)
		for _, height := range heights {
			z := max(a.z, c.z, height)
			for k, slope := range slopes {
				if k > 0 && z == a.z && z == c.z {
					break
				}
				s1 := stripForward(s0, u, slope*(z-a.z), z)
				t1 := stripForward(t0, v, slope*(z-c.z), z)
				bridge(s0, s1, t1, t0, k == 0)
			}
		}
	}
	for _, z := range [...]float64{2.5, 4.5, 7.5, 10.5, 13.5, 16.5} {
		for _, l0 := range [...]float64{.8, 1.8, 3.3, 5.2} {
			for _, l1 := range [...]float64{.8, 1.8, 3.3, 5.2} {
				s0, t0 := stripForward(a, u, l0, a.z), stripForward(c, v, l1, c.z)
				s1, t1 := s0, t0
				s1.z, t1.z = z, z
				if limited {
					s1 = stripForward(s0, u, 2*math.Abs(z-a.z), z)
					t1 = stripForward(t0, v, 2*math.Abs(z-c.z), z)
				}
				bridge(s0, s1, t1, t0, false)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].length < out[j].length })
	return out
}

func (b *builder) joinStripCurves(ctx context.Context, wires []stripWire) ([]stripWire, error) {
	ctx, err := b.withStripFieldSeam(ctx)
	if err != nil {
		return nil, err
	}
	index, err := b.newDenseRoutePortIndex(ctx)
	if err != nil {
		return nil, err
	}
	index.strictBelts = true
	for _, p := range b.all {
		if surfaceIsBelt(p.record.ItemID) {
			index.addBeltSpan(p)
		}
	}
	env := &transportEnvironment{disableVerticalBelts: b.setting.DisableVerticalBelts, densePorts: index}
	obstacles, err := b.stripRouteObstacles(ctx)
	if err != nil {
		return nil, err
	}
	corners := b.stripTowerCorners()
	var gradeLow, gradeHigh vector
	limited := b.setting.DisableVerticalBelts
	board := limited && usesStripBoard(ctx)
	if board {
		gradeLow, gradeHigh = bounds(b.all)
	}
	var pending []stripWire
	for _, w := range wires {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if obstacles != nil {
			obstacles.trial = b.newStripBeltTrialIndex(ctx)
		}
		var path []vector
		choices := stripCurveChoices(w, b.setting.DisableVerticalBelts)
		for _, choice := range choices {
			points := stripCurveParts(choice.via)
			if env.densePathClear(points, w.from.tip, w.to.tip) && b.exactStripTrial(ctx, obstacles, w, points) {
				path = points
				break
			}
		}
		if len(path) < 2 {
			// 量化到整数格的寻路预留可能盖住彼此平行的短接带。仅尝试少量最短候选，
			// 以同一组实际端头和整厂正规切平面规则判定；带端处的真实方向依然固定。
			byHeight := map[int]int{}
			for i, choice := range choices {
				top := 0.
				for _, q := range choice.via {
					top = max(top, q.z)
				}
				level := int(math.Ceil(top))
				if i >= 24 && byHeight[level] >= 12 {
					continue
				}
				byHeight[level]++
				points := stripCurveParts(choice.via)
				if b.exactStripTrial(ctx, obstacles, w, points) {
					path = points
					break
				}
			}
		}
		if len(path) < 2 {
			path = b.escapeStripLink(ctx, obstacles, w)
		}
		if limited && len(path) < 2 {
			path = b.escapeStripGrade(ctx, obstacles, w)
		} else if board && len(path) >= 2 {
			// 每八格复核一次沿线生产支撑。向短边外伸超过半段时，先尝试不增加带数的板内转弯坡。
			spill := stripGradeOverhang(path, gradeLow, gradeHigh)
			if spill > 4 {
				alt := b.escapeStripGrade(ctx, obstacles, w)
				if len(alt) > 1 && len(alt) <= len(path) && stripGradeOverhang(alt, gradeLow, gradeHigh) < spill-conveyorMotionEpsilon {
					path = alt
				}
			}
		}
		if len(path) < 2 {
			pending = append(pending, w)
			continue
		}
		path = corners.approach(ctx, b, obstacles, w, path)
		registerStripFieldPath(ctx, path)
		b.owner = -1
		nodes := b.byPath(path[1 : len(path)-1])
		prev := w.from.tip
		for _, q := range nodes {
			connect(prev, q)
			index.addBeltSpan(prev)
			index.addNode(q)
			prev = q
		}
		connect(prev, w.to.tip)
		index.addBeltSpan(prev)
	}
	return pending, nil
}

func (b *builder) exactStripTrial(ctx context.Context, obstacles *stripRouteObstacles, w stripWire, path []vector) bool {
	if ctx.Err() != nil || b.setting.DisableVerticalBelts && !conveyorTemplateGradeClear(path) || !stripFieldPathFits(ctx, path) {
		return false
	}
	if obstacles != nil && obstacles.trial != nil {
		if valid, known := obstacles.trial.classify(path, w.from.tip, w.to.tip); known {
			return valid
		}
	}
	return !obstacles.conflicts(path, w.from.tip, w.to.tip) && b.stripTrialError(ctx, w, path) == nil
}
func (b *builder) stripTrialError(ctx context.Context, w stripWire, path []vector) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !stripFieldPathFits(ctx, path) {
		return stripFactoryError("实带超出场地净空")
	}
	start := len(b.all)
	oldOwner := b.owner
	source := w.from.tip
	oldNext, oldSlot := source.output, source.record.OutputToSlot
	defer func() {
		source.output, source.record.OutputToSlot = oldNext, oldSlot
		clear(b.all[start:])
		b.all = b.all[:start]
		b.owner = oldOwner
	}()
	b.owner = -1
	prev := source
	for _, p := range b.byPath(path[1 : len(path)-1]) {
		connect(prev, p)
		prev = p
	}
	connect(prev, w.to.tip)
	return b.checkStripNewBelts(ctx)
}

// 本分支只追加带节点。静态建筑、电塔和既有机器臂没有移动，完整终检在组装后运行。
func (b *builder) checkStripNewBelts(ctx context.Context) error {
	records, _, _, err := b.records()
	if err != nil {
		return err
	}
	records, err = stripFieldRouteRecords(ctx, records)
	if err != nil {
		return err
	}
	plane := newPlanarRuleEncoding()
	rules := []RuleKind{RuleBeltDistance, RuleBeltCrossings, RuleBeltBuildingOccupancy}
	if usesStripBoard(ctx) {
		rules = append(rules, RuleSplitterClearance)
	}
	for _, rule := range rules {
		if _, err = executePlanetRule(ctx, rule, Request{}, plane, records); err != nil {
			return err
		}
	}
	return nil
}
