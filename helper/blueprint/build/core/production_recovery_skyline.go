package build

// 文件职责：为普通联产工序塔的闭合块寻找更紧凑的落点。
// 使用：只平移已确定的供需、余料和带路。边界：保留旧装箱和同样的塔距、球面与完整几何验收。

import (
	"context"
	"sort"
)

// recoverySkylineKind 职责：区分轮廓回填和原货架装箱。使用：仅指普通独立联产塔。边界：不能改变其他定形塔组的参数。
const recoverySkylineKind = "production-recovery-skyline"

// recoverySkylineKey 职责：标记普通闭合塔的回填候选。使用：限当前装配上下文。边界：不影响原回退及其他窗口。
type recoverySkylineKey struct{}

// recoveryStationCandidates 职责：按请求密度安排闭合塔候选。使用：通过联产资格后。边界：保留原有候选作单独回退，密铺不增加试装。
func recoveryStationCandidates(density string) []StationCandidateSpec {
	prior := StationCandidateSpec{Kind: recoveryStationsKind}
	if density == densityStandard {
		return []StationCandidateSpec{{Kind: recoverySkylineKind}, prior}
	}
	return []StationCandidateSpec{prior}
}

// recoverySkylineExtent 职责：读取所有闭合块的真实轮廓外框。使用：同一机组的装箱比较。边界：不得把最后一行算满或漏算尾块。
func recoverySkylineExtent(blocks []surfacePackedBlock, sizes []surfaceBlockSize) (w, h int) {
	for i, p := range blocks {
		w = max(w, p.x+sizes[i].width)
		h = max(h, p.y+sizes[i].height)
	}
	return w, h
}

// packRecoverySkyline 职责：以原货架装箱的长宽为上界，将闭合块放在已放模块的最低可用轮廓。
// 使用：宽度只扫描原货架试过的区间。边界：只有同样满足形状、最长边和严格更小面积时才替换，几何终检失败仍会触发旧组。
// 逻辑流：1. 取得原外框 => 2. 按高度和面积加权高度分别回填 => 3. 复核塔距与整厂形状后比较。
func packRecoverySkyline(ctx context.Context, original *surfacePackAttempt, sizes []surfaceBlockSize, shape *LayoutShapePolicy, start, step int, fits func(surfacePackPlacement, []surfacePackPlacement) bool) *surfacePackAttempt {
	if original == nil || len(sizes) < 2 || len(original.blocks) != len(sizes) || shape == nil || start <= 0 || step <= 0 {
		return original
	}
	width, height := recoverySkylineExtent(original.blocks, sizes)
	if width < start || height < 1 {
		return original
	}
	order := make([]int, len(sizes))
	best := original
	bestArea := width * height
	baselineCost := layoutShapeCost(shape.PreferredAspect, float64(bestArea), float64(max(width, height))/float64(min(width, height)))
	// 除按高度排序外，还按高度乘占地排序，让大块优先使用相邻等高段。
	// 仅复核两份整数排版，实体和线路只装配一次。相同排序不重复扫描。
	for _, weightByArea := range []bool{false, true} {
		less := func(i, j int) bool {
			a, b := sizes[i], sizes[j]
			if weightByArea {
				return int64(a.height)*int64(a.height)*int64(a.width) > int64(b.height)*int64(b.height)*int64(b.width)
			}
			return a.height > b.height
		}
		if weightByArea && sort.SliceIsSorted(order, func(i, j int) bool { return less(order[i], order[j]) }) {
			break
		}
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(i, j int) bool { return less(order[i], order[j]) })
		// 所有方案相对原外框限制最长边，合格后以面积择优，避免最初较窄的可行列锁死后续较矮方案。
		for trial := start; trial <= width; trial += step {
			if ctx.Err() != nil {
				return original
			}
			blocks := placeRecoverySkyline(ctx, order, sizes, trial, height, fits)
			if blocks == nil {
				continue
			}
			w, h := recoverySkylineExtent(blocks, sizes)
			aspect := float64(max(w, h)) / float64(min(w, h))
			estimate := layoutShapeCost(shape.PreferredAspect, float64(w*h), aspect)
			if w*h < bestArea && estimate <= baselineCost && aspect <= shape.MaxAspect {
				best = &surfacePackAttempt{blocks: blocks}
				bestArea = w * h
			}
		}
	}
	return best
}

// placeRecoverySkyline 职责：逐块寻找最低且靠西的可用位置。使用：整数矩形已由端点向外取整并包含末格。
// 边界：在有效宽度内按整数格核实真实塔距，不能穿入已占行列或越过塔间净距，失败不移动任何实体。
func placeRecoverySkyline(ctx context.Context, order []int, sizes []surfaceBlockSize, width, height int, fits func(surfacePackPlacement, []surfacePackPlacement) bool) []surfacePackedBlock {
	roof := make([]int, width)
	band := surfacePackedBand{high: height - 1, segments: (width + 4) / 5}
	placements := make([]surfacePackPlacement, 0, len(order))
	blocks := make([]surfacePackedBlock, len(sizes))
	for _, i := range order {
		if ctx.Err() != nil {
			return nil
		}
		size := sizes[i]
		var best surfacePackPlacement
		ok := false
		for x := 0; x+size.width <= width; x++ {
			y := 0
			for _, top := range roof[x : x+size.width] {
				y = max(y, top)
			}
			if y+size.height > height || ok && y >= best.y {
				continue
			}
			p := surfacePackPlacement{index: i, x: x, y: y, band: band}
			if fits(p, placements) {
				best, ok = p, true
				if y == 0 {
					break
				}
			}
		}
		if !ok {
			return nil
		}
		placements = append(placements, best)
		blocks[i] = surfacePackedBlock{x: best.x, y: best.y}
		for x := best.x; x < best.x+size.width; x++ {
			roof[x] = best.y + size.height
		}
	}
	return blocks
}

// recoverySkylineGrid 职责：普通工序塔自动选区在落位前也要考虑球面经向收缩。
// 使用：仅用于新回填候选的塔距预留。边界：不得放宽已有选区，原装箱和最终球面验收保持原口径。
func recoverySkylineGrid(ctx context.Context, metres float64) float64 {
	zone, _ := ctx.Value(densityLatitudeKey{}).(string)
	if zone != "" {
		return metres
	}
	return min(metres, stationFieldGridMetres(context.WithValue(ctx, densityLatitudeKey{}, "equator")))
}
