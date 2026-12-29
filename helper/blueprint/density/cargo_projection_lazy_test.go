package density

// 文件职责：用完整展开的参考带逐偏移核对固定锚点投影。
// 使用：切换连续落点并覆盖曲线数组扩容、跨段和侧支。边界：任一坐标、所属节点或失败原因变化都应失败。

import (
	"fmt"
	"testing"
)

// TestProjectionEveryEncodedOffset 职责：验证可编码的全部偏移及距离。使用：对照普通采样器的全段样本。边界：跨段、闭链切口和端点保护保持原错误。
func TestProjectionEveryEncodedOffset(t *testing.T) {
	records, points := projectionFixture()
	projected, err := NewCargoProjection(records, points)
	if err != nil {
		t.Fatal(err)
	}
	for step := range 3 {
		for i := 0; i < 10; i++ {
			points[i][1] += float64(step) * .05
			points[i][2] += .0125 * float64((i+step)%3)
		}
		if err = projected.Reproject(points); err != nil {
			t.Fatal(err)
		}
		ref, err := NewCargoSampler(records, points)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range records[:11] {
			last := CargoSample{NodeIndex: -1}
			for off := -128; off <= 127; off++ {
				a, ae := projected.ResolveAt(r.Index, off)
				b, be := ref.ResolveAt(r.Index, off)
				if a != b || fmt.Sprint(ae) != fmt.Sprint(be) {
					t.Fatalf("落点 %d，带 %d，偏移 %d 结果不同", step, r.Index, off)
				}
				if ae != nil {
					continue
				}
				if last.NodeIndex >= 0 {
					d, de := projected.ForwardSampleDistance(last, a)
					e, ee := ref.ForwardSampleDistance(last, b)
					if d != e || fmt.Sprint(de) != fmt.Sprint(ee) {
						t.Fatalf("落点 %d，带 %d，偏移 %d 距离不同", step, r.Index, off)
					}
				}
				last = a
			}
		}
		if len(projected.sampler.projectionCurves) == 0 || ref.projectionCurves != nil {
			t.Fatal("未同时覆盖逐点和全段两种路径")
		}
	}
}
