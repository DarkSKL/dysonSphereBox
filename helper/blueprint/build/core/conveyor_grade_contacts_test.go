package build

// 文件职责：验证缓坡接入、跨层避让和随接线撤销的预留。
// 使用：先预热格边与静态净空缓存，再追加或移除连续带。边界：允许真实共用的接头，限坡开关不改变普通布线。
import (
	"slices"
	"testing"
)

// TestConveyorGradeExchange 职责：在真实带段内部换层时拒绝双向通过。使用：对坡、横穿、坡尾端碰、共端和立交。
// 边界：更严的坡尾避让只用于择优，不能污染主寻路的单位边缓存。
func TestConveyorGradeExchange(t *testing.T) {
	a, b := vector{-1, 1, .5}, vector{0, 1, 1}
	for _, tc := range []struct {
		desc            string
		u, v            vector
		exchange, avoid bool
	}{
		{"对坡", vector{-1, 1, 1}, vector{0, 1, .5}, true, true},
		{"平穿", vector{-.5, .25, .75}, vector{-.5, 1.5, .75}, true, true},
		{"端碰", vector{0, .5, 1}, vector{0, 1.5, 1}, false, true},
		{"同端接续", b, vector{1, 1, 1}, false, false},
		{"跨层", vector{-.5, .25, 1}, vector{-.5, 1.5, 1}, false, false},
	} {
		for _, limited := range []bool{false, true} {
			idx := &denseRoutePortIndex{disableVerticalBelts: limited}
			idx.edges.acquire()
			c := &conveyorOccupancy{geometry: idx, bins: map[[3]int]*conveyorJunction{}}
			idx.crossings = c
			if !idx.spanClear(a, b) || c.crossesGrade(a, b) {
				t.Fatal(tc.desc, "静态空场")
			}
			c.register(conveyorLine(tc.u, tc.v))
			for _, strict := range []bool{false, true, false} {
				c.avoidRampEnd = strict
				want := limited && (tc.exchange || strict && tc.avoid)
				if c.crossesGrade(a, b) != want || c.crossesGrade(b, a) != want || idx.spanClear(a, b) == want || idx.spanClear(b, a) == want {
					t.Fatalf("%s 限坡=%v 加强避让=%v 应禁行=%v", tc.desc, limited, strict, want)
				}
			}
			c.releaseJoin(0)
			if !idx.spanClear(a, b) || !idx.spanClear(b, a) {
				t.Fatal(tc.desc, "移除后仍阻挡")
			}
			idx.edges.release()
		}
	}
}

// TestConveyorGradeRampRelease 职责：区分尚未接线的预留与先后落地的实物带。使用：重复释放某一端口。
// 边界：软占位不能硬封通道、不能覆盖已登记硬碰撞，也不能撤掉其它端口的建议。
func TestConveyorGradeRampRelease(t *testing.T) {
	idx := &denseRoutePortIndex{disableVerticalBelts: true}
	c := &conveyorOccupancy{geometry: idx, bins: map[[3]int]*conveyorJunction{}}
	idx.crossings = c
	a, b := vector{0, 0, 0}, vector{1, 0, .5}
	x, y := conveyorTestBelt(a), conveyorTestBelt(b)
	line := conveyorLine(vector{0, 0, .5}, vector{1, 0, 0})
	h := rampOpenings{x: {1, 3}, y: {3, 4}}
	c.register(conveyorLine(vector{0, 1, 0}, vector{1, 1, 0}))
	c.firstRamp, c.endRamp = 1, 4
	for range 3 {
		c.register(line)
	}
	for _, p := range []*placed{x, x} {
		if cost := c.gradeStep(a, b, 0); cost <= 0 || cost >= conveyorCrossCost || c.crossesGrade(a, b) {
			t.Fatal("建议误判", cost)
		}
		h.release(c, p)
	}
	if len(h) != 1 || c.gradeStep(a, b, 0) == 0 {
		t.Fatal("误删另一端口")
	}
	c.register(line)
	if !c.crossesGrade(a, b) {
		t.Fatal("实物换层漏判")
	}
	h.release(c, y)
	if !c.crossesGrade(a, b) || len(h) != 0 {
		t.Fatal("误删实物")
	}
	c.releaseJoin(4)
	if c.gradeStep(b, a, 0) != 0 {
		t.Fatal("撤销后残留")
	}
}

// TestConveyorGradeRampApproach 职责：核对大厂限坡预留只探索端点附近，不创造无用长通道。
// 使用：空场和三面受阻的窄格。边界：复用接头时不能污染同一工作区的其它端点。
func TestConveyorGradeRampApproach(t *testing.T) {
	idx := &denseRoutePortIndex{disableVerticalBelts: true}
	idx.edges.acquire()
	defer idx.edges.release()
	env := &transportEnvironment{disableVerticalBelts: true, densePorts: idx, minimum: vector{-8, -8, 0}, maximum: vector{8, 8, 8}}
	origin := []vector{{0, 0, 0}, {1, 0, .5}, {42, 42, 42}}
	path := env.traceRamp(origin[:2], nil, nil)
	if !slices.Equal(path, []vector{{0, 0, 0}, {1, 0, .5}, {2, 0, 1}, {3, 0, 1.5}, {4, 0, 2}}) || origin[2].z != 42 {
		t.Fatal("空场应沿最短直线到第二层", path, origin)
	}
	env.maximum = vector{1, 0, 8}
	env.minimum = vector{0, 0, 0}
	if p := env.traceRamp(origin[:2], nil, nil); !slices.Equal(p, origin[:2]) {
		t.Fatal("狭窄处折返或越界", p)
	}
}
