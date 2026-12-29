package build

// 文件职责：核对标准双面分栏的实际进料相位、限坡预留和双向跨塔净空。
// 使用：以分栏后的真实纬线和两种接驳端点构造最小场地。
// 边界：不依赖工艺编号，不代替生成后对整条带的球面与运力验收。

import (
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestStandardPairInputRows 职责：验证同一批进料可各占一条水平线。使用：检查乱序、重叠和非等相位行。
// 边界：仅验证行距，厂界范围由实际原料接头决定。
func TestStandardPairInputRows(t *testing.T) {
	for _, tc := range []struct {
		rows []float64
		ok   bool
	}{
		{nil, false}, {[]float64{3.5}, false}, {[]float64{3.5, 4.5, 2.5}, true},
		{[]float64{-1.5, .5, 8.5}, true}, {[]float64{3.5, 3.5}, false}, {[]float64{1, 2.5}, false},
	} {
		points := make([]vector, len(tc.rows))
		for i, y := range tc.rows {
			points[i] = vector{y: y}
		}
		if got := standardPairInputRows(points); got != tc.ok {
			t.Fatalf("进料行 %v，独立接入判断为 %t", tc.rows, got)
		}
	}
}

// TestStandardPairInputStem 职责：验证直入二层原料口的可用坡长。使用：固定生产头在第零列，交接列在其西侧四格。
// 边界：两档使用同一缓坡起点，未进入同轴分栏的候选仍按原层高错开。
func TestStandardPairInputStem(t *testing.T) {
	for _, tc := range []struct {
		paired, limit bool
		want          float64
	}{
		{true, true, -4}, {true, false, -4}, {false, true, -2}, {false, false, -2},
	} {
		b := &builder{denseBoundary: &denseBoundaryLayout{staggerInputs: true, parallelRails: tc.paired, handoffX: -4}}
		b.setting.BeltLv = 3
		b.setting.DisableVerticalBelts = tc.limit
		r := &transportRoute{start: conveyorTestBelt(vector{-5, 3.5, 2})}
		b.appendDenseInputStem(r)
		if got := r.transportSource().a; got != (vector{tc.want, 3.5, 2}) {
			t.Fatalf("同轴 %t 限坡 %t 的交接点 %v", tc.paired, tc.limit, got)
		}
	}
}

// TestStandardPairPoleCrossing 职责：用原型建造盒核对长带留出的电塔层。使用：同一空场正反向各走一条实物接驳。
// 边界：只在厂内上跨，接头不提高，限坡模式下逐段核对水平展开，关闭自动供电时空场应走地面。
func TestStandardPairPoleCrossing(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	shapes, err := catalog.Shapes(2201, 44)
	if err != nil || len(shapes) != 1 {
		t.Fatalf("电塔建造盒不可用 %v", err)
	}
	pole := shapes[0]
	top := math.Ceil((float64(pole.Position[1]+pole.Extents[1]) + ordinaryBeltRadius) / 1.3333333)
	for _, limited := range []bool{false, true} {
		for _, in := range []bool{true, false} {
			index := &denseRoutePortIndex{strictBelts: true, boundary: &denseBoundaryLayout{maximumX: 1, maximumY: 8, parallelRails: true, parallelPower: true}}
			env := &transportEnvironment{maximum: vector{64, 8, 8}, densePorts: index, disableVerticalBelts: limited}
			row := &transportRow{line: &line{standardCompactPaired: true}}
			r := &transportRoute{start: conveyorTestBelt(vector{60, 4, 0}), end: conveyorTestBelt(vector{2, 4, 0}), from: row}
			if in {
				r = &transportRoute{start: conveyorTestBelt(vector{2, 3.5, 2}), end: conveyorTestBelt(vector{60, 3.5, 0}), to: row}
			}
			points := env.tryParallelProductionRail(r)
			last, crest := r.start.a, 0.
			for _, p := range points {
				if p.y != last.y || (p.x-last.x)*(r.end.a.x-r.start.a.x) <= 0 || !env.gradeOK(last, p) {
					t.Fatalf("失去同轴切线或坡面超限 %v → %v", last, p)
				}
				crest = max(crest, p.z)
				last = p
			}
			if last != r.end.a || crest != top || r.start.output != nil || r.end.input != nil {
				t.Fatalf("供料 %t 限坡 %t 的试排有误，顶高 %v，终点 %v", in, limited, crest, last)
			}
			if !in {
				index.boundary.parallelPower = false
				ground := env.tryParallelProductionRail(r)
				if len(ground) == 0 {
					t.Fatal("普通空场缺少原地面路径")
				}
				for _, p := range ground {
					if p.z != 0 {
						t.Fatal("普通空场不应抬高", p)
					}
				}
			}
		}
	}
}
