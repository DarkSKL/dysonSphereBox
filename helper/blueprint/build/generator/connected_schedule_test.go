package generator

// 文件职责：保证按走线结构调整试装顺序时，原窗口下标不丢失、不重复，短队列不变。
// 使用：构造真实分流模型顺序的抽象窗口。边界：只验证调度，不把先试装当作通过验收。

import (
	core "DysonSphereBox/helper/blueprint/build/core"
	"testing"
)

// TestConnectedSearchIndices 职责：核对下标置换与保留前缀。使用：普通及街道两种分流组。边界：首尾窗口索引均为局部编号。
func TestConnectedSearchIndices(t *testing.T) {
	for n := 0; n <= 120; n++ {
		specs := make([]core.ConnectedCandidateSpec, n)
		for i := range specs {
			specs[i].ProducerSplits = i >= 14 && i < 50
			specs[i].Street = i >= 38 && i < 50
		}
		indices := connectedSearchIndices(specs)
		if len(indices) != n {
			t.Fatalf("不同长度 %d", n)
		}
		seen := make([]bool, n)
		for i, q := range indices {
			if q.Index < 0 || q.Index >= n || seen[q.Index] {
				t.Fatalf("重复或越界 %d %d", n, q.Index)
			}
			seen[q.Index] = true
			if (n <= 38 || i < 17 || i >= 50) && q.Index != i {
				t.Fatalf("短队列或组外次序改变 %d %d", n, i)
			}
		}
		if n > 38 && indices[17].Index != 38 {
			t.Fatal("没有提前覆盖街道分流")
		}
	}
}

// TestConnectedSearchFamilies 职责：复核有时间上限的大规格窗口。使用：合成两组三个原始型号及四向街道分流。
// 边界：固定前缀、恢复项和分组不得穿插。即便窗口在组内截断，也必须为合法置换。
func TestConnectedSearchFamilies(t *testing.T) {
	inputs := []core.ConnectedCandidateSpec{{GroundRow: true}, {PolarNorthAnchor: true}}
	first := len(inputs)
	for n := 0; n < 28; n++ {
		inputs = append(inputs, core.ConnectedCandidateSpec{DenseSpan: 24, Street: n >= 12 && n < 20, StreetRotation: n % 4})
	}
	for n := 0; n < 36; n++ {
		inputs = append(inputs, core.ConnectedCandidateSpec{DenseSpan: 24, Street: n >= 24, ProducerSplits: true, SplitterModel: int16(38 + n%3), StreetRotation: (n / 3) % 4, CapacityFill: n%6 < 3})
	}
	end := len(inputs)
	inputs = append(inputs, core.ConnectedCandidateSpec{BufferedShelf: true}, core.ConnectedCandidateSpec{LegacyInputs: true})
	for n := 1; n <= len(inputs); n++ {
		ids := connectedSearchIndices(inputs[:n])
		seen := make([]bool, n)
		for j, id := range ids {
			k := id.Index
			if k < 0 || k >= n || seen[k] {
				t.Fatalf("窗口 %d 非置换 %d", n, k)
			}
			seen[k] = true
			if (j < first+4 || j >= end || n <= first+52) && j != k {
				t.Fatalf("窗口 %d 越过独立规格 %d→%d", n, j, k)
			}
		}
		if n < end {
			continue
		}
		for j := 0; j < 6; j++ {
			if ids[first+4+j].Index != first+28+j {
				t.Fatalf("首批缺失常规分流 %d", j)
			}
		}
		for j := 0; j < 4; j++ {
			v := inputs[ids[first+10+j].Index]
			if !v.Street || !v.ProducerSplits || v.SplitterModel != 39 || v.StreetRotation != j {
				t.Fatal("未覆盖四向分流", v)
			}
		}
	}
}
