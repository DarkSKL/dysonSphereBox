package industryplan

// 文件职责：核对同一固定域的几何证书只排除缺煤的具体配方。使用：扩产分支回归。
// 边界：供给覆盖及单星几何另由施工层验证。

import (
	"context"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestFixedCoalShortfallBranches 保留同时使用金伯利和天然晶体的可行分支，换工艺复用同一域证书。
func TestFixedCoalShortfallBranches(t *testing.T) {
	dataset, err := quant.LoadVanillaDataset("")
	if err != nil {
		t.Fatal(err)
	}
	diamond := dataset.ByID[1112].Name
	kimberlite := slices.IndexFunc(dataset.Choices[diamond], func(i int) bool { return dataset.Recipes[i].ID == kimberliteRecipeID }) + 1
	if kimberlite == 0 {
		t.Fatal("缺少金伯利配方")
	}
	mining := MiningSettings{FacilityID: 2316, MaximizeOutput: true, FacilityMultiplier: 1, SpeedMultiplier: 1.5}
	q := Request{Mining: mining, Quant: quant.Request{Targets: []quant.Target{{ItemID: 1112, RatePerMinute: 240}, {ItemID: organicCrystalID, RatePerMinute: 240}, {ItemID: coalItemID, RatePerMinute: 60}}}}
	prior := Result{Verified: true, miningSnapshotID: "同档", Actuals: map[int64]PlanetActual{1: {ConnectedMining: map[int]float64{coalItemID: 50}}}}
	calls := 0
	proof := &fixedMiningProof{world: World{SnapshotID: prior.miningSnapshotID, Planets: []Planet{{ID: 1}}, FixedMiningUpper: func(_ context.Context, sites []Planet, item int, m MiningSettings) (map[int64]float64, error) {
		calls++
		if len(sites) != 1 || sites[0].ID != 1 || item != coalItemID || m != mining {
			t.Fatalf("不相符的矿区 %v %d %+v", sites, item, m)
		}
		return map[int64]float64{1: 100}, nil
	}}}
	ctx := context.WithValue(t.Context(), fixedMiningProofKey{}, proof)
	for _, useCrystal := range []bool{false, true} {
		for _, useKimberlite := range []bool{false, true} {
			req := q
			if useCrystal {
				req.Quant.Settings.DirectResourceItemIDs = []int{organicCrystalID}
			}
			if useKimberlite {
				req.Quant.Scheme.ItemRecipeChoices = map[string]int{diamond: kimberlite}
			}
			base, err := quant.Solve(ctx, req.Quant)
			if err != nil {
				t.Fatal(err)
			}
			blocked, excluded := fixedCoalShortfall(ctx, &req, base, &prior)
			if excluded == (useCrystal && useKimberlite) || excluded && (len(blocked.ResourceGaps) != 1 || blocked.ResourceGaps[0].ShortfallPerMinute <= 0) {
				t.Fatalf("天然晶体=%t 金伯利=%t 主线原料=%+v 错误的工艺判定 %+v", useCrystal, useKimberlite, base.RawInputs, blocked.ResourceGaps)
			}
		}
	}
	if calls != 1 {
		t.Fatalf("同一域重新勘察 %d 次", calls)
	}
}

// TestFixedCoalCeilingInAssignment 核对同域已知不可接的煤量不会再派给该星，其它矿和没有证书的星继续按地质计。
func TestFixedCoalCeilingInAssignment(t *testing.T) {
	c := candidate{req: Request{Mining: MiningSettings{FacilityID: 2316, SpeedMultiplier: 1.5, FacilityMultiplier: 1, CoveredVeins: 12}, coalMiningUpper: map[int64]float64{1: 720, 2: 0}}}
	res := Resource{Kind: "solid", Source: "saved", ItemID: coalItemID, Count: 16}
	for id, want := range map[int64]float64{1: 720, 2: 0, 3: 1440} {
		got, _, _ := c.miningCapacity(id, res, 1500)
		if got != want {
			t.Fatalf("星%d煤上界 %g，期望 %g", id, got, want)
		}
	}
	res.ItemID = 1001
	if got, _, _ := c.miningCapacity(2, res, 1500); got != 1440 {
		t.Fatalf("铁矿受到了煤矿上界的限制 %g", got)
	}
}
