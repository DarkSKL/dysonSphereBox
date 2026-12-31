package planet

// 文件职责：证明固矿在铺地到创建实体的两个阶段都不变更矿权。
// 使用：候选胜出前、矿路复用前、最终编码投影后。
// 边界：未修改存档，未增加原版没有采到的点。油井单独核对。

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/saveanalysis"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// setReformSpan 以存档矿点为基准预存可能的径向比例，包含不铺格和过渡带。
// 原版会在有地基时更新所有露矿，即使矿点所在的格子并没有完全整平。
func (v *veinPoint) setReformSpan(tr saveanalysis.PlanetTerrain, direction galaxy.Vector) {
	grid := galaxy.HeightGrid{Precision: tr.HeightPrecision, Heights: tr.HeightCentimeters}
	lo, hi, ok := galaxy.TerrainReformHeightRange(grid, tr.ModData, direction)
	if !ok {
		return
	}
	r := math.Sqrt(v.v.Dot(v.v))
	v.reformLow = min(1, (lo-reformedVeinDepth)/r)
	v.reformHigh = max(1, (hi-reformedVeinDepth)/r)
}

// scanFrame 在采区局部坐标下检验径向线段。大矿机取矩形和球的交集，小矿机取扇形柱。
type scanFrame struct {
	center, normalized, up, forward, right placement.Vector
	large                                  bool
}

// minerScanFrame 同时保留粘贴预览原点和实体创建时归一到星球半径的原点。
func minerScanFrame(p Position, pt geometry.WorldPoint, yaw float64, large bool) scanFrame {
	origin := placement.Vector{float64(pt.X), float64(pt.Y), float64(pt.Z)}
	up := origin.Scale(1 / math.Sqrt(origin.Dot(origin)))
	east := placement.Vector{math.Cos(p.Longitude), 0, math.Sin(p.Longitude)}
	s, c := math.Sincos(yaw * math.Pi / 180)
	f := east.Scale(s).Add(east.Cross(up).Scale(c))
	shift := 1.2
	if large {
		shift = 10
	}
	offset := f.Scale(shift)
	return scanFrame{origin.Sub(offset), up.Scale(200).Sub(offset), up, f, f.Cross(up), large}
}

// mineScanPoint 将采区坐标按背向、横向、竖直分量排列。
func (f scanFrame) mineScanPoint(delta placement.Vector) placement.Vector {
	return placement.Vector{-delta.Dot(f.forward), delta.Dot(f.right), delta.Dot(f.up)}
}

// contains 验证一个点在采区内且与边缘留有指定余量。
func (f scanFrame) contains(q placement.Vector, guard float64) bool {
	if f.large {
		return math.Abs(q[0]) <= 7.75-guard && math.Abs(q[1]) <= 6.25-guard && q.Dot(q) <= (10-guard)*(10-guard)
	}
	r := math.Sqrt(q[0]*q[0] + q[1]*q[1])
	return math.Abs(q[2]) <= 2-guard && r <= 7.75-guard && r > max(guard, .00001) && q[0]-.73*r >= 1.73*guard
}

// intersects 先以矩形或扇形的线性边界裁剪整条线段，再与球或圆盘作最近点检测。
// 仅判断两端都在区外会漏掉中段穿过采区的异矿或已占矿。
func (f scanFrame) intersects(a, b placement.Vector, guard float64) bool {
	lo, hi := 0., 1.
	clip := func(left, right, limit float64) bool {
		if left > limit && right > limit {
			return false
		}
		if left > limit {
			lo = max(lo, (limit-left)/(right-left))
		} else if right > limit {
			hi = min(hi, (limit-left)/(right-left))
		}
		return lo <= hi
	}
	slab := func(axis int, half float64) bool {
		return clip(a[axis], b[axis], half+guard) && clip(-a[axis], -b[axis], half+guard)
	}
	r := 10.
	if f.large {
		if !slab(0, 7.75) || !slab(1, 6.25) {
			return false
		}
	} else {
		side := math.Sqrt(1 - .73*.73)
		if !slab(2, 2) || !clip(.73*a[1]-side*a[0], .73*b[1]-side*b[0], guard) ||
			!clip(-.73*a[1]-side*a[0], -.73*b[1]-side*b[0], guard) {
			return false
		}
		a[2], b[2], r = 0, 0, 7.75
	}
	dir := b.Sub(a)
	t := lo
	if length := dir.Dot(dir); length > 0 {
		t = min(hi, max(lo, -a.Dot(dir)/length))
	}
	q := a.Add(dir.Scale(t))
	return q.Dot(q) <= (r+guard)*(r+guard)
}

// stableMinerCoverage 只复核已由原坐标筛选且仍有机会入选的候选，按矿点索引顺序逐一核对。
// 两端都在凸采区中保证过渡带不丢矿。创建实体只会滤去预览中的点，不会补上新点。
func stableMinerCoverage(p Position, pt geometry.WorldPoint, yaw float64, large bool, ids []int, points []veinPoint, index veinNeighborhoods, guard float64) bool {
	f := minerScanFrame(p, pt, yaw, large)
	c := f.center
	cell := obstacleCellKey(obstacleCell(c[0]), obstacleCell(c[1]), obstacleCell(c[2]))
	for _, i := range index[cell] {
		v := &points[i]
		if v.kind == 7 {
			continue
		}
		inside := len(ids) > 0 && ids[0] == i
		if inside {
			ids = ids[1:]
		}
		if v.reformHigh == 0 && !inside && guard == 0 {
			continue
		}
		lo, hi, margin := v.reformLow, v.reformHigh, guard
		if hi == 0 {
			lo, hi = 1, 1
		} else {
			// 矿点重新归一和减深度两步使用单精度，预留远小于一个格子的舍入距离。
			margin = max(margin, .00012)
		}
		a := f.mineScanPoint(v.v.Scale(lo).Sub(c))
		b := f.mineScanPoint(v.v.Scale(hi).Sub(c))
		if !inside {
			if f.intersects(a, b, margin) {
				return false
			}
			continue
		}
		if !f.contains(a, margin) || !f.contains(b, margin) {
			return false
		}
		target := v.v.Scale(200 / math.Sqrt(v.v.Dot(v.v)))
		if !f.contains(f.mineScanPoint(target.Sub(f.normalized)), margin) {
			return false
		}
	}
	return len(ids) == 0
}
