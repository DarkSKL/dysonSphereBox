package planet

// 职责：核对后一档能使用上一档追加矿机，及合同变化仍须重算；使用：矿区回放回归；边界：夹具不运行整单。

import (
	"context"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/industryplan"
)

// TestMiningWitnessUsesExtraMiner 验证旧本地塔承担新出口，未覆盖需求执行原选址。
func TestMiningWitnessUsesExtraMiner(t *testing.T) {
	input := miningPartialInput(60)
	input.Resources.SHA256 = "fixture"
	input.Resources.Tick = 123
	input.Plan.Power = &industryplan.PowerPlan{ExternalGridMW: 100}
	input.Options.MaximizeMiningOutput = true
	input.Options.MiningStationLimit = 4
	base, err := Generate(WithMiningWitness(t.Context(), nil), input)
	if err != nil || len(base.Mining) < 2 || base.MiningWitness() == nil {
		t.Fatalf("基础单未保留扩采实体：%v，矿机 %d", err, len(base.Mining))
	}
	witness := base.MiningWitness()
	key := miningWitnessKeyFor(input.Plan.Mines[0])
	two := witness.routes[key]
	if len(two) < 2 || two[0].objects[1].Building.Parameters[2] != 0 {
		t.Fatal("基础单缺少原本地供给塔")
	}
	newRate := two[0].rate + 1
	input.Plan.Mines[0].RatePerMinute = newRate
	input.Plan.Ports = []industryplan.Port{{ItemID: key.item, Kind: "export", RatePerMinute: newRate}}
	input.Options.MaximizeMiningOutput = false
	ctx := WithMiningWitness(t.Context(), witness)
	applied := false
	load, err := SurveySourceLoad(context.WithValue(ctx, miningWitnessUsedKey{}, &applied), input)
	if err != nil || !applied || load.towers != 2 {
		t.Fatalf("预检没有使用上一档追加矿机：%v, used=%t, load=%+v", err, applied, load)
	}
	result, err := Generate(ctx, input)
	if err != nil || len(result.Mining) != 2 {
		t.Fatalf("完整施工未复用矿区：%v，矿机=%d", err, len(result.Mining))
	}
	if !reflect.DeepEqual(result.Mining[1].VeinIDs, two[1].veins) || result.Mining[1].Position != two[1].objects[0].First {
		t.Fatal("没有使用上一档实际追加矿机")
	}
	doc, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, mine := range result.Mining {
		tower := doc.Buildings[mine.BuildingIndex+1]
		if tower.ItemID != 2104 || tower.Parameters[2] != 1 {
			t.Fatal("真实蓝图没有按新合同设置远程出口")
		}
	}
	if two[0].objects[1].Building.Parameters[2] != 0 {
		t.Fatal("重放改写了原凭证")
	}
	input.Plan.Mines[0].RatePerMinute = 1e6
	if startMiningWitness(ctx, input) != nil {
		t.Fatal("证明不足仍进入回放")
	}
	_, a := SurveySourceLoad(ctx, input)
	_, b := SurveySourceLoad(t.Context(), input)
	if a == nil || b == nil || a.Error() != b.Error() {
		t.Fatalf("缺矿回退和原合同不同：%v / %v", a, b)
	}
}
