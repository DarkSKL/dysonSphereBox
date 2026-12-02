package build

import (
	"context"
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestStationFrameRefinements 职责：验证窄排预算与真实球面窗口的交接，并给可能接线失败的回填保留完整高度候选。
func TestStationFrameRefinements(t *testing.T) {
	frame := &densePolarFrame{height: 96, compactLongitude: true, position: "center"}
	geometry := &finalizedGeometry{evidence: &finalizationEvidence{polarFrame: frame}}
	verified := VerifiedSnapshot{
		geometry:   GeometrySnapshot{data: geometry},
		validation: FinalValidation{data: &finalValidationData{geometry: geometry}},
	}
	base := StationCandidateSpec{Kind: "blackbox", Density: densityDense, MaterialOrder: true, LatitudeSpan: 56, NearbyInputPorts: true}
	want := base
	want.LatitudeSpan = 96
	infill := want
	infill.BackfillOuterRow = true
	trials := verified.StationFrameRefinements(base)
	if len(trials) != 2 || trials[0] != infill || trials[1] != want {
		t.Fatalf("应先试回填，再试同一窗口高度的原朝向：%+v", trials)
	}
	if len(verified.StationFrameRefinements(infill)) != 0 {
		t.Fatal("已回填布局不应再次试装")
	}
	frame.position = "north"
	if trials := verified.StationFrameRefinements(base); len(trials) != 1 || trials[0] != want {
		t.Fatalf("边缘窗口应保留纬度锚定，只扩展初排高度：%+v", trials)
	}
	if len(verified.StationFrameRefinements(want)) != 0 {
		t.Fatal("已使用全部纬向空间且没有回填候选，不应重复试装")
	}
	ordinary := base
	ordinary.Density = densityStandard
	if len(verified.StationFrameRefinements(ordinary)) != 0 {
		t.Fatal("普通模式不能启用超密度摆放")
	}
	geometry.evidence.polarFrame = nil
	if len(verified.StationFrameRefinements(base)) != 0 {
		t.Fatal("没有原生窗口时不能扩大初排高度")
	}
}

// TestNativeBackfillRollback 职责：核对试摆与回滚后的带端、货物和行朝向；边界：即使移动单元能放下，整场的固定落点也必须在实际窗口内。
func TestNativeBackfillRollback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fixedY float64
		move   bool
	}{
		{"固定带越过南界", -1, false},
		{"固定带越过北界", 32, false},
		{"回填到有效空位", 28, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := &densePolarFrame{height: 32, segments: 200, latitudeStep: math.Pi / 500, longitudeStep: math.Pi / 500,
				longitudeBudget: 40, position: "center", compactLongitude: true}
			belt := blueprint.Building{ItemID: 2003}
			moving := &placed{record: belt, a: vector{x: 15, y: 4}, b: vector{x: 26, y: 4}, nativeUnitScale: 1.05}
			moving.densityCargo.relative = vector{x: 2, y: 3, z: 4}
			fixed := &placed{record: belt, a: vector{x: 18, y: tc.fixedY}, b: vector{x: 18, y: tc.fixedY}}
			row := &transportRow{quarterTurns: 2}
			b := &builder{all: []*placed{moving, fixed}, polarFrame: frame,
				policy: &assemblyPolicy{density: densityDense, records: recordStationBlackbox}}
			before, fixedPosition := *moving, fixed.a
			units := []denseSpatialUnit{{entities: []*placed{moving}, row: row}, {entities: []*placed{fixed}}}
			b.backfillNativeStationEdge(context.Background(), units, false)

			if fixed.a != fixedPosition || fixed.b != fixedPosition {
				t.Fatal("试摆改变了固定单元的位置")
			}
			rotated := row.quarterTurns != 2
			if rotated != tc.move {
				t.Fatalf("实际旋转 %t，预期 %t", rotated, tc.move)
			}
			if !rotated && (moving.a != before.a || moving.b != before.b || moving.densityCargo.relative != before.densityCargo.relative ||
				moving.record.Yaw != before.record.Yaw || moving.record.Yaw2 != before.record.Yaw2 || moving.nativeUnitScale != before.nativeUnitScale) {
				t.Fatal("被拒绝的回填没有完整恢复实体")
			}
			if rotated && (moving.a == before.a || moving.densityCargo.relative == before.densityCargo.relative) {
				t.Fatal("回填后带端和货物相对坐标应随单元一起旋转")
			}
		})
	}
}
