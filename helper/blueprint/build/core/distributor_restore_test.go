package build

// 文件职责：核对多带负担触发的新首项不会删掉原有工序网候选。
// 使用：对照完整的旧主组、派生规格及原地面备用组。边界：验证枚举顺序，不伪造装配成功证据。

import (
	"reflect"
	"testing"
)

// TestDistributorSupplyRestoresConveyorSeed 职责：在单靠机器数量尚未达到门槛时恢复原策略表。
// 使用：比较优先组的后缀与原始枚举。边界：旧依赖链不变，局部设施失败不能压住原主组。
func TestDistributorSupplyRestoresConveyorSeed(t *testing.T) {
	input := supplyWindowInput()
	input.request.Plan.MachineCount--
	input.nativeWorkload--
	input.policy = &assemblyPolicy{}
	primary := DistributorCandidateSpec{Topology: DistributorDenseBlackbox, GroupID: "dense-blackbox", Scale: .85, Order: 2}
	street := DistributorCandidateSpec{Topology: DistributorDenseBlackbox, GroupID: "dense-blackbox-street", Scale: .85, Order: 2, Street: true, Clearance: .04}
	ground := DistributorCandidateSpec{Topology: DistributorDenseBlackbox, GroupID: "dense-blackbox-ground", Scale: .85, Order: 2, Ground: true, Fallback: distributorFallback([]string{primary.GroupID, street.GroupID})}
	raw := []DistributorCandidateSpec{primary, street, ground}
	before := planDistributorConveyors(input, raw)
	after := planDistributorConveyors(input, prioritizeLargeDistributor(input, append([]DistributorCandidateSpec(nil), raw...)))
	if len(before) != len(raw)+1 || before[0].ProductionPacking.ConveyorPlan == 0 || len(after) != len(before)+1 || after[0].GroupID != distributorSupplyGroup || !after[0].LargeField {
		t.Fatalf("工序网派生丢失或追加了无关机排，前 %d 后 %d", len(before), len(after))
	}
	for i := range before {
		if len(before[i].Fallback.AfterGroups) == 0 {
			before[i].Fallback = DistributorFallback{AfterGroups: []string{distributorSupplyGroup}, RequireNoSuccess: true, RequireFailure: true}
		}
	}
	if !reflect.DeepEqual(after[1:], before) {
		t.Fatal("回退未保留旧主组的全部派生、次序或备用依赖")
	}
	input.request.Plan.MachineCount++
	got := planDistributorConveyors(input, prioritizeLargeDistributor(input, append([]DistributorCandidateSpec(nil), raw...)))
	if len(got) != len(raw)+2 || got[1].GroupID != "large-distributor-field" {
		t.Fatal("在原本就按大厂处理的组中重复派发工序网")
	}
}
