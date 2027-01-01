package build

// 文件职责：在制造模板换锚时重新核对上一处带侵盒。只有当前位置的节点球、胶囊和连接规则都不允许时才提前退件。

import (
	"context"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

type planetBeltConflictKey struct{}

type beltTopology struct {
	index, input, output int32
	item                 int16
}

// PlanetThroughBeltContact 只记录整星终检命中的连续带和建筑在记录切片中的位置。
// Input 使用按带出口顺序反填后的实接上游，不能用原记录的输入编号代替。
type PlanetThroughBeltContact struct {
	Belt, Building, Input, Output int
	Found                         bool
}

// PlanetBeltConflict 只供一个制造模块的串行试摆使用。Rechecked 表示本次在新锚点查实了同一对冲突。
type PlanetBeltConflict struct {
	// Contact 非空时仅收集一次整星碰撞，不复制全图连接或用于离锚复查。
	Contact                       *PlanetThroughBeltContact
	topology                      []beltTopology
	belt, building, input, output int
	effectiveInput                int32
	through                       bool
	Rechecked                     bool
}

// WithPlanetBeltConflict 让同一试摆游标保留带与建筑的退件，供下一锚按原版坐标重测。
func WithPlanetBeltConflict(ctx context.Context, witness *PlanetBeltConflict) context.Context {
	return context.WithValue(ctx, planetBeltConflictKey{}, witness)
}

func (w *PlanetBeltConflict) remember(original []blueprint.Building, belt, building, input, output int, effectiveInput int32, through bool) {
	if w.Contact != nil {
		if through && original[building].RecipeID > 0 {
			*w.Contact = PlanetThroughBeltContact{Belt: belt, Building: building, Input: input, Output: output, Found: true}
		}
		return
	}
	switch original[building].ItemID {
	case 2020, 2030, 2313, 2201:
		// 分流器、监测器和喷涂机的豁免依赖落点。电杆还能在另一处静态撞对的修复中移位。
		return
	}
	if cap(w.topology) < len(original) {
		w.topology = make([]beltTopology, len(original))
	}
	w.topology = w.topology[:len(original)]
	for i := range original {
		b := &original[i]
		w.topology[i] = beltTopology{b.Index, b.InputObjIdx, b.OutputObjIdx, b.ItemID}
	}
	w.belt, w.building, w.input, w.output = belt, building, input, output
	w.effectiveInput, w.through = effectiveInput, through
}

// recheck 仅在逐项确认带连接图完全相同时沿用先前的三跳不相连结论。四个端点、朝向和建造盒始终按新锚重算。
func (w *PlanetBeltConflict) recheck(encoding *surfaceEncoding, records []blueprint.Building) error {
	if len(w.topology) == 0 || len(records) != len(w.topology) {
		return nil
	}
	for i := range records {
		b := &records[i]
		if w.topology[i] != (beltTopology{b.Index, b.InputObjIdx, b.OutputObjIdx, b.ItemID}) {
			return nil
		}
	}
	pair := [4]blueprint.Building{records[w.belt], records[w.building]}
	points := pair[:2]
	if w.through {
		pair[2], pair[3] = records[w.input], records[w.output]
		points = pair[:]
	}
	at, err := encoding.surfaceWorldPositionsFor(points, false)
	if err != nil {
		return nil
	}
	vectorAt := func(i int) placement.Vector { return placement.Vector{at[i].x, at[i].y, at[i].z} }
	point := vectorAt(0)
	before, after := point, point
	if w.through {
		before, after = vectorAt(2), vectorAt(3)
	}
	probe := encoding.beltNodeProbe(point, before, after, w.through)
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return nil
	}
	building := &pair[1]
	shapes, err := catalog.Shapes(building.ItemID, building.ModelIndex)
	if err != nil {
		return nil
	}
	for _, shape := range shapes {
		box, err := encoding.colliderBox(at[1], building.Yaw, shape)
		if err == nil && probe.overlapsBox(box) {
			w.Rechecked = true
			pair[0].InputObjIdx = w.effectiveInput
			return surfaceBeltCollision(&pair[0], building)
		}
	}
	return nil
}
