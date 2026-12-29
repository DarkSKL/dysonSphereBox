package build

// 文件职责：验证禁用垂直传送带时，专项模板的固定端、坡长和真实占位。
// 使用：对照既有自由升降请求。边界：局部几何不能替代最终的球面复核。

import (
	"context"
	"math"
	"reflect"
	"testing"
)

// TestTemplateGradeCrest 职责：验证坡峰按累计行程布置。
// 使用：覆盖短引线、坡中转角和高纬行程不足。边界：不评估周边建筑冲突。
func TestTemplateGradeCrest(t *testing.T) {
	way := []vector{{}, {1, 0, 0}, {1, 6, 0}, {2, 6, 0}}
	expected := []vector{{}, {1, 0, .5}, {1, 1, 1}, {1, 5, 1}, {1, 6, .5}, {2, 6, 0}}
	if got := conveyorGradeCrest(nil, way, 1, nil); !reflect.DeepEqual(got, expected) {
		t.Fatalf("短引线未能沿长侧借坡长：%+v", got)
	}
	for _, level := range []float64{0, .5, 1, 1.5, 2} {
		got := conveyorGradeCrest(nil, way, level, nil)
		if len(got) < 2 || got[0] != way[0] || got[len(got)-1] != way[len(way)-1] || !conveyorTemplateGradeClear(got) {
			t.Fatalf("跨角高程 %g 无效：%+v", level, got)
		}
		for i := 1; i < len(got); i++ {
			if got[i] == got[i-1] {
				t.Fatalf("重复坡顶：%+v", got)
			}
		}
	}
	if got := conveyorGradeCrest(nil, way, 2.01, nil); got != nil {
		t.Fatalf("水平行程不足却跨过高点：%+v", got)
	}
	frame := &densePolarFrame{start: 200, longitudeStep: 2 * math.Pi / 1000}
	line := []vector{{}, {8, 0, 0}}
	if conveyorGradeCrest(nil, line, 1, nil) == nil || conveyorGradeCrest(nil, line, 1, frame) != nil {
		t.Fatal("经向收窄必须扣除不能使用的坡长")
	}
}

// TestTemplateGradeBends 职责：验证沿模板平面爬坡保留固定端。
// 使用：对照处理前的控制点。边界：拒绝无法到达的高差且不修改输入。
func TestTemplateGradeBends(t *testing.T) {
	way := []vector{{0, 0, 2}, {0, 0, 3}, {1, 0, 3}, {1, 3, 0}, {1, 3, .5}}
	saved := append([]vector(nil), way...)
	b := builder{}
	if got := b.conveyorTemplateWay(way); !reflect.DeepEqual(got, way) {
		t.Fatalf("默认模板受影响：%+v", got)
	}
	b.setting.DisableVerticalBelts = true
	got := b.conveyorTemplateWay(way)
	want := []vector{{0, 0, 2}, {1, 0, 2}, {1, 3, .5}}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(way, saved) {
		t.Fatalf("转点或原始锚点变化：%+v，原%+v", got, way)
	}
	if conveyorGradeBends([]vector{{}, {0, 0, 1}}, nil) != nil || conveyorGradeBends([]vector{{}, {1, 0, 1}}, nil) != nil {
		t.Fatal("端高不可达应拒绝")
	}
}

// TestTemplateGradeStripWires 职责：检查工艺板接线遵循坡度设置。
// 使用：对照同一布局在开关两侧的结果。边界：自由升降仍可复用原路径。
func TestTemplateGradeStripWires(t *testing.T) {
	w := stripWire{from: stripPort{tip: &placed{}, inner: &placed{a: vector{x: -1}}}, to: stripPort{tip: &placed{a: vector{x: 22, y: 3}}, inner: &placed{a: vector{x: 23, y: 3}}}}
	old := stripCurveChoices(w, false)
	steep := false
	for _, c := range old {
		steep = steep || !conveyorTemplateGradeClear(c.via)
	}
	elevated := false
	for _, c := range stripCurveChoices(w, true) {
		pieces := stripCurveParts(c.via)
		if !conveyorTemplateGradeClear(pieces) || !stripStraightEnds(w.from, w.to, pieces) {
			t.Fatalf("工艺板接驳坡度或真实端切线无效：%+v", pieces)
		}
		for _, v := range pieces {
			elevated = elevated || v.z > 0
		}
	}
	if !steep || !elevated {
		t.Fatal("测试未覆盖原陡坡及受限跨越")
	}
}

// TestTemplateGradeStationLeftover 职责：检查塔副产物的半层占位。
// 使用：复用已布置的回收带环境。边界：其它回收带不得重用占位。
func TestTemplateGradeStationLeftover(t *testing.T) {
	p, q := &placed{a: vector{16, 14, .5}}, &placed{a: vector{17, 14, .5}}
	p.record.ItemID, q.record.ItemID = 2001, 2001
	p.output = q
	q.output = &placed{a: vector{18, 14, 0}}
	q.output.record.ItemID = 2001
	b := builder{denseSpatial: true, policy: &assemblyPolicy{density: densityDense}}
	for _, limited := range []bool{false, true} {
		b.setting.DisableVerticalBelts = limited
		env, err := b.stationLeftoverEnvironment(context.Background(), []*placed{p, q, q.output}, vector{20, 18, 0})
		if err != nil {
			t.Fatal(err)
		}
		if env.reservedSpanClear(vector{17, 15, .5}, q.a, nil, nil) == limited {
			t.Fatalf("受限=%t 时未按真实半层接头核查", limited)
		}
		if !env.reservedSpanClear(vector{17, 15, 2}, vector{17, 14, 2}, nil, nil) {
			t.Fatal("误挡上方独立通路")
		}
	}
}
