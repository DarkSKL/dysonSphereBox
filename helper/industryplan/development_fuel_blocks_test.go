package industryplan

import (
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestDevelopmentFuelTailKeepsRatedBlocks 核对万件固定目标加一台人造恒星的燃料后，完整制造块可保持合同。
func TestDevelopmentFuelTailKeepsRatedBlocks(t *testing.T) {
	req := quant.Request{Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 10000}}}
	assertDevelopmentFuelBlocks(t, req, 1012.2)
}

func assertDevelopmentFuelBlocks(t *testing.T, req quant.Request, priorFuel float64) {
	t.Helper()
	data, err := quant.LoadVanillaDataset(req.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	name := data.ByID[expansionDiamondID].Name
	if req.Scheme.ItemRecipeChoices == nil {
		req.Scheme.ItemRecipeChoices = map[string]int{}
	}
	req.Scheme.ItemRecipeChoices[name] = developmentRecipeIndex(data, name, kimberliteRecipeID)
	check := func(quant.Result) error { return nil }
	solve := func(rated bool, amount float64) quant.Result {
		t.Helper()
		fuel := fuelQuantifier{request: req, ratedBlocks: rated}
		got, err := fuel.resolve(t.Context(), []quant.ItemRate{{ItemID: 1803, RatePerMinute: amount}}, check)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	different := func(a, b quant.Result) (count, prefix int) {
		ids := productionBlockIDs(a.Productions)
		previous := make(map[string]quant.Production, len(a.Productions))
		for i, id := range ids {
			previous[id] = a.Productions[i]
		}
		for i, id := range productionBlockIDs(b.Productions) {
			if old, ok := previous[id]; ok && !reflect.DeepEqual(old, b.Productions[i]) {
				count++
				if old.MachineCount == 32 && i+1 < len(b.Productions) && b.Productions[i+1].RecipeID == old.RecipeID &&
					b.Productions[i+1].MainItemID == old.MainItemID {
					prefix++
				}
			}
		}
		return count, prefix
	}
	inputs := []float64{priorFuel, priorFuel + .6}
	ordinary, rated := make([]quant.Result, 2), make([]quant.Result, 2)
	for i, amount := range inputs {
		ordinary[i], rated[i] = solve(false, amount), solve(true, amount)
		assertDevelopmentFuelFlows(t, data, ordinary[i], rated[i])
		if rated[i].Targets[0] != req.Targets[0] || rated[i].Targets[1].RatePerMinute != amount {
			t.Fatal("改变了原交付或辅助燃料目标")
		}
	}
	baseCount, basePrefix := different(ordinary[0], ordinary[1])
	ratedCount, ratedPrefix := different(rated[0], rated[1])
	t.Logf("等比例改变 %d 块（中间满块 %d），额定切分改变 %d 块（中间满块 %d）", baseCount, basePrefix, ratedCount, ratedPrefix)
	if basePrefix == 0 || ratedPrefix >= basePrefix || ratedCount >= baseCount {
		t.Fatal("额定切分未消除燃料尾量引起的重复整块重算")
	}
}

func assertDevelopmentFuelFlows(t *testing.T, data *quant.Dataset, ordinary, rated quant.Result) {
	t.Helper()
	type key struct{ recipe, product, item, kind int }
	totals := func(result quant.Result) map[key]float64 {
		m := map[key]float64{}
		for _, row := range result.Productions {
			if _, err := quant.ValidatedProductionCapacity(data, row); err != nil {
				t.Fatalf("制造块不符原版额定：%v", err)
			}
			k := key{recipe: row.RecipeID, product: row.MainItemID}
			m[k] += row.OutputCount
			m[key{k.recipe, k.product, 0, 1}] += float64(row.MachineCount)
			m[key{k.recipe, k.product, 0, 2}] += row.PowerMW
			for _, port := range row.Inputs {
				m[key{k.recipe, k.product, port.ItemID, 3}] += port.RatePerMinute
			}
			for _, port := range row.Outputs {
				m[key{k.recipe, k.product, port.ItemID, 4}] += port.RatePerMinute
			}
		}
		return m
	}
	before, after := totals(ordinary), totals(rated)
	if !reflect.DeepEqual(ordinary.RawInputs, rated.RawInputs) || len(before) != len(after) {
		t.Fatal("切分改变了原矿或生产项集合")
	}
	for id, want := range before {
		got, ok := after[id]
		if !ok || math.Abs(got-want) > quant.FlowTolerance(got, want) {
			t.Fatalf("切分未守恒 %v：%g / %g", id, got, want)
		}
	}
}
