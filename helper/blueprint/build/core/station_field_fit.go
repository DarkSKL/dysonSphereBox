package build

// 文件职责：把塔距造成的外缘空位分给同塔的另一侧，在建造传送带之前一次确定每条生产排的台数与朝向。
// 使用：单工序、每塔四排的闭合塔组。边界：不得增加塔数或生产机器，两侧分别保留满负荷运力。

import (
	"context"
	"math"
	"slices"
)

// stationFieldTile 职责：记录塔和四排机器的相对布局。使用：按东南、东北、西北、西南顺序装配。边界：不跨塔共用物流。
type stationFieldTile struct {
	// center 在实际塔体中心，和两侧长度无关。
	center vector
	// rows 用整数记录每条独立进料带服务的台数。
	rows [4]int
}

// stationFieldProfile 职责：把真实轨道间距转换为单侧半宽。使用：内侧机列先铺满，余数只调外侧。边界：料带末端和机排取较大者。
type stationFieldProfile struct {
	// reach[n] 包含第 n 台机器的占地、尾部锚点和列间净空。
	reach []float64
	// height 含两条边带和单元间的间距。
	height float64
}

// profile 职责：推导单元外框上限。使用：与实际建造共用列坐标。边界：整格机器额外为供电预留一格。
func (s stationBankRail) profile(conf geometry, limit int) stationFieldProfile {
	slot, gap := 2., 1.
	if s.halfGrid {
		slot, gap = 1, 0
	}
	end := denseStationOuter(vector{}, 10).x + max(math.Floor(conf.Left+conf.Start)+1, conf.Start+slot) + .5 + gap
	p := stationFieldProfile{
		height: 2*(conf.Top+conf.Bottom+2-2*s.inset) + 1,
		reach:  make([]float64, limit+1),
	}
	for i := 1; i <= limit; i++ {
		p.reach[i] = end + s.column(i-1)
	}
	return p
}

// stationMarginStep 职责：表示外侧下一对可移走的机器。使用：只记录该方向尚有的最外占地。边界：不选择最后一对机器。
type stationMarginStep struct {
	// index 是同步缩短的两条生产行所属塔组。
	index int
	// edge 是缩排前距基准的最大外伸。
	edge float64
}

// marginSteps 职责：精确求出减少任意对机器后仍需的左右外伸。使用：按最外侧到内侧依次缩短，覆盖偶数和奇数空缺。
// 边界：每排最少一台，碰到无法再缩的最外排即停止，保留本状态作为可达上界。
func (p stationFieldProfile) marginSteps(xs []float64, budget int) []stationMarginStep {
	lengths := make([]int, len(xs))
	for i := range lengths {
		lengths[i] = len(p.reach) - 1
	}
	choices := make([]stationMarginStep, 0, budget+1)
	for len(choices) <= budget {
		best := stationMarginStep{edge: math.Inf(-1)}
		for i, x := range xs {
			extent := x + p.reach[lengths[i]]
			if extent > best.edge {
				best = stationMarginStep{i, extent}
			}
		}
		choices = append(choices, best)
		if lengths[best.index] <= 1 {
			break
		}
		lengths[best.index]--
	}
	return choices
}

// stationFieldCut 职责：保存一次可实现的错位装箱。使用：只对入选的轮廓生成整塔明细。边界：两端缩短量共同受全厂余数限制。
type stationFieldCut struct {
	// counts、starts 给出各排实际列数和首个塔的横坐标。
	counts []int
	starts []float64
	// step、span 给出排距与同排相邻塔距。
	step, span float64
	// left 和 right 记录各排朝外的机列需要成对削减的次数。
	left, right []stationMarginStep
	// area、aspect 分别用于择优及平局比较。
	area, aspect float64
}

// materialize 职责：把最佳轮廓一次性还原成真实四排。使用：零基行列序。边界：剩余奇数空缺只影响一台，不能创造空排。
func (cut stationFieldCut) materialize(count, limit, spare int, originY float64) []stationFieldTile {
	if len(cut.counts) == 0 {
		return nil
	}
	tiles := make([]stationFieldTile, 0, count)
	start := make([]int, len(cut.counts))
	for y, n := range cut.counts {
		start[y] = len(tiles)
		for x := 0; x < n; x++ {
			tiles = append(tiles, stationFieldTile{
				center: vector{x: cut.starts[y] + float64(x)*cut.span, y: originY + float64(y)*cut.step},
				rows:   [4]int{limit, limit, limit, limit},
			})
		}
	}
	for _, s := range cut.left {
		r := &tiles[start[s.index]].rows
		r[2]--
		r[3]--
	}
	for _, s := range cut.right {
		r := &tiles[start[s.index]+cut.counts[s.index]-1].rows
		r[0]--
		r[1]--
	}
	for n := spare - 2*(len(cut.left)+len(cut.right)); n > 0; n-- {
		i, k := 0, 0
		for j, block := range tiles {
			for row, x := range block.rows {
				if x > tiles[i].rows[k] {
					i, k = j, row
				}
			}
		}
		if tiles[i].rows[k] <= 1 {
			return nil
		}
		tiles[i].rows[k]--
	}
	return tiles
}

// fitStationField 职责：用机器余数消除因相邻塔避让留下的阶梯外沿。使用：求最小同纬带矩形。边界：只在给定形状、纬带和实际净距内搜索。
// 逻辑流：1. 由塔距求错位周期和排距 => 2. 分别计算两侧每种缩排量的外沿 => 3. 以整厂机器数为约束合并两侧，选面积最小的可行矩形。
func (p stationFieldProfile) fitStationField(ctx context.Context, count, spare int, station int16, shape LayoutShapePolicy, padding float64) []stationFieldTile {
	limit := len(p.reach) - 1
	if count < 2 || limit < 0 || spare < 0 || spare > 0 && (limit < 2 || spare >= 4*limit) || !finitePositive(p.height) || p.height < 1 || !finitePositive(p.reach[limit]) || !finitePositive(padding) {
		return nil
	}
	aligned := math.Ceil(math.Sqrt(float64(surfaceStationDistanceLimit(station, station))) / planarGridLength)
	heightLimit := 0.
	for _, band := range surfaceLatitudeBands(defaultSurfaceGridSegment) {
		if band.low <= 0 && band.high >= 0 {
			heightLimit = denseLatitudeHeightLimit(ctx, float64(band.high-band.low+1)) - aligned - p.height
			break
		}
	}
	pitch := aligned + padding
	best := stationFieldCut{area: math.Inf(1)}
	for halfSteps := 0; halfSteps <= 4; halfSteps++ {
		step := p.height + .5*float64(halfSteps)
		period := max(1, int(math.Ceil(aligned/step)))
		offset := math.Ceil(math.Sqrt(max(0, pitch*pitch-step*step)))
		span := max(2*p.reach[limit], pitch, float64(period)*offset)
		for rows := 1; rows <= count; rows++ {
			h := float64(rows-1)*step + p.height
			if h > heightLimit {
				break
			}
			if ctx.Err() != nil {
				return nil
			}
			counts := staggeredStationRows(count, rows, period)
			for first := 0; first < period; first++ {
				// 列数不足一整排时，优先把完整列留给向右错位小的排。
				if count%rows != 0 && first != 0 {
					break
				}
				starts := make([]float64, rows)
				ends := make([]float64, rows)
				for r, n := range counts {
					x := offset * float64((r+first)%period)
					starts[r] = -x
					ends[r] = x + float64(n-1)*span
				}
				left, right := p.marginSteps(starts, spare/2), p.marginSteps(ends, spare/2)
				for i, l := range left {
					j := min(len(right)-1, spare/2-i)
					w := l.edge + right[j].edge
					aspect := max(w, h) / min(w, h)
					cost := w * h
					if aspect > shape.MaxAspect || cost > best.area || cost == best.area && math.Abs(aspect-shape.PreferredAspect) >= math.Abs(best.aspect-shape.PreferredAspect) {
						continue
					}
					base := slices.Clone(starts)
					for k := range base {
						base[k] = l.edge - base[k]
					}
					best = stationFieldCut{counts: counts, starts: base, step: step, span: span, left: left[:i], right: right[:j], area: cost, aspect: aspect}
				}
			}
		}
	}
	return best.materialize(count, limit, spare, p.height/2)
}
