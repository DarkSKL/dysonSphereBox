package build

// 文件职责：验证固定端点改接的模式边界与横纵几何。
// 使用：复现两端错位、不同高度与普通塔组的走线选择。边界：不以候选编号、机器产能或计时决定结果。

import (
	"context"
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint/build/contract"
)

// TestConveyorHubRerouteScope 职责：锁定普通生产与无塔密铺的自由带不被重新规划。使用：向候选传入真实策略。边界：保留密铺塔组的独占横纵通道。
func TestConveyorHubRerouteScope(t *testing.T) {
	station := &contract.StationPolicy{}
	for _, policy := range []*assemblyPolicy{nil, {density: densityStandard, station: station}, {density: densityDense}} {
		b := builder{policy: policy}
		if policy.usesOrthogonalStationRoutes() || b.rerouteHubFreeRuns(context.Background(), &transportEnvironment{}, nil, nil) != 0 {
			t.Fatal("普通或无塔布局不应重写已定带路")
		}
	}
	dense := assemblyPolicy{density: densityDense, station: station}
	if !dense.usesOrthogonalStationRoutes() {
		t.Fatal("密铺塔组应继续使用横纵路线")
	}
}

// TestConveyorHubOrthogonalSampling 职责：验证首末点有错位时不能抄斜线。使用：覆盖抬升、降落以及小数端点。边界：按真实分段检查，纯变高不计斜线。
func TestConveyorHubOrthogonalSampling(t *testing.T) {
	env := transportEnvironment{maximum: vector{51, 50, 10}, densePorts: &denseRoutePortIndex{}}
	a, c := vector{7.25, 6, 1}, vector{19, 46.25, 2}
	count := 0
	for _, way := range env.hubOrthogonalWays(a, c) {
		shape := hubOrthogonalElevation(way, 3)
		if len(shape) < 2 {
			continue
		}
		pts, _ := env.sampleNeighborhoodChord([]vector{a}, shape[1:], nil)
		if len(pts) < 2 {
			continue
		}
		count++
		if pts[0] != a || pts[len(pts)-1] != c {
			t.Fatal("改接改变了实物端点")
		}
		for n, q := range pts[1:] {
			p := pts[n]
			if math.Abs(p.x-q.x) > 1e-6 && math.Abs(p.y-q.y) > 1e-6 {
				t.Fatalf("第 %d 段出现斜带 %v → %v", n, p, q)
			}
		}
	}
	if count == 0 {
		t.Fatal("未形成任何横纵候选")
	}
}
