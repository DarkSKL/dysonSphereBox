package build

// 文件职责：按工艺板的真实塔盒规划同高引线。
// 使用：原控制线通过正式规则后，若新增转角侵入塔盒，比较两端独立定长的正交通道。
// 边界：既有塔槽、带头、取放锚点与判定阈值不改变。无更佳通道时保留原合法路线。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// stripTowerCorners 职责：保存已放置物流塔的切平面盒。使用：接线前构造一次。边界：不替代完整球面验收。
type stripTowerCorners []placement.Box

// stripTowerCorners 职责：从原型目录读取各塔实际朝向和全部静态盒。使用：工艺板装配。边界：目录不全时回到原试排。
func (b *builder) stripTowerCorners() stripTowerCorners {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return nil
	}
	plane := newPlanarRuleEncoding()
	var out stripTowerCorners
	for _, p := range b.all {
		r := p.record
		if !surfaceIsStation(r.ItemID) {
			continue
		}
		forms, err := catalog.Shapes(r.ItemID, r.ModelIndex)
		if err != nil {
			return nil
		}
		at, err := stripBeltWorld(p.a)
		if err != nil {
			return nil
		}
		for _, form := range forms {
			box, err := plane.colliderBox(vector{at[0], at[1], at[2]}, r.Yaw, form)
			if err != nil {
				return nil
			}
			out = append(out, box)
		}
	}
	return out
}

// clear 职责：按带球和原生阈值检查每个新增节点。使用：提前避开塔角。边界：不改动原有端点的连接和通道许可。
func (s stripTowerCorners) clear(path []vector) bool {
	for i := 1; i+1 < len(path); i++ {
		at, err := stripBeltWorld(path[i])
		if err != nil {
			return false
		}
		at[1] += .2
		for _, box := range s {
			if box.SegmentDistanceSquared(at, at) < surfaceBeltNodeRadius*surfaceBeltNodeRadius-1e-6 {
				return false
			}
		}
	}
	return true
}

// approach 职责：对同高路径独立选两端引线长并重做真实接线试排。使用：既有端口固定、原路线转角贴塔时。边界：带数和含连续转向的路径成本不得增加。
// 逻辑流：1. 测量已验收提案的塔角净距 => 2. 枚举独立引线、正交拐点和相背端口间的中线 => 3. 以原占用与授权高度规则复核替代路线。
func (s stripTowerCorners) approach(ctx context.Context, b *builder, obstacles *stripRouteObstacles, w stripWire, path []vector) []vector {
	if len(s) == 0 || len(path) < 4 {
		return path
	}
	a, c := w.from.tip.a, w.to.tip.a
	for _, p := range path {
		if p.z != a.z {
			return path
		}
	}
	if s.clear(path) {
		return path
	}
	cost := func(ps []vector) float64 {
		total := measureConveyorMotion(ps).penalty()
		for i := 1; i < len(ps); i++ {
			total += stripCurveDistance(ps[i-1], ps[i])
		}
		return total
	}
	best := path
	limit, score := cost(path), math.Inf(1)
	u, v := stripPortExit(w.from), stripPortExit(w.to)

	consider := func(guide []vector) {
		if !stripAxisAligned(guide) || !stripStraightEnds(w.from, w.to, guide) || !hubStreetRailTurns(guide) {
			return
		}
		ps := stripCurveParts(guide)
		if len(ps) > len(path) {
			return
		}
		value := cost(ps)
		if value > limit+conveyorMotionEpsilon || value >= score-conveyorMotionEpsilon || !s.clear(ps) {
			return
		}
		if b.exactStripTrial(ctx, obstacles, w, ps) {
			score, best = value, ps
		}
	}
	lengths := [...]float64{.65, .8, 1.1, 1.3, 1.5}
	for _, x := range lengths {
		if ctx.Err() != nil {
			return path
		}
		p := stripForward(a, u, x, a.z)
		for _, y := range lengths {
			q := stripForward(c, v, y, c.z)
			for _, m := range [...]vector{{p.x, q.y, a.z}, {q.x, p.y, a.z}} {
				consider([]vector{a, p, m, q, c})
			}
		}
	}
	// 相背端口须从各自端头往外引，再沿两者之间的中线回接。两侧独立取长，避免靠塔一端被等长引线挤入塔盒。
	if math.IsInf(score, 1) && (u.x*v.x == -1 || u.y*v.y == -1) {
		narrow := [...]float64{.55, .65, .8, 1.1}
		for _, x := range narrow {
			if ctx.Err() != nil {
				return path
			}
			p := stripForward(a, u, x, a.z)
			for _, y := range narrow {
				q := stripForward(c, v, y, c.z)
				m, n := p, q
				if u.x != 0 {
					m.y = (p.y + q.y) / 2
					n.y = m.y
				} else {
					m.x = (p.x + q.x) / 2
					n.x = m.x
				}
				consider([]vector{a, p, m, n, q, c})
			}
		}
	}
	return best
}
