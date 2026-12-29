package build

// 文件职责：验证密铺大厂同一原料多带并行时的试装次序和回退关系。
// 使用：候选枚举纯逻辑回归。边界：不构建设施，不替代整厂规则与原生落地验证。

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"DysonSphereBox/helper/quant"
)

// supplyWindowInput 职责：构造刚越过单带上限的大厂输入。
// 使用：选区和规模门槛测试。边界：数值只代表测试用输入，装备带宽由生产代码查表。
func supplyWindowInput() *PreparedInput {
	return &PreparedInput{
		request: Request{
			Mode: 2, Density: densityDense,
			Setting:       Setting{BeltLv: 3},
			SurfaceLayout: &SurfaceLayout{Mode: "explicitTropic", LatitudeZone: "equator", ExpandAdjacent: true, polarRoot: true},
			search:        &LayoutSearchPolicy{LargeLayoutThreshold: 256, NativeWindowRows: []int{64, 80, 96, 112}},
			productions:   []productionLine{{}},
			Plan:          quant.Result{MachineCount: 256, RawInputs: []quant.ItemRate{{ItemID: 1001, RatePerMinute: 1801}}},
		},
		nativeWorkload: 256,
		geometry:       SurfaceCandidateSpec{ExpandAdjacent: true},
	}
}

// TestDistributorSupplyWindow 职责：区分真实外供多带、规模、工序及授权窗口。
// 使用：覆盖大厂门槛两侧和原地理分支。边界：多工序原有的邻带优先条件仍有效。
func TestDistributorSupplyWindow(t *testing.T) {
	if input := supplyWindowInput(); !input.preferDistributorSupplyCells() || !input.PreferAdjacentWindow() {
		t.Fatal("合资格的单工序大厂没有进入已授权首窗")
	}
	for name, edit := range map[string]func(*PreparedInput){
		"一条带够用": func(i *PreparedInput) { i.request.Plan.RawInputs[0].RatePerMinute = 1800 },
		"设备数不足": func(i *PreparedInput) { i.request.Plan.MachineCount -= 3 },
		"明确平面":  func(i *PreparedInput) { i.request.SurfaceLayout.Mode = "planar" },
		"无权扩带":  func(i *PreparedInput) { i.request.SurfaceLayout.ExpandAdjacent = false },
		"窗口未满":  func(i *PreparedInput) { i.request.search.NativeWindowRows[0] = 96 },
		"常规布局":  func(i *PreparedInput) { i.request.Density = densityStandard },
		"非配送":   func(i *PreparedInput) { i.request.Mode = 1 },
		"边缘选区":  func(i *PreparedInput) { i.request.SurfaceLayout.LatitudeZone = "equator-north" },
		"未知选区":  func(i *PreparedInput) { i.request.SurfaceLayout.LatitudeZone = "invalid" },
	} {
		t.Run(name, func(t *testing.T) {
			input := supplyWindowInput()
			edit(input)
			if input.preferDistributorSupplyCells() {
				t.Fatal("扩大了局部单元的试装范围")
			}
		})
	}
	input := supplyWindowInput()
	input.request.productions = append(input.request.productions, productionLine{})
	if input.preferDistributorSupplyCells() || !input.PreferAdjacentWindow() {
		t.Fatal("原多工序窗口顺序被覆盖")
	}
}

// TestDistributorSupplyFallback 职责：验证新首项复用已有大厂参数，原组和依赖不变。
// 使用：覆盖完整拓扑枚举及取消边界。边界：局部无解不能成为跳过旧组的理由。
func TestDistributorSupplyFallback(t *testing.T) {
	input := supplyWindowInput()
	primary := DistributorCandidateSpec{GroupID: "dense-blackbox", Topology: DistributorDenseBlackbox, Scale: .85, Order: 2}
	street := DistributorCandidateSpec{GroupID: "dense-blackbox-street", Topology: DistributorDenseBlackbox, Scale: .85, Order: 2, Street: true, Clearance: .04}
	ground := DistributorCandidateSpec{GroupID: "dense-blackbox-ground", Topology: DistributorDenseBlackbox, Scale: .85, Order: 2, Ground: true, Fallback: distributorFallback([]string{primary.GroupID, street.GroupID})}
	original := []DistributorCandidateSpec{primary, street, ground}
	got := prioritizeLargeDistributor(input, append([]DistributorCandidateSpec(nil), original...))
	if len(got) != len(original)+2 {
		t.Fatalf("规格数 %d", len(got))
	}
	local, lead := got[0], got[1]
	if !local.LargeField || !local.Ground || !local.ProductionPacking.LocalSupplyCells || len(local.Fallback.AfterGroups) > 0 || local.GroupID == lead.GroupID {
		t.Fatalf("首项未沿用原大厂验收路径 %+v", local)
	}
	if !reflect.DeepEqual(lead.Fallback, DistributorFallback{AfterGroups: []string{local.GroupID}, RequireNoSuccess: true, RequireFailure: true}) {
		t.Fatalf("旧大厂组的任意实际失败回退有误 %+v", lead.Fallback)
	}
	local.GroupID = lead.GroupID
	local.ProductionPacking.LocalSupplyCells = false
	lead.Fallback = DistributorFallback{}
	if !reflect.DeepEqual(local, lead) {
		t.Fatal("局部供给以外的大厂参数被改写")
	}
	original[0].Fallback = distributorFallback([]string{lead.GroupID})
	original[1].Fallback = distributorFallback([]string{lead.GroupID})
	if !reflect.DeepEqual(got[2:], original) {
		t.Fatal("原候选或地面备用依赖发生变化")
	}
	for _, spec := range got {
		if err := validateDistributorSpec(input, spec); err != nil {
			t.Fatal(err)
		}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, stop := context.WithDeadline(context.Background(), time.Unix(1, 0))
	defer stop()
	for _, ctx := range []context.Context{cancelled, expired} {
		out, err := normalizeDistributorCandidateSpecs(ctx, input, got)
		if out != nil || !errors.Is(err, ctx.Err()) {
			t.Fatalf("取消后发布了候选或改写错误 %v", err)
		}
	}
	if got := prioritizeLargeDistributor(input, []DistributorCandidateSpec{street}); !reflect.DeepEqual(got, []DistributorCandidateSpec{street}) {
		t.Fatal("在未配置独立黑盒时派生了地面供给")
	}
}

// TestDistributorSupplyLoad 职责：在同一大厂门槛两侧按真实原料量判定所需带口。
// 使用：刚好满带和多出一份的边界。边界：不合计不同原料，不修改机器计数和装备约束。
func TestDistributorSupplyLoad(t *testing.T) {
	input := supplyWindowInput()
	input.request.Plan.MachineCount -= 3
	input.nativeWorkload -= 3
	input.request.Plan.RawInputs[0].RatePerMinute = 3600
	input.request.Plan.RawInputs = append(input.request.Plan.RawInputs, quant.ItemRate{ItemID: 1002, RatePerMinute: 1801})
	if input.preferDistributorSupplyCells() || largeDistributorField(input) {
		t.Fatal("两个恰好两带的物料不能当作需要三带的单种供料")
	}
	input.request.Plan.RawInputs[0].RatePerMinute++
	if !input.preferDistributorSupplyCells() || !largeDistributorField(input) || !input.PreferAdjacentWindow() {
		t.Fatal("实际三带供料已达到大厂门槛")
	}
	if input.request.Plan.MachineCount != 253 || input.request.Setting.BeltLv != 3 {
		t.Fatal("估算实体负担不能改写真实生产参数")
	}
}
