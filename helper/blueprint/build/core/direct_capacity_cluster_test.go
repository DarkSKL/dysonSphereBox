package build

// 文件职责：验证长排短带候选的来源、适用区间、稳定顺序和原有回退。
// 使用：同一窗口有多个跨度的串接规格。边界：不访问进程级缓存或修改原请求。

import (
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestDirectCapacityCluster 职责：只从已允许的最长普通串接排派生一次紧排。
// 使用：覆盖普通与限坡两种开关、单带窗口、临界负载和原有重复候选。边界：不改变候选表、行方向和输入策略。
func TestDirectCapacityCluster(t *testing.T) {
	first := ConnectedCandidateSpec{SerialInputs: true, DenseSpan: 18, Limit: 67}
	long := ConnectedCandidateSpec{SerialInputs: true, DenseSpan: 32, Limit: 84, GlobalPower: true}
	other := long
	other.Limit++
	specs := []ConnectedCandidateSpec{first, {Street: true, SerialInputs: true, DenseSpan: 64}, long, other, {GroundRow: true, SerialInputs: true, DenseSpan: 128}}
	before := slices.Clone(specs)
	want := long
	want.ProductionPacking = ProductionPackingOptions{ClusterRows: true, CompactPorts: true, ShortBelts: true}
	for _, n := range []int{255, 256, 257, 511, 512, 1023, 1024} {
		input := directCapacityInput(n)
		input.request.SurfaceLayout.ExpandAdjacent = false
		for _, grade := range []bool{false, true} {
			input.request.Setting.DisableVerticalBelts = grade
			result := input.firstDirectCapacityGrid(specs)
			if n < 256 || n >= 1024 {
				if !slices.Equal(result, specs) {
					t.Fatalf("非目标规模误入 %d", n)
				}
				continue
			}
			if input.preferDirectCapacityGrid() || len(result) != len(specs)+1 || result[0] != want || !slices.Equal(result[1:], before) || !slices.Equal(specs, before) {
				t.Fatalf("规格身份、跨度或回退被改变 %d", n)
			}
			if !slices.Equal(input.firstDirectCapacityGrid(result), result) {
				t.Fatal("不应反复生成同一规格")
			}
		}
		input.request.Setting.EnableFlowMonitor = true
		if !slices.Equal(input.firstDirectCapacityGrid(specs), before) {
			t.Fatal("监测设置不得误触发")
		}
	}
	input := directCapacityInput(256)
	input.request.search.LargeLayoutThreshold = 257
	if !slices.Equal(input.firstDirectCapacityGrid(specs), before) {
		t.Fatal("忽略了请求的大厂门槛")
	}
	input.request.search.LargeLayoutThreshold = 256
	noSerial := []ConnectedCandidateSpec{{DenseSpan: 64}, {Street: true}, {GroundRow: true, SerialInputs: true}}
	if !slices.Equal(input.firstDirectCapacityGrid(noSerial), noSerial) {
		t.Fatal("缺少合适串接排仍改变候选")
	}
}

// TestDirectCapacityWindow 职责：同一排机器按真实球面格距选择高度。
// 使用：以局部原型盒验证赤道允许、边缘相交和节距加宽。边界：请求窗口顺序、旧预算与缺少合适窗口的回退保持不变。
func TestDirectCapacityWindow(t *testing.T) {
	machine := fixedPreflightEntity{shapes: []placement.Collider{{Extents: [3]float32{1.45, 1.4, 1.4}, Rotation: [4]float32{0, 0, 0, 1}}}}
	rows := []int{112, 64, 96}
	prev := slices.Clone(rows)
	for _, tc := range []struct{ pitch, limit, want float64 }{{2.45, 144, 96}, {2.45, 86, 64}, {2.45, 60, 60}, {3, 144, 112}, {1.8, 144, 144}} {
		if got := directClusterRows(machine, tc.pitch, tc.limit, rows); got != tc.want {
			t.Fatalf("节距 %.3f、预算 %.0f 得 %.0f，期望 %.0f", tc.pitch, tc.limit, got, tc.want)
		}
	}
	if !slices.Equal(rows, prev) {
		t.Fatal("不得重排请求窗口")
	}
}
