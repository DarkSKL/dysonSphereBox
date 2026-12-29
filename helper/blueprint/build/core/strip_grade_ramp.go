package build

// 文件职责：为限坡工艺板的固定接口预排有转角的缓坡。
// 使用：直向引线没有通过，或会产生过长外伸时，在原始分数坐标比较可接的转向坡。
// 边界：不移动机器、端点、塔槽或喷涂宿主，不替代原有碰撞、实际坡度、供电与物流验收。

import (
	"context"
	"math"
	"slices"
)

// stripGradeOverhang 职责：量出闭合板短轴方向最远的外伸。使用：刚体转向前的实物范围。边界：不改动包络或通过条件。
func stripGradeOverhang(ps []vector, lo, hi vector) float64 {
	out := 0.
	for _, p := range ps {
		out = max(out, lo.y-p.y, p.y-hi.y)
	}
	return out
}

// stripGradeArms 职责：从真实端头分配两段坡长。使用：正向和双侧引出，最多转弯一次。边界：仅试排，保留原开口及供料方向。
// 逻辑流：1. 确定接头切向及侧向 => 2. 按两段行程分配高差 => 3. 对可达位置去重并预查已有带和建筑。
func (b *builder) stripGradeArms(ctx context.Context, obstacles *stripRouteObstacles, port stripPort, level float64) [][]vector {
	p, u := port.tip.a, stripPortExit(port)
	if level <= p.z+.01 || obstacles == nil || obstacles.trial == nil {
		return nil
	}
	used := map[[3]int]bool{}
	var paths [][]vector
	for _, d := range []float64{.65, 1.1, 1.65, 2.15, 2.85, 3.6, 4.5, 5.5, 7, 9} {
		if ctx.Err() != nil {
			return nil
		}
		for _, axis := range []vector{u, {-u.y, u.x, 0}, {u.y, -u.x, 0}} {
			for _, rate := range []float64{.5, .6, 0} {
				q := stripForward(p, axis, d, min(level, p.z+d*rate))
				for _, along := range []vector{{-axis.y, axis.x, 0}, {axis.y, -axis.x, 0}, axis} {
					run := max(.6, (level-q.z)*2)
					r := stripForward(q, along, run, level)
					key := [3]int{int(math.Round(r.x * 2)), int(math.Round(r.y * 2)), int(along.x + 2*along.y)}
					if used[key] {
						continue
					}
					v := []vector{p, q, r}
					a := stripCurveParts(v)
					if !conveyorTemplateGradeClear(a) || !stripFieldPathFits(ctx, a) || obstacles.conflicts(a, port.tip, nil) {
						continue
					}
					s, t := port.tip, (*placed)(nil)
					if port.input {
						s, t = nil, port.tip
						slices.Reverse(a)
					}
					if valid, known := obstacles.trial.classify(a, s, t); known && !valid {
						continue
					}
					used[key] = true
					paths = append(paths, v)
					if len(paths) == 14 {
						return paths
					}
				}
			}
		}
	}
	return paths
}

// escapeStripGrade 职责：为两端缓坡寻找同高的正交连接。使用：较低走廊优先。边界：原槽、取放点和线路资格不变。
// 逻辑流：1. 从两端选择同一可达高度 => 2. 沿两种正交方向接通 => 3. 按实带试排，未找到方案时交回主路。
func (b *builder) escapeStripGrade(ctx context.Context, obstacles *stripRouteObstacles, w stripWire) []vector {
	if !b.setting.DisableVerticalBelts || obstacles == nil || obstacles.trial == nil {
		return nil
	}
	for _, level := range []float64{.5, 1, 1.5, 2, 2.5, 3, 3.5, 4, 5, 6.5, 8} {
		a := b.stripGradeArms(ctx, obstacles, w.from, level)
		if len(a) == 0 {
			continue
		}
		c := b.stripGradeArms(ctx, obstacles, w.to, level)
		if len(c) == 0 {
			continue
		}
		for _, left := range a {
			if ctx.Err() != nil {
				return nil
			}
			for _, right := range c {
				p, q := left[len(left)-1], right[len(right)-1]
				for _, bridge := range [2]vector{{p.x, q.y, level}, {q.x, p.y, level}} {
					v := slices.Clone(left)
					if bridge != p && bridge != q {
						v = append(v, bridge)
					}
					if p != q {
						v = append(v, q)
					}
					for j := len(right) - 2; j >= 0; j-- {
						v = append(v, right[j])
					}
					if !stripAxisAligned(v) || !hubStreetRailTurns(v) {
						continue
					}
					ps := stripCurveParts(v)
					if !conveyorTemplateGradeClear(ps) || obstacles.conflicts(ps, w.from.tip, w.to.tip) {
						continue
					}
					if b.exactStripTrial(ctx, obstacles, w, ps) {
						return ps
					}
				}
			}
		}
	}
	return nil
}
