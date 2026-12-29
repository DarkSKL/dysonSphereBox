package build

// 文件职责：为局部投影过近的密铺带段搜索小范围、等件数的错位方案。
// 使用：只处理完整验收后仍有近邻提示的图。边界：不动分流点、速率标记、外口、爪端、跨区接头和其他建筑，最终仍需全量球面验证。

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
)

// beltAdjustment 职责：冻结一个带段的原位置和建议位置。使用：同一成品的独立精修。边界：不携带改线或高度变化。
type beltAdjustment struct {
	index         int
	before, after blueprint.Point
}

// clearanceSearch 职责：维护一次局部试排的私有坐标与固定拓扑。使用：按当前近邻逐对试移。边界：不得改动获选图的记录。
type clearanceSearch struct {
	records []blueprint.Building
	points  []vector
	links   *surfaceRecordLinks
	enabled []bool
	areas   map[int8]blueprint.Area
	// stretch 职责：允许直轨吸收相邻带节超限余量。使用：原方案失效或生成备选时开启。边界：不改变转角和垂直带的刚性约束。
	stretch bool
}

// clearancePoint 职责：转换局部格为标称米。使用：仅作局部投影预估。边界：不用于判断球面粘贴。
func clearancePoint(p blueprint.Point) vector {
	const grid = 2 * math.Pi / 5
	return vector{float64(p.X) * grid, float64(p.Y) * grid, float64(p.Z) * 4 / 3}
}

// clearanceDistance 职责：计算节点间欧氏距离。使用：近邻和带长打分。边界：输入已经换算为米。
func clearanceDistance(p, q vector) float64 {
	x, y, z := p.x-q.x, p.y-q.y, p.z-q.z
	return math.Sqrt(x*x + y*y + z*z)
}

// clearanceBend 职责：检查试移后单节的距离和坡度。使用：在真实球面复核前排除显著退步。边界：不增加原先没有的陡坡。
func clearanceBend(old, next, adj vector) bool {
	d := clearanceDistance(next, adj)
	dz := math.Abs(next.z - adj.z)
	return d >= .40 && d <= 2.26 && (dz <= .60*d || dz > .60*clearanceDistance(old, adj))
}

// newClearanceSearch 职责：标记仅连接前后各一节带的可移动节点。使用：有近邻告警的完整密铺候选。边界：无外部资料时不推断可移动端点。
func newClearanceSearch(doc blueprint.Document, logistics *LogisticsSummary) *clearanceSearch {
	return newClearanceMask(doc, logistics, -1)
}

// newClearanceMask 职责：排除外口、取放点和跨区连接。使用：仅对待核实的一个纯图标单独复用同套排除条件。边界：正常试排不移动任意标记。
func newClearanceMask(doc blueprint.Document, logistics *LogisticsSummary, icon int) *clearanceSearch {
	records := slices.Clone(doc.Buildings)
	n := len(records)
	s := &clearanceSearch{records: records, points: make([]vector, n), links: new(surfaceEncoding).recordLinks(records), enabled: make([]bool, n), areas: map[int8]blueprint.Area{}}
	for _, a := range doc.Areas {
		s.areas[a.Index] = a
	}
	incoming := make([]int, n)
	for i, b := range records {
		if int(b.Index) != i {
			return nil
		}
		s.points[i] = clearancePoint(b.LocalOffset)
		s.enabled[i] = surfaceIsBelt(b.ItemID) && b.InputObjIdx < 0 && b.OutputObjIdx >= 0 && (len(b.Parameters) == 0 || i == icon) && b.LocalOffset == b.LocalOffset2
	}
	for _, b := range records {
		if j, ok := s.links.Lookup(b.InputObjIdx); ok {
			s.enabled[j] = false
		}
		if j, ok := s.links.Lookup(b.OutputObjIdx); ok {
			if surfaceIsBelt(b.ItemID) {
				incoming[j]++
			} else {
				s.enabled[j] = false
			}
		}
	}
	for _, p := range logistics.ExternalPorts {
		if p.BuildingIndex >= 0 && p.BuildingIndex < n {
			s.enabled[p.BuildingIndex] = false
		}
	}
	for i, b := range records {
		if !s.enabled[i] {
			continue
		}
		a, ok := s.links.Lookup(s.links.incoming[i])
		z, valid := s.links.Lookup(b.OutputObjIdx)
		s.enabled[i] = incoming[i] == 1 && ok && valid && surfaceIsBelt(records[a].ItemID) && surfaceIsBelt(records[z].ItemID) && records[a].AreaIndex == b.AreaIndex && records[z].AreaIndex == b.AreaIndex
	}
	return s
}

// clearanceInside 职责：避免因错位扩大区域记录的占地。使用：逐轴检查候选点。边界：原来已在局部包络外的轴只能保持不变。
func clearanceInside(next, original float32, size int16) bool {
	return next == original || original >= 0 && original <= float32(size-1) && next >= 0 && next <= float32(size-1)
}

// clearanceRail 职责：找出前后带节共同占用的直轨。使用：同档错位只能沿已有轨道调节节距。
// 边界：弯头、回头、竖直、未对齐或方向不确定的点保持不动，不向旁边的轨道试移。
func clearanceRail(a, b, c vector) vector {
	if conveyorSkew(a, b) > 0 || conveyorSkew(b, c) > 0 {
		return vector{}
	}
	dir := conveyorTangent(b.x-a.x, b.y-a.y)
	if dir != conveyorTangent(c.x-b.x, c.y-b.y) {
		return vector{}
	}
	return dir
}

// pick 职责：沿原直轨比较带距、总长和移动量。使用：第一轮优先平顺，备用方向更远离机器。边界：保持同区同高度，单点水平位移最多半格。
func (s *clearanceSearch) pick(u, v int, alternate bool) (beltAdjustment, bool) {
	best := math.Inf(1)
	var choice beltAdjustment
	for _, pair := range [][2]int{{u, v}, {v, u}} {
		i, j := pair[0], pair[1]
		if !s.enabled[i] {
			continue
		}
		r := s.records[i]
		area := s.areas[r.AreaIndex]
		a, z := s.points[s.links.incoming[i]], s.points[r.OutputObjIdx]
		old := s.points[i]
		length := clearanceDistance(a, old) + clearanceDistance(z, old)
		axis := clearanceRail(a, old, z)
		if axis == (vector{}) {
			continue
		}
		bound := 4
		if len(s.areas) > 1 {
			bound = 2
		}
		for shift := -bound; shift <= bound; shift++ {
			if shift == 0 {
				continue
			}
			d := float64(shift) / 8
			delta := math.Abs(d)
			p := r.LocalOffset
			p.X += float32(d * axis.x)
			p.Y += float32(d * axis.y)
			// 跨纬带蓝图可能按主区域原点记坐标，局部 Y 并不一定在 [0, Height)。
			// 这种情况只允许沿同一纬线在原有经度包络内试移，跨区图再限为四分之一格。
			if !clearanceInside(p.X, r.LocalOffset.X, area.Width) || !clearanceInside(p.Y, r.LocalOffset.Y, area.Height) {
				continue
			}
			next := clearancePoint(p)
			if clearanceRail(a, next, z) != axis || !clearanceBend(old, next, a) || !clearanceBend(old, next, z) {
				continue
			}
			extra := clearanceDistance(a, next) + clearanceDistance(z, next) - length
			if extra > .20 {
				continue
			}
			s.points[i] = next
			gap := clearanceDistance(denseBeltMergePoint(i, s.records, s.points, s.links), denseBeltMergePoint(j, s.records, s.points, s.links))
			s.points[i] = old
			raw := clearanceDistance(next, s.points[j])
			if gap < .24 || len(s.areas) == 1 && gap < .30 || raw < .30 {
				continue
			}
			score := .5*delta + .55*extra + 2*max(0., .45-gap) + max(0., .47-raw)
			if score >= best {
				continue
			}
			s.points[i] = next
			projected := denseBeltPositionKeys(denseBeltMergePoint(i, s.records, s.points, s.links))
			free := true
			nearest := 3.
			for k, pt := range s.points {
				if i == k || s.records[k].AreaIndex != r.AreaIndex {
					continue
				}
				if surfaceIsBelt(s.records[k].ItemID) {
					dist := clearanceDistance(next, pt)
					if dist < .285 {
						free = false
						break
					}
					if dist < 1.9 && r.ModelIndex == s.records[k].ModelIndex {
						other := denseBeltPositionKeys(denseBeltMergePoint(k, s.records, s.points, s.links))
						if other[0] == projected[0] || other[1] == projected[1] {
							free = false
							break
						}
					}
				} else if alternate && s.records[k].ItemID == 2020 {
					score += 6 * max(0., 2.6-clearanceDistance(next, pt))
				} else if alternate && s.records[k].RecipeID > 0 {
					nearest = min(nearest, clearanceDistance(next, pt))
				}
			}
			s.points[i] = old
			score += 3 * (3 - nearest)
			if free && score < best {
				best = score
				choice = beltAdjustment{i, r.LocalOffset, p}
			}
		}
	}
	return choice, !math.IsInf(best, 1)
}

// planBeltClearance 职责：为完整近邻集选择等件数、等拓扑的局部试排。使用：小图优先复用原直轨调距，其余沿相切轨道整体移动。边界：一处无法消除即放弃提案，验收仍依赖全图硬规则。
func planBeltClearance(ctx context.Context, doc blueprint.Document, summary *LogisticsSummary, alternate, large bool) []beltAdjustment {
	if summary == nil || !summary.Metrics.localBeltRisk || ctx.Err() != nil {
		return nil
	}
	if len(doc.Buildings) <= 20000 {
		if v := planStraightClearance(ctx, doc, summary, alternate); len(v) > 0 {
			if !large || straightClearanceSafe(ctx, doc, v) {
				return v
			}
			// 局部直轨已确定会穿越或折返，直接优先避开附近机身并沿原轴分摊伸缩。
			alternate = true
		}
	}
	if !large || ctx.Err() != nil {
		return nil
	}
	return planRailClearance(ctx, doc, summary, alternate)
}

// planStraightClearance 职责：逐次修复单个直轨节点。使用：保留小图原先有限调距次序。边界：有任一近邻无法处理时放弃整组。
func planStraightClearance(ctx context.Context, doc blueprint.Document, summary *LogisticsSummary, alternate bool) []beltAdjustment {
	s := newClearanceSearch(doc, summary)
	if s == nil {
		return nil
	}
	var moves []beltAdjustment
	for {
		a, b, found, err := denseLocalBeltPair(ctx, s.records, summary.Lanes)
		if err != nil {
			return nil
		}
		if !found {
			return moves
		}
		if len(moves) >= 6 {
			return nil
		}
		m, ok := s.pick(int(a), int(b), alternate)
		if !ok {
			return nil
		}
		i := m.index
		s.enabled[i] = false
		s.records[i].LocalOffset, s.records[i].LocalOffset2 = m.after, m.after
		s.points[i] = clearancePoint(m.after)
		moves = append(moves, m)
	}
}
