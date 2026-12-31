package build

// 文件职责：维护装配器的建筑区间、坐标和连接。使用：布局阶段创建建筑，编码前统一赋值。边界：保持双精度几何和原有装配顺序。

import (
	"context"
	"math"
	"strconv"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// checkGeneration 职责：统一把本次生成取消转换为可识别超时错误；使用：局部有界循环按固定间隔调用；边界：nil 上下文仅供独立几何调用，不改变服务层任务串行语义。
func (b *builder) checkGeneration(stage string) error {
	if b.generationCtx != nil && b.generationCtx.Err() != nil {
		return &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "蓝图生成已取消或超过总截止时间：" + stage}
	}
	return nil
}

// zoneRange 职责：记录分区建筑区间；使用：分区边界；边界：半开区间 [begin, end)。
type zoneRange struct {
	begin, end int
}

// surfaceBlockRange 职责：描述 builder.all 中一个可整体平移的产线块；使用：球面布局在多个 Area 间装箱；边界：块内连接保持，跨块连接需由收尾阶段单独处理。
type surfaceBlockRange struct {
	begin, end int
}

// newBuilder 职责：创建纯内存装配器；使用：Generate；边界：模型数据损坏时返回错误。
func newBuilder(s Setting) (*builder, error) {
	facts, err := loadAssemblyFacts()
	if err != nil {
		return nil, err
	}
	b := &builder{setting: s, models: facts.models, warnings: []string{}, coaterLinks: map[int][]*placed{}}
	return b, nil
}

// newCandidateBuilder 职责：为当前步骤建立独立局部几何探针并继承纯能力；使用：占地和真实容量测量；边界：不枚举完整生产候选，实体及物流证据独立初始化。
func (b *builder) newCandidateBuilder() (*builder, error) {
	candidate, err := newBuilder(b.setting)
	if err != nil {
		return nil, err
	}
	candidate.policy = b.policy
	candidate.preview = b.preview.fork()
	return candidate, nil
}

// make 职责：建立默认记录；使用：各类型建筑；边界：调用方负责合法原型，最终统一校验。
func (b *builder) make(id int, x, y, z float64) *placed {
	p := &placed{record: blueprint.Building{Num: -102, RecordLayout: "v2", ItemID: int16(id), ModelIndex: b.models[id], Yaw: 90, Yaw2: 90, OutputObjIdx: -1, InputObjIdx: -1, InputToSlot: 1}, a: vector{x, y, z}, b: vector{x, y, z}, owner: b.owner}
	b.all = append(b.all, p)
	return p
}

// connect 职责：连接有向带并设置待编号的默认输入槽；使用：路径装配；边界：多路汇流的独占输入槽由records统一分配，不写带到带的反向输入字段。
func connect(a, b *placed) { a.output = b; a.record.OutputToSlot = 1 }

// reverse 职责：反转原数组中的带方向；使用：输入/输出转换；边界：保持数组位置稳定。
func reverse(line []*placed) {
	for i, p := range line {
		p.record.Yaw = float32(math.Mod(float64(p.record.Yaw)+180, 360))
		p.record.Yaw2 = p.record.Yaw
		p.output = nil
		p.record.OutputToSlot = 0
		if i > 0 {
			p.output = line[i-1]
			p.record.OutputToSlot = 1
		}
	}
}

// straight 职责：创建整数格直线；使用：机器两侧带；边界：方向 0 保留 -90 原始约定。
func (b *builder) straight(x, y float64, count, direction int) []*placed {
	result := make([]*placed, 0, count)
	for i := 0; i < count; i++ {
		px, py := x, y
		switch direction {
		case 1:
			py += float64(i)
		case 2:
			px += float64(i)
		case 3:
			py -= float64(i)
		case 4:
			px -= float64(i)
		}
		p := b.make(2000+b.setting.BeltLv, px, py, 0)
		p.record.Yaw = float32((direction - 1) * 90)
		p.record.Yaw2 = p.record.Yaw
		if i > 0 {
			connect(result[i-1], p)
		}
		result = append(result, p)
	}
	return result
}

// byPath 职责：按几何点装配带；使用：路由和桥接；边界：路径须由上层验证，不跨层猜测。
func (b *builder) byPath(points []vector) []*placed {
	result := make([]*placed, 0, len(points))
	for _, v := range points {
		p := b.make(2000+b.setting.BeltLv, v.x, v.y, v.z)
		if len(result) > 0 {
			connect(result[len(result)-1], p)
		}
		result = append(result, p)
	}
	return result
}

// shift 职责：整体平移；使用：块合并；边界：两端坐标同时移动，连接引用不变。
func shift(all []*placed, x, y, z float64) {
	for _, p := range all {
		p.a.x += x
		p.a.y += y
		p.a.z += z
		p.b.x += x
		p.b.y += y
		p.b.z += z
	}
}

// footprint 职责：返回固定朝向的原型占地矩形；使用：合并范围及路由避让；边界：数值来自参考碰撞表，不代表游戏最终碰撞判定。
func footprint(id int16) (vector, vector) {
	switch id {
	case 2103, 2104:
		return vector{-3, -3, 0}, vector{3, 3, 0}
	case 2101, 2020:
		return vector{-2, -2, 0}, vector{2, 2, 0}
	}
	typ, _ := quant.MachineKind(int(id))
	switch typ {
	case 1:
		return vector{-1, -1, 0}, vector{1, 1, 0}
	case 2, 6:
		return vector{-2, -2, 0}, vector{2, 2, 0}
	case 3:
		return vector{-2, -1, 0}, vector{3, 1, 0}
	case 4:
		return vector{-3, -1, 0}, vector{3, 2, 0}
	case 5:
		return vector{-4, -2, 0}, vector{3, 2, 0}
	}
	return vector{}, vector{}
}

// bounds 职责：计算含建筑占地的块范围；使用：间距/限宽；边界：包含两端点和原型碰撞表，不替代游戏碰撞检查。
func bounds(all []*placed) (min, max vector) {
	min = vector{math.Inf(1), math.Inf(1), math.Inf(1)}
	max = vector{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, p := range all {
		lo, hi := placedFootprint(p)
		for _, v := range []vector{p.a, p.b, {p.a.x + lo.x, p.a.y + lo.y, p.a.z}, {p.a.x + hi.x, p.a.y + hi.y, p.a.z}} {
			min.x = math.Min(min.x, v.x)
			min.y = math.Min(min.y, v.y)
			min.z = math.Min(min.z, v.z)
			max.x = math.Max(max.x, v.x)
			max.y = math.Max(max.y, v.y)
			max.z = math.Max(max.z, v.z)
		}
	}
	return
}

// geometryRecord 职责：用相同精度写出实体的基础记录；使用：最终编号及局部几何试排；边界：实际连接由调用方按各自的记录域编号。
func (p *placed) geometryRecord(index int32) blueprint.Building {
	r := p.record
	r.Index = index
	r.LocalOffset = blueprint.Point{X: float32(p.a.x), Y: float32(p.a.y), Z: float32(p.a.z)}
	r.LocalOffset2 = blueprint.Point{X: float32(p.b.x), Y: float32(p.b.y), Z: float32(p.b.z)}
	return r
}

// records 职责：统一编号和转换；使用：编码前；边界：bindings 使用数组下标，连接使用独立记录索引。
func (b *builder) records() ([]blueprint.Building, []ProductionBinding, []int, error) {
	out := make([]blueprint.Building, len(b.all))
	indices := map[*placed]int{}
	bindings := map[int][]int{}
	machines := map[int][]int{}
	shared := []int{}
	for i, p := range b.all {
		if _, ok := indices[p]; ok {
			return nil, nil, nil, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "建筑指针重复"}
		}
		indices[p] = i
	}
	for i, p := range b.all {
		r := p.geometryRecord(int32(i))
		if (surfaceIsBelt(r.ItemID) && len(r.Parameters) >= 2 && r.Parameters[1] < 0) || (r.ItemID == 2030 && len(r.Parameters) > 2 && r.Parameters[2] < 0) {
			return nil, nil, nil, &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: "流量标记超过 int32 协议范围"}
		}
		if r.ModelIndex == 0 {
			return nil, nil, nil, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "未知建筑模型: " + strconv.Itoa(int(r.ItemID))}
		}
		if p.input != nil {
			index, ok := indices[p.input]
			if !ok {
				return nil, nil, nil, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "输入连接指向蓝图外部"}
			}
			r.InputObjIdx = int32(index)
		}
		if p.output != nil {
			index, ok := indices[p.output]
			if !ok {
				return nil, nil, nil, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "输出连接指向蓝图外部"}
			}
			r.OutputObjIdx = int32(index)
		}
		out[i] = r
		if p.owner < 0 {
			shared = append(shared, i)
		} else {
			bindings[p.owner] = append(bindings[p.owner], i)
			if r.RecipeID > 0 {
				machines[p.owner] = append(machines[p.owner], i)
			}
		}
	}
	if err := b.alignFlowMonitorDirections(context.Background(), nil, out, true); err != nil {
		return nil, nil, nil, err
	}
	if err := assignBeltInputSlots(out); err != nil {
		return nil, nil, nil, err
	}
	result := []ProductionBinding{}
	for owner := 0; owner < len(b.all); owner++ {
		if indices, ok := bindings[owner]; ok {
			result = append(result, ProductionBinding{ProductionIndex: owner, BuildingIndices: indices, MachineIndices: machines[owner]})
		}
	}
	return out, result, shared, nil
}
