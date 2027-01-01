package quant

// 文件职责：保留精确入参、配方选择与交付选择的规范指纹。使用：生成方案标识。边界：不对空扩展或等价分数重复计数。

import (
	"math/big"
	"sort"
	"strings"
)

// buildCanonicalRequestFingerprint 职责：构造包含无损最简分数的规范请求指纹对象；使用：Solve 生成 PlanID；边界：区分投影到同一 float64 的不同精确入参，并忽略扩展字段 omitted/null/[] 差异。
func buildCanonicalRequestFingerprint(
	d *Dataset,
	req Request,
	settings Settings,
	explicitTargetOrder []int,
	explicitDemands map[int]*big.Rat,
	fixedSupplies map[int]parsedFixedSupply,
	pinnedRecipes map[int]parsedPinnedRecipe,
) interface{} {
	type targetEntry struct {
		ItemID int    `json:"itemId"`
		Rate   string `json:"rate"`
	}
	type supplyEntry struct {
		ItemID int    `json:"itemId"`
		Mode   string `json:"mode"`
		Rate   string `json:"rate"`
	}
	type pinEntry struct {
		RecipeID       int    `json:"recipeId"`
		MainItemID     int    `json:"mainItemId"`
		Runs           string `json:"runs"`
		DeliverProduct *bool  `json:"deliverProduct,omitempty"`
	}
	type extEntry struct {
		RecipeID       int    `json:"recipeId"`
		MainItemID     int    `json:"mainItemId"`
		ConsumeItemID  int    `json:"consumeItemId,omitempty"`
		Role           string `json:"role"`
		DeliverProduct bool   `json:"deliverProduct,omitempty"`
	}
	targets := make([]targetEntry, 0, len(explicitTargetOrder))
	for _, id := range explicitTargetOrder {
		targets = append(targets, targetEntry{ItemID: id, Rate: explicitDemands[id].RatString()})
	}
	supplyIDs := make([]int, 0, len(fixedSupplies))
	for id := range fixedSupplies {
		supplyIDs = append(supplyIDs, id)
	}
	sort.Ints(supplyIDs)
	supplies := make([]supplyEntry, 0, len(supplyIDs))
	for _, id := range supplyIDs {
		fs := fixedSupplies[id]
		supplies = append(supplies, supplyEntry{ItemID: id, Mode: fs.mode, Rate: fs.rate.RatString()})
	}
	pinIDs := make([]int, 0, len(pinnedRecipes))
	for rIdx := range pinnedRecipes {
		pinIDs = append(pinIDs, rIdx)
	}
	sort.Ints(pinIDs)
	pins := make([]pinEntry, 0, len(pinIDs))
	for _, rIdx := range pinIDs {
		p := pinnedRecipes[rIdx]
		pins = append(pins, pinEntry{RecipeID: d.Recipes[rIdx].ID, MainItemID: p.mainItemID, Runs: p.runs.RatString(), DeliverProduct: p.deliverProduct})
	}
	exts := make([]extEntry, 0, len(req.Extensions))
	for _, ext := range req.Extensions {
		role := strings.TrimSpace(strings.ToLower(ext.Role))
		if role == "" {
			role = "forward"
		}
		exts = append(exts, extEntry{RecipeID: ext.RecipeID, MainItemID: ext.MainItemID, ConsumeItemID: ext.ConsumeItemID, Role: role, DeliverProduct: ext.DeliverProduct})
	}
	sort.Slice(exts, func(i, j int) bool {
		if exts[i].RecipeID != exts[j].RecipeID {
			return exts[i].RecipeID < exts[j].RecipeID
		}
		if exts[i].MainItemID != exts[j].MainItemID {
			return exts[i].MainItemID < exts[j].MainItemID
		}
		if exts[i].ConsumeItemID != exts[j].ConsumeItemID {
			return exts[i].ConsumeItemID < exts[j].ConsumeItemID
		}
		if exts[i].Role != exts[j].Role {
			return exts[i].Role < exts[j].Role
		}
		return !exts[i].DeliverProduct && exts[j].DeliverProduct
	})
	return struct {
		Dataset       string        `json:"dataset"`
		DataVersion   string        `json:"dataVersion"`
		Targets       []targetEntry `json:"targets"`
		FixedSupplies []supplyEntry `json:"fixedSupplies,omitempty"`
		PinnedRecipes []pinEntry    `json:"pinnedRecipes,omitempty"`
		Extensions    []extEntry    `json:"extensions,omitempty"`
		Scheme        Scheme        `json:"scheme"`
		Settings      Settings      `json:"settings"`

		// DeliverItemIDs 职责：把交付意图纳入方案身份；使用：以已验证的规范顺序参与哈希；边界：空值省略以保持历史指纹。
		DeliverItemIDs []int `json:"deliverItemIds,omitempty"`
	}{
		Dataset:        d.Info.Key,
		DataVersion:    d.Info.DataVersion,
		Targets:        targets,
		FixedSupplies:  supplies,
		PinnedRecipes:  pins,
		Extensions:     exts,
		Scheme:         req.Scheme,
		Settings:       settings,
		DeliverItemIDs: req.DeliverItemIDs,
	}
}
