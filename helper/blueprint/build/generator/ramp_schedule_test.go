package generator

// 文件职责：固定缓坡下的候选优先级和救援覆盖范围。
// 使用：与普通设置逐组比较。边界：只检查调度，成图仍需完整的实物验收。

import (
	"slices"
	"testing"

	core "DysonSphereBox/helper/blueprint/build/core"
)

// TestStationRampTrialOrder 职责：有外置解时减少狭窄塔位试装，无解时仍尝试原先的所有凹位。
// 使用：验证普通设置、专用汇入塔与缺少外置方案的情况。边界：同一组的窗口不能提前终止或扩大。
func TestStationRampTrialOrder(t *testing.T) {
	spec := func(n int) core.StationCandidateSpec {
		return core.StationCandidateSpec{Kind: "mall-machine-cells", MallCells: core.MallCellSpec{MachinesPerCell: n, TowerInfill: true}}
	}
	standard := []core.StationCandidateSpec{spec(3), spec(4), {Kind: "mall-machine-cells"}}
	regular := []stationTrialSet{{"mall", "finite"}, {"mall-alternate", "settled"}, {"general", "settled"}}
	advanced := []stationTrialSet{regular[2], regular[0], regular[1]}
	if got := stationTrialOrder(standard, true); !slices.Equal(got, advanced) {
		t.Fatal(got)
	}
	if got := stationTrialOrder(standard, false); !slices.Equal(got, regular) {
		t.Fatal(got)
	}
	if got := stationTrialOrder(standard[:2], true); !slices.Equal(got, regular[:2]) {
		t.Fatal(got)
	}
	standard = append(standard, core.StationCandidateSpec{Kind: "mall-machine-cells", MallCells: core.MallCellSpec{FanInTower: true}})
	if got := stationTrialOrder(standard, true); !slices.Equal(got, []stationTrialSet{regular[0], regular[2], regular[1]}) {
		t.Fatal(got)
	}
}

// TestDistributorRampRescues 职责：保持单区、地面、主配送组的正常比较。
// 使用：只有多分区街道的条件救援允许在有解时省略。边界：不改变既有依赖、排除码或原规格下标。
func TestDistributorRampRescues(t *testing.T) {
	fallback := core.DistributorFallback{AfterGroups: []string{"street"}, RequireNoSuccess: true, RequireFailure: true, ExcludedFailureCode: "excluded"}
	specs := []core.DistributorCandidateSpec{
		{Topology: core.DistributorDenseDetached, GroupID: "street", Street: true},
		{Topology: core.DistributorDenseBlackbox, GroupID: "ground", Ground: true, Fallback: fallback},
		{Topology: core.DistributorDenseDetached, GroupID: "single", Street: true, Groups: 1, Fallback: fallback},
		{Topology: core.DistributorDenseDetached, GroupID: "multi", Street: true, Groups: 2, Fallback: fallback},
		{Topology: core.DistributorDenseDetached, GroupID: "multi", Street: true, Groups: 2, Fallback: fallback},
		{Topology: core.DistributorDenseDetached, GroupID: "primary", Street: true, Groups: 2},
	}
	for _, limited := range []bool{false, true} {
		groups, err := distributorGroups(specs, limited)
		if err != nil || len(groups) != 5 {
			t.Fatalf("分组错误 %v %v", groups, err)
		}
		for i, g := range groups {
			if g.OnlyIfUnsolved != (limited && i == 3) {
				t.Fatalf("组触发错误 %d %v", i, g)
			}
		}
		g := groups[3]
		if len(g.Items) != 2 || g.Items[0]["index"] != 3 || g.Items[1]["index"] != 4 || !slices.Equal(g.AfterNoSuccess, fallback.AfterGroups) || !slices.Equal(g.ExcludeFailureCodes, []string{"excluded"}) {
			t.Fatal(g)
		}
	}
}
