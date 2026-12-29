package build

// 文件职责：验证双排箱喂料的纬向跨度估算。
// 使用：原生窗口排布单测。边界：只覆盖几何目标，最终可建性仍以完整生成验收为准。

import "testing"

// TestBalancedSupplyLatitude 职责：检查能否按两列容纳完整的双排单元。
// 使用：覆盖奇偶数列长及回退边界。边界：单排尾部和独立附件不能算作新的一组双排。
func TestBalancedSupplyLatitude(t *testing.T) {
	paired := denseSpatialUnit{rows: []*transportRow{{}, {}}, entities: []*placed{{a: vector{}, b: vector{24, 8, 0}}}}
	extra := denseSpatialUnit{row: &transportRow{}, entities: []*placed{{a: vector{}, b: vector{9, 3, 0}}}}
	units := []denseSpatialUnit{extra}
	for i := 0; i < 8; i++ {
		units = append(units, paired)
	}
	for _, tc := range []struct {
		pairs           int
		available, want float64
	}{{0, 48, 0}, {8, 64, 0}, {8, 32, 0}, {8, 48, 32}, {7, 50, 32}, {4, 29, 0}} {
		if got := balancedSupplyLatitude(units[:tc.pairs+1], tc.available); got != tc.want {
			t.Errorf("%d 组，窗口 %.0f，得到 %.0f，期望 %.0f", tc.pairs, tc.available, got, tc.want)
		}
	}
}
