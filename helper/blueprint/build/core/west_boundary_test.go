package build

// 文件职责：核对生产轨带头选择和物料归属。使用：直接构造完整的小型指针图。
// 边界：不绕过生产候选的最终物理核验，测试仅覆盖定向前置条件和同步更新。

import (
	"slices"
	"testing"
)

// conveyorRailFixture 职责：构造同一机排两根入带和两根出带取放臂。使用：检验可逆直轨。边界：固定几何用于核对指针，不能编码为量产蓝图。
func conveyorRailFixture(input bool) (*builder, *transportRoute, []*placed, []*placed) {
	b := &builder{}
	b.setting.BeltLv = 1
	machine := b.make(2303, 0, 2, 0)
	track := b.straight(4, 0, 4, 4)
	arms := []*placed{b.make(2011, 1, 1, 0), b.make(2011, 2, 1, 0)}
	row := &transportRow{line: &line{machines: []*placed{machine}}}
	r := &transportRoute{}
	const item = 1101
	r.edge.ItemID = item
	track[0].record.Parameters = []int32{item, 10}
	direction := "input"
	if input {
		row.recipe.Items = []int{item}
		row.inputStubs = map[int][]*placed{item: track[:1:1]}
		row.inputs = map[int]*placed{item: track[0]}
		row.line.inputs = [][]*placed{track[1:]}
		r.to, r.end = row, track[0]
		for i, arm := range arms {
			arm.input, arm.output = track[i+1], machine
		}
	} else {
		direction = "output"
		reverse(track)
		row.line.recipe.Results = []int{item}
		row.line.output = track
		row.outputs = []*transportRoute{r}
		r.from, r.start, r.boundary = row, track[0], track[0]
		r.path, r.sharedPath = []*placed{track[0]}, slices.Clone(track[1:])
		for i, arm := range arms {
			arm.input, arm.output = machine, track[i+1]
		}
	}
	track[1].productionRate = &ProductionRateAnnotation{ItemID: item, Direction: direction}
	b.transportRoutes = []*transportRoute{r}
	return b, r, slices.Clone(track), arms
}

// TestConveyorRailChangesOnlyEnds 职责：核对朝西换端及标注迁移。使用：分别验证出货和原料轨。边界：机器臂原有取放对象和实体数必须不变。
func TestConveyorRailChangesOnlyEnds(t *testing.T) {
	for _, input := range []bool{false, true} {
		b, r, track, arms := conveyorRailFixture(input)
		before := slices.Clone(b.all)
		rate := track[1].productionRate
		b.chooseWestBoundaryDirection(t.Context(), nil, 20)
		if !slices.Equal(b.all, before) || track[2].productionRate != rate || track[1].productionRate != nil || len(track[3].record.Parameters) != 2 || len(track[0].record.Parameters) != 0 {
			t.Fatal("实体或标注未按原生产轨保存")
		}
		if input {
			if r.end != track[3] || r.to.inputs[r.edge.ItemID] != r.end || r.to.inputStubs[r.edge.ItemID][0] != r.end || r.to.line.inputs[0][0] != r.end || r.end.output != track[2] {
				t.Fatal("进料轨头未同步")
			}
		} else if r.start != track[3] || r.boundary != r.start || r.path[0] != r.start || track[2].output != r.start || r.start.output != nil || !slices.Equal(r.sharedPath, []*placed{track[2], track[1], track[0]}) {
			t.Fatal("出货轨头未同步")
		}
		for i, arm := range arms {
			if input && arm.input != track[i+1] || !input && arm.output != track[i+1] {
				t.Fatal("不得迁移分拣器取放节点")
			}
		}
	}
}

// TestConveyorRailRejectsSharedOrUnknown 职责：拒绝多路共享、非生产来料、取放偏移和失活节点。
// 使用：逆向前验证。边界：原有物理链和路线身份必须保持不变。
func TestConveyorRailRejectsSharedOrUnknown(t *testing.T) {
	for i := 0; i < 6; i++ {
		b, r, track, arms := conveyorRailFixture(false)
		switch i {
		case 0:
			r.from.outputs = append(r.from.outputs, &transportRoute{edge: r.edge})
		case 1:
			connect(b.make(2001, 5, 0, 0), track[1])
		case 2:
			arms[1].record.OutputOffset = 1
		case 3:
			b.all = slices.Delete(b.all, 4, 5)
		case 5:
			b.denseMaterialNetworks = &denseMaterialNetworkPlan{members: map[*transportRoute][]*transportRoute{r: {{edge: r.edge}}}}
		case 4:
			b.denseMaterialNetworks = &denseMaterialNetworkPlan{groups: []*denseMaterialNetwork{{entries: []*placed{track[2]}}}}
		}
		b.chooseWestBoundaryDirection(t.Context(), nil, 20)
		if r.start != track[0] || track[1].output != track[0] || track[0].output != nil {
			t.Fatalf("不符合独占要求仍被换向，样例 %d", i)
		}
	}
}

// TestConveyorBoundaryFacilityPreserved 职责：检查固定设施接头和单一机排端联合择向。
// 使用：分别构造固定进料和固定交付短带。边界：固定设施的带、槽、物料和原臂锚都不能更换。
func TestConveyorBoundaryFacilityPreserved(t *testing.T) {
	for _, input := range []bool{false, true} {
		b, r, track, arms := conveyorRailFixture(input)
		b.directBoundaryUnits = b.prepareDenseFlyBoundaryUnits
		tower := b.make(2103, -4, 0, 0)
		head, inner := b.make(2001, 0, 0, 0), b.make(2001, -1, 0, 0)
		r.boundary = tower
		if input {
			inner.input = tower
			inner.record.InputFromSlot = 5
			connect(inner, head)
			r.start, r.path = head, []*placed{head}
		} else {
			connect(head, inner)
			inner.output = tower
			inner.record.OutputToSlot = 5
			r.end = head
		}
		before := slices.Clone(b.all)
		b.chooseFacilityConnections()
		if !slices.Equal(before, b.all) || r.boundary != tower {
			t.Fatal("不应改动固定设施或增减实体")
		}
		if input {
			if r.start != head || r.end != track[3] || inner.input != tower || inner.output != head || inner.record.InputFromSlot != 5 || head.output != nil {
				t.Fatal("固定进料口、入塔槽或机排接头错误")
			}
		} else if r.start != track[3] || r.end != head || head.output != inner || inner.output != tower || inner.record.OutputToSlot != 5 || r.start.output != nil {
			t.Fatal("固定交付口、出塔槽或机排接头错误")
		}
		for i, arm := range arms {
			if input && arm.input != track[i+1] || !input && arm.output != track[i+1] {
				t.Fatal("实际机器取放点发生迁移")
			}
		}
	}
}

// TestConveyorRailFreezesPhysicalReferences 职责：验证监测、供剂、参考货物目标和带速约束。
// 使用：构造不经过 input/output 的实物身份引用。边界：任何这些引用均不可作为独占自由端。
func TestConveyorRailFreezesPhysicalReferences(t *testing.T) {
	for i := 0; i < 6; i++ {
		b, r, track, _ := conveyorRailFixture(false)
		host := b.make(2030, 1, 0, 0)
		switch i {
		case 0:
			host.flowMonitorHost = track[2]
		case 1:
			host.nativeAlignedDoseHost = track[1]
		case 2:
			host.densityCargo = denseCargoTarget{enabled: true, track: []*placed{track[3]}}
		case 3:
			track[1].record.ItemID = 2002
		case 4:
			track[2].record.ModelIndex++
		case 5:
			track[2].record.OutputToSlot = 2
		}
		b.chooseWestBoundaryDirection(t.Context(), nil, 20)
		if r.start != track[0] || track[1].output != track[0] {
			t.Fatalf("受保护实物被改向，样例 %d", i)
		}
	}
}
