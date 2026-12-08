package industryplan

import (
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestSpreadExpansionInputBlocks 用 1302→902 的旧煤链验证新增块不抢原煤出口，原候选仍可完整核验。
func TestSpreadExpansionInputBlocks(t *testing.T) {
	const exporter, consumer, other = 1302, 902, 703
	row := func(recipe, item, raw, machines int, input, mw float64) quant.Production {
		return quant.Production{RecipeID: recipe, MainItemID: item, MachineID: 2302, MachineCount: machines, PowerMW: mw,
			Inputs: []quant.ItemRate{{ItemID: raw, RatePerMinute: input}}}
	}
	old := []quant.Production{row(17, 1109, coalItemID, 32, 1920, 28), row(17, 1109, coalItemID, 128, 7680, 112), row(17, 1109, coalItemID, 32, 1920, 28)}
	newRows := append(append([]quant.Production(nil), old...), row(17, 1109, coalItemID, 32, 1920, 28), row(16, 1114, 1007, 32, 960, 58))
	ids := productionBlockIDs(newRows)
	prior := Result{Verified: true, Planets: []PlanetPlan{
		{PlanetID: exporter, BlockIDs: ids[0:1], Plan: quant.Result{Productions: old[0:1]}},
		{PlanetID: consumer, BlockIDs: ids[1:2], Plan: quant.Result{Productions: old[1:2]}},
		{PlanetID: other, BlockIDs: ids[2:3], Plan: quant.Result{Productions: old[2:3]}},
	}, Actuals: map[int64]PlanetActual{
		exporter: {Ports: []Port{{ItemID: coalItemID, Kind: "export", PeerPlanetID: consumer, RatePerMinute: 6180}}},
		consumer: {Power: &PowerPlan{PowerMW: 400, RequiredMW: 240}}, other: {Power: &PowerPlan{PowerMW: 300, RequiredMW: 260}},
	}}
	world := map[int64]Planet{exporter: {Buildable: true}, consumer: {Buildable: true}, other: {Buildable: true}}
	policy := assignment{moves: map[string]int64{ids[0]: exporter, ids[1]: consumer, ids[2]: other, ids[3]: exporter, ids[4]: exporter}}
	best, changed := spreadExpansionInputBlocks(policy, prior, quant.Result{Productions: newRows}, world)
	if !changed || best.moves[ids[3]] != consumer || best.moves[ids[4]] != exporter || policy.moves[ids[3]] != exporter {
		t.Fatalf("只允许优先移动有已验同配方工地的增量煤组：%+v", best.moves)
	}
	for _, id := range ids[:3] {
		if best.moves[id] != policy.moves[id] {
			t.Fatalf("旧工区 %s 被改派", id)
		}
	}
	prior.Verified = false
	if skipped, ok := spreadExpansionInputBlocks(policy, prior, quant.Result{Productions: newRows}, world); ok || !reflect.DeepEqual(skipped.moves, policy.moves) {
		t.Fatal("未实际核验的前档不能充当分摊底稿")
	}
}
