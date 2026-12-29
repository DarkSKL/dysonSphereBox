package throughput

// 文件职责：用最小可追踪生产网络检查分数、逐机分配、口径和错误输入。
// 使用：只测试独立运输估算器。边界：几何位置、游戏槽位、编码及预览由生成器集成测试约束。

import (
	"math/big"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// sampleLine 职责：定义一条带供一至两台冶炼机的网。使用：第一台取料跨度一，第二台跨度二。边界：不构造无关球面参数。
func sampleLine(load float64, n int) ([]blueprint.Building, quant.Result, []Line, []Port) {
	var b []blueprint.Building
	add := func(id int16) int {
		i := len(b)
		b = append(b, blueprint.Building{ItemID: id, Index: int32(i), InputObjIdx: -1, OutputObjIdx: -1})
		return i
	}
	src, dst := add(2001), add(2001)
	l := Line{}
	for k := 0; k < n; k++ {
		m := add(2302)
		b[m].RecipeID = 1
		l.Machines = append(l.Machines, m)
		a := add(2011)
		b[a].InputObjIdx = int32(src)
		b[a].OutputObjIdx = int32(m)
		b[a].Parameters = []int32{int32(1 + k)}
		a = add(2011)
		b[a].InputObjIdx = int32(m)
		b[a].OutputObjIdx = int32(dst)
		b[a].Parameters = []int32{1}
	}
	p := quant.Production{RecipeID: 1, MachineID: 2302, MachineCount: n, ExactMachineCount: float64(n) * .6, Inputs: []quant.ItemRate{{ItemID: 1001, RatePerMinute: load}}, Outputs: []quant.ItemRate{{ItemID: 1101, RatePerMinute: 30}}}
	rate, _ := quant.ItemRateExact(p.Inputs[0])
	return b, quant.Result{Productions: []quant.Production{p}, MachineCount: n}, []Line{l}, []Port{{src, 1001, true, rate}, {dst, 1101, false, big.NewRat(30, 1)}}
}

// TestReserveThreshold 职责：验证边界点不误升档，超过时只改真实瓶颈。使用：精确分数与多跨爪。边界：不允许跳级凑出可行解。
func TestReserveThreshold(t *testing.T) {
	for _, tc := range []struct {
		rate         float64
		count, index int
		solved       bool
	}{
		{85.5, 1, -1, true}, {85.500001, 1, 3, true}, {90, 1, 3, true}, {172, 1, -1, false},
		{120, 2, -1, false}, {130, 2, 6, true},
	} {
		b, p, l, x := sampleLine(tc.rate, tc.count)
		e, ok := Evaluate(t.Context(), b, p, l, x, 95)
		if ok != tc.solved || tc.index < 0 && len(e.Changes) > 0 || tc.index >= 0 && !reflect.DeepEqual(e.Changes, []Change{{tc.index, 1001, 2011, 2012}}) {
			t.Fatalf("用例 %+v，得到 %+v %v", tc, e, ok)
		}
		if b[3].ItemID != 2011 {
			t.Fatal("估算修改了输入记录")
		}
	}
}

// TestRejectAmbiguousTransport 职责：核对错误引用、分配、过滤、标签和塔槽。使用：每项只篡改一个事实。边界：不可解释时不得返回局部调整。
func TestRejectAmbiguousTransport(t *testing.T) {
	for id := range 12 {
		b, p, l, x := sampleLine(90, 1)
		switch id {
		case 0:
			b[3].InputObjIdx = 999
		case 1:
			b[3].FilterID = 1002
		case 2:
			b[0].Parameters = []int32{1002}
		case 3:
			b[3].Parameters[0] = 4
		case 4:
			b[2].RecipeID = 3
		case 5:
			l[0].Machines[0] = 1
		case 6:
			x[0].Rate = big.NewRat(179, 2)
		case 7:
			p.Productions[0].IncreasePoints = 1
		case 8:
			b[1].Index = 2
		case 9:
			b[0].InputObjIdx = 1
		case 10:
			b[0].ItemID = 2103
		case 11:
			b[1].OutputObjIdx = 99
		}
		if e, ok := Evaluate(t.Context(), b, p, l, x, 95); ok || len(e.Changes) > 0 {
			t.Fatalf("错误输入 %d 被接受", id)
		}
	}
}

// TestTowerSlotAndLabStack 职责：覆盖叠层同工序和塔物料槽。使用：按供需方向和实际带口还原物料。边界：无额外堆叠科技。
func TestTowerSlotAndLabStack(t *testing.T) {
	b, p, l, x := sampleLine(90, 1)
	b[2].ItemID = 2901
	b = append(b, blueprint.Building{Index: 5, ItemID: 2901, RecipeID: 1, InputObjIdx: 2, OutputObjIdx: -1})
	p.MachineCount = 2
	p.Productions[0].MachineID = 2901
	p.Productions[0].MachineCount = 2
	p.Productions[0].ExactMachineCount = 2
	l[0].Machines = append(l[0].Machines, 5)
	params := make([]int32, 329)
	params[6], params[7], params[192+4*5], params[193+4*5] = 1001, 2, 1, 2
	b = append(b, blueprint.Building{Index: 6, ItemID: 2103, InputObjIdx: -1, OutputObjIdx: -1, Parameters: params})
	b[0].InputObjIdx = 6
	b[0].InputFromSlot = 5
	x[0].Index = 6
	if e, ok := Evaluate(t.Context(), b, p, l, x, 95); !ok || len(e.Changes) != 1 {
		t.Fatal("合法塔口和两层研究站未解析", e)
	}
	params[193+4*5] = 1
	if _, ok := Evaluate(t.Context(), b, p, l, x, 95); ok {
		t.Fatal("塔物料槽错位未识别")
	}
	params[193+4*5] = 2
	b[2].InputObjIdx = 5
	if _, ok := Evaluate(t.Context(), b, p, l, x, 95); ok {
		t.Fatal("研究站叠层成环未识别")
	}
}

// TestTransportReplay 职责：重建实际设备图后独立复核负荷。使用：升档前后分别检查。边界：不能再借用第二次虚拟升档，也不能冒用机器取料臂作并联转接。
func TestTransportReplay(t *testing.T) {
	b, p, l, x := sampleLine(90, 1)
	if Fits(t.Context(), b, p, l, x, 95, nil) {
		t.Fatal("缺容量但误判为有余量")
	}
	b[3].ItemID = 2012
	if !Fits(t.Context(), b, p, l, x, 95, nil) {
		t.Fatal("实际升档后仍不可达")
	}
	if Fits(t.Context(), b, p, l, x, 95, []Transfer{{Index: 3, From: 2011, Count: 2}}) {
		t.Fatal("机器取料不能冒充带间转接")
	}
	b = append(b, blueprint.Building{Index: 5, ItemID: 2001, InputObjIdx: -1, OutputObjIdx: -1}, blueprint.Building{Index: 6, ItemID: 2013, InputObjIdx: 0, OutputObjIdx: 5, FilterID: 1001, Parameters: []int32{1}})
	b[3].InputObjIdx = 5
	tr := Transfer{Index: 6, From: 2011, Count: 3}
	if !Fits(t.Context(), b, p, l, x, 95, []Transfer{tr}) {
		t.Fatal("同一支路三级替换三个一级后不能复核")
	}
	for _, bad := range [][]Transfer{{tr, tr}, {{-1, 2011, 2}}, {{6, 2011, 0}}, {{6, 2012, 3}}, {{6, 2013, 1}}} {
		if Fits(t.Context(), b, p, l, x, 95, bad) {
			t.Fatal("接受了无效转接", bad)
		}
	}
}

// TestBalancedReserve 职责：用同一产物带给两个独立工序分别供 60 和 90，核对等比升档、用料和新图的真实端点。
// 使用：在单爪提速会挤占另一支的情况下调用公开求流入口。边界：保留已有争用否决，不用排余口、无过滤或跨距臂试探供需。
func TestBalancedReserve(t *testing.T) {
	var records []blueprint.Building
	add := func(item, recipe int16) int {
		k := len(records)
		records = append(records, blueprint.Building{Index: int32(k), ItemID: item, RecipeID: recipe, InputObjIdx: -1, OutputObjIdx: -1})
		return k
	}
	arm := func(id int16, item int16, src, dst int) int {
		k := add(id, 0)
		records[k].InputObjIdx, records[k].OutputObjIdx = int32(src), int32(dst)
		records[k].FilterID, records[k].Parameters = item, []int32{1}
		return k
	}
	rate := func(item int, n float64) []quant.ItemRate { return []quant.ItemRate{{ItemID: item, RatePerMinute: n}} }
	feed, producer, shared := add(2001, 0), add(2302, 1), add(2001, 0)
	arm(2012, 1001, feed, producer)
	arm(2012, 1101, producer, shared)
	plan := quant.Result{MachineCount: 3, Productions: []quant.Production{
		{RecipeID: 1, MachineID: 2302, MachineCount: 1, ExactMachineCount: 1, Inputs: rate(1001, 150), Outputs: rate(1101, 150)},
	}}
	lines := []Line{{0, []int{producer}}}
	ports := []Port{{feed, 1001, true, big.NewRat(150, 1)}}
	var transfers []int
	for k, n := range []float64{60, 90} {
		in, machine, out := add(2001, 0), add(2303, int16(5+k)), add(2001, 0)
		transfers = append(transfers, arm(2011, 1101, shared, in))
		arm(2012, 1101, in, machine)
		arm(2011, int16(1201+k), machine, out)
		lines = append(lines, Line{k + 1, []int{machine}})
		ports = append(ports, Port{out, 1201 + k, false, big.NewRat(30, 1)})
		plan.Productions = append(plan.Productions, quant.Production{RecipeID: 5 + k, MachineID: 2303, MachineCount: 1, ExactMachineCount: .75, Inputs: rate(1101, n), Outputs: rate(1201+k, 30)})
		plan.Targets = append(plan.Targets, quant.Target{ItemID: 1201 + k, RatePerMinute: 30})
	}
	a, b := transfers[0], transfers[1]
	ctx := t.Context()
	result, ok := Evaluate(ctx, records, plan, lines, ports, 95)
	if !ok || result.Extra != 2 || len(result.Changes) != 2 || records[a].ItemID != 2011 || records[b].ItemID != 2011 {
		t.Fatalf("未保留等比例候补或修改了母图：%+v", result)
	}
	next := append([]blueprint.Building(nil), records...)
	next[b].ItemID = 2012
	before := []Transfer{{Index: b, From: 2011, Count: 1}}
	if Fits(ctx, next, plan, lines, ports, 95, before) {
		t.Fatal("单独扩容将 60 的支路压到 50，复验不得通过")
	}
	next[a].ItemID = 2012
	before = append(before, Transfer{Index: a, From: 2011, Count: 1})
	if !Fits(ctx, next, plan, lines, ports, 95, before) {
		t.Fatal("两路扩容后的整图复算失败")
	}
	for _, change := range result.Changes {
		if change.Index != a && change.Index != b || change.From != 2011 || change.To != 2012 || change.Item != 1101 {
			t.Fatalf("候补出现非目标臂：%+v", change)
		}
	}
	// 副产物排余链、没有专用过滤器以及跨距取货均不在此候补的适用范围内。
	overflow := plan
	overflow.Targets, overflow.Leftovers = plan.Targets[:1], rate(1202, 30)
	if _, ok := Evaluate(ctx, records, overflow, lines, ports, 95); ok {
		t.Fatal("排余链误入分流候补")
	}
	records[a].FilterID = 0
	if _, ok := Evaluate(ctx, records, plan, lines, ports, 95); ok {
		t.Fatal("无过滤支路误入分流候补")
	}
	records[a].FilterID = 1101
	records[a].ItemID = 2012
	records[a].Parameters = []int32{2}
	if _, ok := Evaluate(ctx, records, plan, lines, ports, 95); ok {
		t.Fatal("跨距支路误入分流候补")
	}
	// 另一路物料的两支原额定为 180 与 90，提速后变成 180 与 180。虽仍能分到 80，取料比例已经改变。
	// 不允许只修补第一条主带就把跨物料的非对称调整一并放行。
	records[a].ItemID = 2011
	records[a].Parameters = []int32{1}
	secondFeed, secondProducer, secondShared := add(2001, 0), add(2302, 2), add(2001, 0)
	arm(2012, 1002, secondFeed, secondProducer)
	arm(2012, 1102, secondProducer, secondShared)
	lines = append(lines, Line{3, []int{secondProducer}})
	ports = append(ports, Port{secondFeed, 1002, true, big.NewRat(160, 1)})
	plan.MachineCount++
	plan.Productions = append(plan.Productions, quant.Production{RecipeID: 2, MachineID: 2302, MachineCount: 1, ExactMachineCount: 1, Inputs: rate(1002, 160), Outputs: rate(1102, 160)})
	for k, n := range []float64{70, 90} {
		in := add(2001, 0)
		arm(int16(2012-k), 1102, secondShared, in)
		arm(2012, 1102, in, lines[k+1].Machines[0])
		p := &plan.Productions[k+1]
		p.Inputs = append(p.Inputs, rate(1102, n)...)
	}
	if _, ok := Evaluate(ctx, records, plan, lines, ports, 95); ok {
		t.Fatal("另有非对称升档的共享源带被放行")
	}
}
