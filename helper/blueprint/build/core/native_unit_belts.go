package build

// 文件职责：在原生单元候选纬度处提前验证普通带段与建筑附加通道。
// 使用：球面装箱的纬向搜索；边界：只核对同单元已连接的真实带，不推测未来跨单元线路，失败继续搜索其它合法位置。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"context"
)

// nativeUnitBelts 职责：保存刚性单元的局部连接和本次投影；使用：连续换纬时只更新坐标；边界：只在单个单元的装箱循环内使用，不跨重采样或候选共享。
type nativeUnitBelts struct {
	indices   map[*placed]int32
	entities  []*placed
	records   []blueprint.Building
	positions []vector
	lifted    []placement.Vector
}

// newNativeUnitBelts 职责：按首次出现顺序建立单元内部的连接表；使用：首次试排前；边界：忽略外部连接，保留重复引用的原有编号。
func newNativeUnitBelts(unit denseSpatialUnit) *nativeUnitBelts {
	indices := make(map[*placed]int32, len(unit.entities))
	entities := make([]*placed, 0, len(unit.entities))
	for _, entity := range unit.entities {
		if _, exists := indices[entity]; !exists {
			indices[entity] = int32(len(entities))
			entities = append(entities, entity)
		}
	}
	records := make([]blueprint.Building, len(entities))
	for i, entity := range entities {
		r := entity.record
		r.Index = int32(i)
		r.AreaIndex = 0
		r.InputObjIdx, r.OutputObjIdx = -1, -1
		if previous, ok := indices[entity.input]; ok {
			r.InputObjIdx = previous
		}
		if next, ok := indices[entity.output]; ok {
			r.OutputObjIdx = next
		}
		records[i] = r
	}
	return &nativeUnitBelts{indices: indices, entities: entities, records: records, positions: make([]vector, len(entities)), lifted: make([]placement.Vector, len(entities))}
}

// project 职责：为本纬度的占位和预检共用一次原生投影；使用：每次单元变换后调用；边界：原点和带节点分别保存，取消后不读取部分更新的结果。
func (belts *nativeUnitBelts) project(ctx context.Context, frame *densePolarFrame) error {
	for i, entity := range belts.entities {
		if err := ctx.Err(); err != nil {
			return err
		}
		a := entity.a
		belts.records[i].LocalOffset = blueprint.Point{X: float32(a.x), Y: float32(a.y), Z: float32(a.z)}
		world := frame.world(a, 0)
		belts.positions[i] = vector{world[0], world[1], world[2]}
		if surfaceIsBelt(entity.record.ItemID) {
			belts.lifted[i] = world.Add(surfaceUnit(world).Scale(.2))
		}
	}
	return nil
}

// validate 职责：按当前候选纬度复用普通带交叉及附加通道规则；使用：单元装箱的动态预检；边界：只检查已存在连接，失败交给搜索继续换位。
func (belts *nativeUnitBelts) validate(ctx context.Context) error {
	records, positions := belts.records, belts.positions
	encoding := &surfaceEncoding{}
	if err := encoding.validateBeltCrossingsAtWorld(ctx, records, positions); err != nil {
		return err
	}
	if len(records) == 0 {
		return nil
	}
	encoding.positionSnapshot = &surfacePositionSnapshot{firstRecord: &records[0], count: len(records), first: positions}
	return encoding.validateBeltBuildingOccupancy(ctx, records)
}
