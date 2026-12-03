package build

// 文件职责：验证直连固定短带在球面窗口中使用实际经向净距。使用：球面边界槽位回归。
// 边界：只构造球面窗口和短带位置，完整实体的硬规则由生成入口复测。

import "testing"

// TestMode1NativeBoundaryRows 职责：核对两半球极点侧的细格端行筛选；使用：直连接口规划单测。
// 边界：仅筛选固定短带无法保持净距的端行，未裁减工厂的纬向许可。
func TestMode1NativeBoundaryRows(t *testing.T) {
	for _, zone := range []string{"ring5-north-north", "ring5-south-south"} {
		t.Run(zone, func(t *testing.T) {
			selection, _ := densityLatitudeSelectionFor(zone)
			bands := denseLatitudeAllowedBands(selection, true)
			frame, err := newDensePolarLayoutFrame(selection, bands, 33, true, false, true)
			if err != nil {
				t.Fatal(err)
			}
			top := float64(frame.height - 1)
			first, last := mode1NativeBoundaryRows(frame, -7, 0, top)
			if selection.hemisphere > 0 && !(first == 0 && last < top && last >= first) {
				t.Fatalf("北极窗口的有效行范围异常：%.0f–%.0f，窗口高%d", first, last, frame.height)
			}
			if selection.hemisphere < 0 && !(last == top && first > 0 && first <= last) {
				t.Fatalf("南极窗口的有效行范围异常：%.0f–%.0f，窗口高%d", first, last, frame.height)
			}
		})
	}
}
