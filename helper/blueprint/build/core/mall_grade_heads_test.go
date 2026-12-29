package build

// 文件职责：验证紧凑地面单元在原地折返前选择真实对接端。
// 使用：对独立短接及禁止换端的情形逐项复核实际连接。边界：不改动端口所属机器或分拣器。

import (
	"slices"
	"testing"
)

// TestConveyorGradeMallHeads 职责：只对方向相反且可缩短的普通接缝开放原独占证明。
// 使用：以两组相邻机侧轨为例；边界：同物料分支、偏移引线和已固定的厂界头不允许换端。
func TestConveyorGradeMallHeads(t *testing.T) {
	for _, scenario := range []string{"exclusive", "off", "shared", "boundary", "cargo", "forward"} {
		t.Run(scenario, func(t *testing.T) {
			b := &builder{policy: &assemblyPolicy{mode: 1, logistics: logisticsFinalization{mallCells: true}}}
			b.setting.DisableVerticalBelts = true
			src := machineDirectPort{arm: b.make(2011, 2, 1, 0), sample: b.make(2001, 2, 0, 0), tip: b.make(2001, 3, 0, 0)}
			dst := machineDirectPort{arm: b.make(2011, 1, 2, 0), sample: b.make(2001, 1, 1, 0), tip: b.make(2001, 1, 0, 0)}
			src.arm.output, dst.arm.input = src.sample, dst.sample
			connect(src.sample, src.tip)
			connect(dst.tip, dst.sample)
			r := &transportRoute{start: src.tip, end: dst.tip}
			net := &periodicNetwork{routes: []*transportRoute{r}, taps: [2][]machineDirectPort{{src}, {dst}}}
			b.transportRoutes = net.routes
			switch scenario {
			case "off":
				b.setting.DisableVerticalBelts = false
			case "shared":
				net.routes = append(net.routes, &transportRoute{})
			case "boundary":
				net.key.boundary = 1
			case "cargo":
				src.arm.record.OutputOffset = 1
			case "forward":
				dst.tip.a.x = 4
			}
			changed := b.orientMallGradeHeads([]*periodicNetwork{net})
			if scenario != "exclusive" {
				if changed || src.sample.output != src.tip || src.tip.output != nil {
					t.Fatal("误改了一条受保护的生产带")
				}
				return
			}
			if !changed || net.stops[0][1] != src.sample || net.stops[1][0] != dst.tip || src.sample.output != nil || src.tip.output != src.sample {
				t.Fatal("未按真实取放点消除原地折返")
			}
			connect(src.sample, dst.tip)
			r.start, r.end = src.sample, dst.sample
			r.path = []*placed{src.sample, dst.tip, dst.sample}
			b.trimMallUnusedEnds()
			if slices.Contains(b.all, src.tip) || len(b.all) != 5 || src.arm.output != src.sample || dst.arm.input != dst.sample || src.sample.output != dst.tip || dst.tip.output != dst.sample {
				t.Fatal("旧引线未释放或取放点发生变更")
			}
		})
	}
}
