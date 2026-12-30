package build

// 文件职责：定位两个已装配的机架并连接增产剂供给。使用：合并上游条带并验证接续。边界：只调整相对位置，不改变配方。

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"

	"DysonSphereBox/helper/blueprint"
)

// placeSourceRacks 职责：尝试机架相对位置。使用：条带拼接。边界：提交首个通过球面几何核验的候选。
func (b *builder) placeSourceRacks(ctx context.Context, a, c stripSourceRack, item int, rate materialRate, limit int) (stripUnit, error) {
	type option struct {
		x, y           float64
		turn, area     int
		coaterDistance float64
	}
	var options []option
	lo, hi := bounds(a.unit.entities)
	shape, err := b.connectedBlockShape(ctx, &transportRow{}, a.unit.entities)
	if err != nil {
		return stripUnit{}, err
	}
	index := &packingIndex{}
	index.register(shape, 0, 0)
	var contours [4]packingContour
	for turn := range 4 {
		contours[turn], err = b.connectedBlockShape(ctx, &transportRow{}, c.unit.entities)
		if err != nil {
			return stripUnit{}, err
		}
		cl, ch := bounds(c.unit.entities)
		for x := math.Floor(lo.x-ch.x) - 2.; x <= math.Ceil(hi.x-cl.x)+2.; x += .5 {
			for y := math.Floor(lo.y-ch.y) - 2.; y <= math.Ceil(hi.y-cl.y)+2.; y += .5 {
				w := math.Ceil(max(hi.x, ch.x+x)-min(lo.x, cl.x+x)) + 1
				h := math.Ceil(max(hi.y, ch.y+y)-min(lo.y, cl.y+y)) + 1
				if w*h >= float64(limit) || max(w, h) > 2.5*min(w, h) {
					continue
				}
				ca, cc := a.line.coaters[0].a, c.line.coaters[0].a
				options = append(options, option{x, y, turn, int(w * h), math.Abs(ca.x-cc.x-x) + math.Abs(ca.y-cc.y-y)})
			}
		}
		rotatePlacedQuarter(c.unit.entities, 1)
	}
	sort.SliceStable(options, func(i, j int) bool {
		p, q := options[i], options[j]
		if p.area != q.area {
			return p.area < q.area
		}
		if (p.turn == 0) != (q.turn == 0) {
			return p.turn == 0
		}
		return p.coaterDistance < q.coaterDistance
	})
	var firstFailure error
	var bestPose option
	var bestDose []vector
	bestArea := limit
	checked := 0
	for _, p := range options {
		if err := ctx.Err(); err != nil {
			return stripUnit{}, err
		}
		if p.area >= bestArea || checked >= 90 {
			break
		}
		if !index.fits(ctx, contours[p.turn], p.x, p.y) {
			continue
		}
		checked++
		rotatePlacedQuarter(c.unit.entities, p.turn)
		shift(c.unit.entities, p.x, p.y, 0)
		b.all = append(slices.Clone(a.unit.entities), c.unit.entities...)
		b.owner = -1
		dose, err := b.joinStripDose(ctx, a.line.coaters[0], c.line.coaters[0], p.turn, bestArea, append(slices.Clone(a.unit.ports), c.unit.ports...))
		if firstFailure == nil && err != nil {
			firstFailure = err
		}
		if len(dose) != 0 {
			bestPose, bestDose, bestArea = p, dose, stripSourceArea(b.all)
		}
		shift(c.unit.entities, -p.x, -p.y, 0)
		rotatePlacedQuarter(c.unit.entities, (4-p.turn)%4)
	}
	if len(bestDose) == 0 {
		return stripUnit{}, stripSourceError(fmt.Sprintf("无更紧的实际接驳净空，首个校验结果 %v", firstFailure))
	}
	rotatePlacedQuarter(c.unit.entities, bestPose.turn)
	shift(c.unit.entities, bestPose.x, bestPose.y, 0)
	b.all = append(slices.Clone(a.unit.entities), c.unit.entities...)
	dose := b.byPath(bestDose)
	dose[0].record.Parameters = []int32{int32(item), beltRateLabel(rate)}
	ports := append(slices.Clone(a.unit.ports), c.unit.ports...)
	ports = append(ports, stripPort{owner: a.unit.ports[0].owner, item: item, input: true, rate: rate, tip: dose[0], inner: dose[1]})
	l, _ := bounds(b.all)
	shift(b.all, -l.x, -l.y, 0)
	return stripUnit{entities: b.all, ports: ports}, nil
}

func stripSourceArea(entities []*placed) int {
	l, h := bounds(entities)
	return int(math.Ceil(h.x-l.x-1e-7)+1) * int(math.Ceil(h.y-l.y-1e-7)+1)
}

// joinStripDose connects both original addon slots across a single dose belt.
// The first pair of nodes is an ordinary ground-level route entry.
func (b *builder) joinStripDose(ctx context.Context, a, c *placed, turn, limit int, ports []stripPort) ([]vector, error) {
	first := vector{a.a.x - 1, a.a.y, 1}
	offset := denseRotateVector(vector{x: -1}, turn)
	second := vector{c.a.x + offset.x, c.a.y + offset.y, 1}
	axis := denseRotateVector(vector{y: 1}, turn)
	tt := []struct{ p, d vector }{{first, vector{y: 1}}, {second, axis}}
	base := len(b.all)
	var failure error
	var best []vector
	for order := range 2 {
		from, to := tt[order], tt[1-order]
		for _, d := range []float64{1, -1} {
			for _, e := range []float64{1, -1} {
				lead := vector{from.p.x - d*from.d.x, from.p.y - d*from.d.y, 1}
				ground := vector{from.p.x - 2*d*from.d.x, from.p.y - 2*d*from.d.y, 0}
				entry := vector{from.p.x - 3*d*from.d.x, from.p.y - 3*d*from.d.y, 0}
				exit := vector{from.p.x + d*from.d.x, from.p.y + d*from.d.y, 1}
				tip := vector{to.p.x - e*to.d.x, to.p.y - e*to.d.y, 1}
				ways := [][]vector{
					{entry, ground, lead, from.p, exit, vector{exit.x, tip.y, 1}, tip, to.p},
					{entry, ground, lead, from.p, exit, vector{tip.x, exit.y, 1}, tip, to.p},
					{entry, ground, lead, from.p, exit, tip, to.p},
				}
				// A brief higher run can clear intermediate machines without
				// increasing the horizontal area. Hosts still use their original altitude.
				highA := vector{exit.x + d*from.d.x, exit.y + d*from.d.y, 2}
				highB := vector{tip.x - e*to.d.x, tip.y - e*to.d.y, 2}
				ways = append(ways, []vector{entry, ground, lead, from.p, exit, highA, highB, tip, to.p})
				for _, way := range ways {
					b.all = b.all[:base]
					path := stripDosePoints(way)
					if len(path) < 5 {
						continue
					}
					dose := b.byPath(path)
					area := stripSourceArea(b.all)
					if area >= limit {
						continue
					}
					allPorts := append(slices.Clone(ports), stripPort{input: true, tip: dose[0], inner: dose[1]})
					if err := validateStripSourceContinuation(ctx, b, allPorts); err == nil {
						best, limit = path, area
					} else if failure == nil {
						failure = err
					}
				}
			}
		}
	}
	b.all = b.all[:base]
	if len(best) > 0 {
		b.byPath(best)
	}
	return best, failure
}

func stripDosePoints(way []vector) []vector {
	result := []vector{way[0]}
	for i := 1; i < len(way); i++ {
		a, c := way[i-1], way[i]
		if flySamePoint(a, c) {
			continue
		}
		n := max(1, int(math.Ceil(math.Hypot(c.x-a.x, c.y-a.y)/1.55)))
		for k := 1; k <= n; k++ {
			f := float64(k) / float64(n)
			node := vector{a.x + f*(c.x-a.x), a.y + f*(c.y-a.y), a.z + f*(c.z-a.z)}
			for _, old := range result {
				if flySamePoint(node, old) {
					return nil
				}
			}
			result = append(result, node)
		}
	}
	return result
}

// Check one more real straight ground segment beyond each exposed endpoint.
// Those neighboring positions stay available to the parent layout.
func validateStripSourceContinuation(ctx context.Context, b *builder, ports []stripPort) error {
	type endpoint struct {
		tip, next *placed
		slot      int8
	}
	base := len(b.all)
	var restore []endpoint
	defer func() {
		for _, p := range restore {
			p.tip.output, p.tip.record.OutputToSlot = p.next, p.slot
		}
		b.all = b.all[:base]
	}()
	for _, p := range ports {
		tip, inner := p.tip, p.inner
		if tip == nil || inner == nil || tip.a.z != 0 || inner.a.z != 0 ||
			p.input && tip.output != inner || !p.input && (inner.output != tip || tip.output != nil) {
			return stripSourceError("外口的真实带向不符")
		}
		dx, dy := tip.a.x-inner.a.x, tip.a.y-inner.a.y
		distance := math.Hypot(dx, dy)
		if distance < 1e-6 {
			return stripSourceError("外口缺少可延伸方向")
		}
		probe := b.make(2000+b.setting.BeltLv, tip.a.x+dx/distance, tip.a.y+dy/distance, 0)
		if p.input {
			connect(probe, tip)
		} else {
			restore = append(restore, endpoint{tip, tip.output, tip.record.OutputToSlot})
			connect(tip, probe)
		}
	}
	return validateStripSourceGeometry(ctx, b)
}

func validateStripSourceGeometry(ctx context.Context, b *builder) error {
	rs, _, _, err := b.records()
	if err != nil {
		return err
	}
	lo, hi := bounds(b.all)
	w, h := int(math.Ceil(hi.x-lo.x))+1, int(math.Ceil(hi.y-lo.y))+1
	for i := range rs {
		rs[i].AreaIndex = 0
		rs[i].LocalOffset.X -= float32(lo.x)
		rs[i].LocalOffset.Y -= float32(lo.y)
		rs[i].LocalOffset2.X -= float32(lo.x)
		rs[i].LocalOffset2.Y -= float32(lo.y)
	}
	encoding := &surfaceEncoding{areas: []blueprint.Area{{Index: 0, ParentIndex: -1, AreaSegments: 200, Width: int16(w), Height: int16(h)}},
		plan: makeSurfacePlan("explicitTropic", 200, 0, -h/2, w, h)}
	for _, kind := range []RuleKind{RuleReferences, RulePastedSlots, RuleBeltDistance, RuleStaticColliders, RuleBeltCrossings, RuleBeltBuildingOccupancy, RuleInserterGeometry} {
		if _, err := executePlanetRule(ctx, kind, Request{}, encoding, rs); err != nil {
			return err
		}
	}
	return nil
}
