package build

// 文件职责：用独立供料臂、同一取料轨和不可拆分的边界核验制造组分料。
// 使用：逐项检查入口身份、原路线唯一性及流量；边界：同一物理带的首尾不可拆分。

import (
	"DysonSphereBox/utils/exact"
	"testing"
)

// TestDirectMallInputLanes 职责：验证分带不打散原路线和真实供料端；使用：每档按精确流量核对；边界：超额外带预算和不可拆分端回到原逻辑。
func TestDirectMallInputLanes(t *testing.T) {
	b, _, _ := reserveFixture(6)
	taps := map[*placed]machineDirectPort{}
	input := func(rates ...int64) (*periodicNetwork, materialRate) {
		n := &periodicNetwork{key: periodicNetworkKey{item: 1005, boundary: -1}}
		flow := exact.Zero()
		for _, rate := range rates {
			arm := &placed{}
			taps[arm] = machineDirectPort{tip: &placed{}, sample: &placed{}}
			r := &transportRoute{rate: exact.Int(rate), machineEnds: [2]*placed{nil, arm}}
			n.routes = append(n.routes, r)
			flow = exact.Add(flow, r.rate)
		}
		return n, flow
	}
	net, flow := input(90, 80, 100, 90)
	first := net.routes[0].machineEnds[1]
	second := net.routes[1].machineEnds[1]
	taps[first] = taps[second]
	lanes := b.directMallInputLanes(net, taps, flow)
	if len(lanes) != 2 || len(net.routes) != 4 || len(lanes[0].taps[1])+len(lanes[1].taps[1]) != 3 {
		t.Fatalf("拆带数量错误 %d", len(lanes))
	}
	seen := map[*transportRoute]int{}
	for i, l := range lanes {
		load := exact.Zero()
		if l.key.cell != i || l.key.boundary != -1 || l.key.item != 1005 {
			t.Fatal("物理入口身份丢失")
		}
		for _, r := range l.routes {
			if _, ok := seen[r]; ok {
				t.Fatal("一条路线在两条入带重复")
			}
			seen[r] = i
			load = exact.Add(load, r.rate)
		}
		if exact.Cmp(load, exact.Int(342)) > 0 {
			t.Fatal("入口未保留余量")
		}
	}
	if len(seen) != 4 || seen[net.routes[0]] != seen[net.routes[1]] {
		t.Fatal("打散了同一实际带轨")
	}
	keep := func() {
		t.Helper()
		if len(b.directMallInputLanes(net, taps, flow)) != 0 {
			t.Fatal("不适用余量分带时应回到额定约束")
		}
	}
	net.key.boundary = 0
	keep()
	net.key.boundary = 1
	keep()
	net.key.boundary = -1
	b.policy.mode = 3
	keep()
	b.policy.mode = 1
	b.policy.separateBelts = true
	keep()
	b.policy.separateBelts = false
	b.setting.EnableFlowMonitor = true
	keep()
	b.setting.EnableFlowMonitor = false
	net, flow = input(172, 170)
	keep()
	net, flow = input(179, 173)
	taps[net.routes[0].machineEnds[1]] = taps[net.routes[1].machineEnds[1]]
	keep()
	net, flow = input(180, 180, 180, 180)
	keep()
	net, flow = input(300, 300, 300)
	delete(taps, net.routes[1].machineEnds[1])
	keep()
}

// TestDirectMallBalancesTwoInputs 职责：复核单带高占用时的两个对称入口；使用：六个独立整机取料点；边界：每台只留在一个入口，精确分数一分为二。
func TestDirectMallBalancesTwoInputs(t *testing.T) {
	b, _, _ := reserveFixture(6)
	n := &periodicNetwork{key: periodicNetworkKey{item: 1001, boundary: -1}}
	taps := map[*placed]machineDirectPort{}
	for range 6 {
		arm := &placed{}
		taps[arm] = machineDirectPort{sample: &placed{}, tip: &placed{}}
		n.routes = append(n.routes, &transportRoute{rate: exact.Int(60), machineEnds: [2]*placed{nil, arm}})
	}
	halves := b.directMallInputLanes(n, taps, exact.Int(360))
	if len(halves) != 2 || len(halves[0].routes) != 3 || len(halves[1].routes) != 3 {
		t.Fatal("六个端口应由两个入口各承担三台")
	}
}
