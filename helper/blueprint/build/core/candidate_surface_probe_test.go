package build

// 文件职责：回归狭窄纬带的塔厂试装顺序。使用：快速核查无权限时的分支和首窗来源。边界：真实产线的完整放置仍由工作流验收。

import (
	"context"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestAdjacentStationProbeUsesFirstAuthorizedWindow 职责：确保试装只取得完整枚举的首个合法窗口。使用：调整候选顺序时比较中心与边缘。边界：未授权邻带、平面或足够宽的单带不触发试装。
func TestAdjacentStationProbeUsesFirstAuthorizedWindow(t *testing.T) {
	shape, search := DefaultLayoutShapePolicy(), DefaultLayoutSearchPolicy()
	layout := SurfaceLayout{Mode: "explicitTropic", LatitudeZone: "ring4-north-center", GridSegment: 200, ExpandAdjacent: true}
	input := &PreparedInput{request: Request{Mode: 3, Density: densityDense, SurfaceLayout: &layout, Plan: quant.Result{MachineCount: 50}, shape: &shape, search: &search}, nativeWorkload: 80}
	for _, zone := range []string{"ring4-north-center", "ring3-south-north"} {
		layout.LatitudeZone = zone
		if !input.PreferAdjacentWindow() {
			t.Fatalf("%s 未优先试装跨带塔厂", zone)
		}
		options := DefaultSurfaceSearchOptions()
		options.Strategy, options.ExpandAdjacent, options.AdjacentDepths = "native", true, []int{1, 2, 3}
		all, err := EnumerateSurfaceCandidates(context.Background(), input, options)
		if err != nil || len(all) < 2 {
			t.Fatalf("缺少合法备用窗口：%v", err)
		}
		options.FirstWindowOnly = true
		probe, err := EnumerateSurfaceCandidates(context.Background(), input, options)
		if err != nil || len(probe) != 1 || probe[0] != all[0] {
			t.Fatalf("首窗试装与完整枚举不一致：%v %v", probe, err)
		}
	}
	layout.ExpandAdjacent = false
	if input.PreferAdjacentWindow() {
		t.Fatal("未允许邻带时不应试装")
	}
	layout.ExpandAdjacent, layout.LatitudeZone = true, "equator"
	if input.PreferAdjacentWindow() {
		t.Fatal("足够宽的赤道带仍应优先比较单带方案")
	}
}

// TestConnectedEdgeKeepsStrictFallback 职责：核对原生机排试装后仍保留原投影。使用：大厂赤道边缘的模式选择回归。边界：两个候选都必须留在指定单带内。
func TestConnectedEdgeKeepsStrictFallback(t *testing.T) {
	shape, search := DefaultLayoutShapePolicy(), DefaultLayoutSearchPolicy()
	layout := SurfaceLayout{Mode: "explicitTropic", LatitudeZone: "equator-south", GridSegment: 200}
	input := &PreparedInput{request: Request{Mode: 1, Density: densityDense, SurfaceLayout: &layout, Plan: quant.Result{MachineCount: 157}, shape: &shape, search: &search}, nativeWorkload: 157}
	options := DefaultSurfaceSearchOptions()
	options.Strategy, options.NativeEdgeFirst = "strict", true
	specs, err := EnumerateSurfaceCandidates(context.Background(), input, options)
	if err != nil || len(specs) != 2 || specs[0].Strategy != "native-window" || specs[0].ExpandAdjacent || specs[1].Strategy != "strict" {
		t.Fatalf("赤道边缘的单带候选错误：%+v, %v", specs, err)
	}
	layout.LatitudeZone = "equator"
	specs, err = EnumerateSurfaceCandidates(context.Background(), input, options)
	if err != nil || len(specs) != 1 || specs[0].Strategy != "strict" {
		t.Fatalf("赤道中心应沿用原投影：%+v, %v", specs, err)
	}
}
