package planet

// 职责：比较缺电时同一扩采前缀与整星重新落位的结果；使用：定向回归；边界：使用单星夹具。

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/industryplan"
)

// TestClusterPowerPrefixMatchesLayoutRetry 核对实装缺电、短前缀通过与必需采集仍缺电三种情况。
func TestClusterPowerPrefixMatchesLayoutRetry(t *testing.T) {
	ctx := t.Context()
	input := miningPartialInput(60)
	input.Plan.Power = &industryplan.PowerPlan{ExternalGridMW: 100}
	two, err := generateWithLayoutRetries(ctx, input, &clusterMining{limit: 1})
	if err != nil || len(two.Mining) != 2 {
		t.Fatalf("两台矿机缺少验证结果：%v", err)
	}
	input.Plan.Power.ExternalGridMW = two.Actual.Power.RequiredMW + .0001
	unlimited := clusterMining{limit: math.MaxInt}
	_, err = generateWithLayoutRetries(ctx, input, &unlimited)
	var power *industryplan.PowerLoadError
	if !errors.As(err, &power) || unlimited.placed <= 1 {
		t.Fatalf("夹具没有复现额外矿机导致的缺电：%v，追加 %d", err, unlimited.placed)
	}
	limit := clusterMining{limit: math.MaxInt, trimPower: true}
	candidate, err := generateWithLayoutRetries(ctx, input, &limit)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := generateWithLayoutRetries(ctx, input, &clusterMining{limit: 1})
	if err != nil || !reflect.DeepEqual(candidate.Mining, replayed.Mining) ||
		!reflect.DeepEqual(candidate.Actual.Ports, replayed.Actual.Ports) ||
		!reflect.DeepEqual(candidate.Actual.Power, replayed.Actual.Power) ||
		!reflect.DeepEqual(candidate.ItemCounts, replayed.ItemCounts) ||
		candidate.Anchor != replayed.Anchor {
		t.Fatalf("短前缀与原落位的矿机、端口、供电或蓝图摘要不同：%v", err)
	}
	candidateDoc, err := blueprint.Decode(candidate.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	replayedDoc, err := blueprint.Decode(replayed.Blueprint, true)
	if err != nil || !reflect.DeepEqual(candidateDoc.Buildings, replayedDoc.Buildings) ||
		!reflect.DeepEqual(candidateDoc.Areas, replayedDoc.Areas) {
		t.Fatalf("两条路径的实际原版建筑、连接与施工区域不同：%v", err)
	}
	input.Plan.Power.ExternalGridMW = .01
	_, err = generateWithLayoutRetries(ctx, input, &limit)
	if !errors.As(err, &power) {
		t.Fatalf("必需矿机缺电时未保留补电反馈：%v", err)
	}
}
