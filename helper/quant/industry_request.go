package quant

// 文件职责：为跨星规划附加存档解锁、直采和可选加工约束。使用：主订单及燃料重算。边界：普通量化请求未指定时沿用默认配方。

import (
	"fmt"
	"maps"
	"slices"
	"time"
)

// materialSolveTimeout 职责：限定量化耗时；使用：正式求解与候选预览；边界：调用方可提供更短的截止时间。
const materialSolveTimeout = 5 * time.Second

// WithUnlockedRecipes 职责：限定实际制造可用的配方；使用：读取存档科技后传入查询函数；边界：返回独立请求，nil 保留普通量化行为。
func (req Request) WithUnlockedRecipes(unlocked func(int) bool) Request {
	req.recipeUnlocked = unlocked
	return req
}

// WithByproductProducts 职责：开启按列表顺序消耗原订单余料的可选工序；使用：提交产业请求时设置候选产品；边界：空列表关闭，不改变原订单净交付。
func (req Request) WithByproductProducts(productIDs []int, onlySurplusInputs bool) Request {
	req.byproductProducts = slices.Clone(productIDs)
	req.onlySurplusInputs = onlySurplusInputs
	return req
}

// WithByproductOutputLimits 职责：按实际施工条件限制可选产量；使用：产业规划重试；边界：保留候选顺序与补料设置，零表示本次不加工该产品。
func (req Request) WithByproductOutputLimits(limits map[int]float64) Request {
	req.byproductOutputLimits = maps.Clone(limits)
	return req
}

// unlockedChoices 职责：替换尚未解锁的默认制造配方；使用：存档模式构图前；边界：保留玩家显式选择，实际执行时再报告锁定配方，外供及未使用的配方不阻塞规划。
func (req Request) unlockedChoices(d *Dataset) map[string]int {
	choices := maps.Clone(req.Scheme.ItemRecipeChoices)
	for name, indices := range d.Choices {
		if len(indices) == 0 || choices[name] != 0 || req.Settings.MineralizeList[name] || slices.Contains(req.Settings.DirectResourceItemIDs, d.ByName[name].ID) || req.recipeUnlocked(d.Recipes[indices[0]].ID) {
			continue
		}
		alternative := slices.IndexFunc(indices, func(i int) bool { return req.recipeUnlocked(d.Recipes[i].ID) })
		if alternative >= 0 {
			if choices == nil {
				choices = make(map[string]int)
			}
			choices[name] = alternative + 1
		}
	}
	return choices
}

// directResources 核验可制造物品的地面直采来源。使用：主订单和原矿下界采用同一来源。边界：不将玩家外供、限额输入或指定制造配方当成采矿。
func (req Request) directResources(d *Dataset) (map[int]bool, error) {
	direct := make(map[int]bool, len(req.Settings.DirectResourceItemIDs))
	for _, id := range req.Settings.DirectResourceItemIDs {
		item, ok := d.ByID[id]
		if !ok || len(d.Choices[item.Name]) == 0 {
			return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("物品 %d 没有可切换的制造配方", id))
		}
		if !d.HasGroundSource(id) {
			return nil, qerror("Q_E_BAD_REQUEST", item.Name+"没有矿机或抽水站采集来源")
		}
		if req.Settings.MineralizeList[item.Name] || slices.ContainsFunc(req.FixedSupplies, func(f FixedSupply) bool { return f.ItemID == id }) {
			return nil, qerror("Q_E_BAD_REQUEST", item.Name+"不能同时直接采集和由玩家外供")
		}
		if req.Scheme.ItemRecipeChoices[item.Name] != 0 || slices.ContainsFunc(req.PinnedRecipes, func(p PinnedRecipe) bool { return p.MainItemID == id }) || slices.ContainsFunc(req.Extensions, func(e RecipeExtension) bool { return e.MainItemID == id }) {
			return nil, qerror("Q_E_BAD_REQUEST", item.Name+"不能同时直接采集和指定制造配方")
		}
		direct[id] = true
	}
	return direct, nil
}
