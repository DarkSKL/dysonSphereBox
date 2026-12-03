package main

// 文件职责：从原版可制造目标抽取不同的端到端请求。使用：mixed 批次和按编号重放。边界：抽样只读取数据集和工作台选项，不探测求解或生成结果。

import (
	"math/rand/v2"
	"slices"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// drawMixedCases 职责：分层洗牌四种物流、两种密度和建造位置。使用：产生六十个独立目标。边界：目标不放回，所有公开纬区都在洗牌后使用，样本失败不替换。
func drawMixedCases(seed uint64, data *quant.Dataset) []caseInput {
	rng := rand.New(rand.NewPCG(seed, 0x4d49584544))
	var products []quant.Item
	for _, item := range data.Items {
		if item.ID > 0 && len(data.Choices[item.Name]) != 0 {
			products = append(products, item)
		}
	}
	rng.Shuffle(len(products), func(i, j int) { products[i], products[j] = products[j], products[i] })
	zones := build.DensityLatitudeOptions()
	rng.Shuffle(len(zones), func(i, j int) { zones[i], zones[j] = zones[j], zones[i] })
	var cases []caseInput
	var denseIndex, standardIndex int
	for _, slot := range rng.Perm(60) {
		mode := 1 + slot%4
		product := products[len(cases)]
		req := quant.Request{Dataset: data.Info.Key}
		supply := rng.IntN(3)
		req.Targets = append(req.Targets, mixedTarget(product, rng))
		if slot%7 == 0 {
			req.Targets = append(req.Targets, mixedTarget(products[60+slot/7], rng))
		}
		mixedRecipes(&req, data, supply, rng)
		power := rng.IntN(5) != 0
		setting := build.Setting{
			BeltLv: 1 + rng.IntN(3), InserterLv: 1 + rng.IntN(4), MaxLays: 2 + rng.IntN(10),
			NeedPower: &power, EnableFlowMonitor: rng.IntN(4) == 0, EnableIntermediateBuffer: rng.IntN(5) == 0,
		}
		if mode >= 3 {
			setting.StationInputPilerLevel = 1 + rng.IntN(4)
			setting.RequestStationWarpers = mode == 4 && rng.IntN(2) == 0
		}
		req.Settings.StackResearchLab = float64(setting.MaxLays)
		density := "standard"
		surface := build.SurfaceLayout{Mode: "autoTropic", GridSegment: 200, ExpandAdjacent: true}
		if (slot/4+slot%4)%2 == 0 {
			density = "dense"
			surface.Mode, surface.LatitudeZone = "explicitTropic", zones[denseIndex%len(zones)].Value
			denseIndex++
		} else {
			if standardIndex%5 == 0 {
				surface.Mode = "planar"
				setting.MaxMachineInALine = 5 + rng.IntN(26)
				setting.BlockWidthLimit, setting.MergeType = float64(35+rng.IntN(51)), 1+rng.IntN(2)
			}
			standardIndex++
		}
		cases = append(cases, caseInput{Seed: seed, ID: len(cases) + 1, Family: product.Name, Scale: []string{"全链", "部分外供", "末级组装"}[supply],
			Quant: req, Setting: setting, Surface: surface, Mode: mode, Density: density})
	}
	return cases
}

// mixedTarget 职责：抽取每分钟件数。使用：主目标和额外目标。边界：设施类按较小批量、连续物料按较高流量抽取，保留小数需求。
func mixedTarget(item quant.Item, rng *rand.Rand) quant.Target {
	rates := []float64{3, 9, 24, 60, 120, 240}
	if item.Type >= 5 && item.Type <= 9 {
		rates = []float64{0.5, 1, 3, 6, 12, 24}
	}
	return quant.Target{ItemID: item.ID, RatePerMinute: rates[rng.IntN(len(rates))]}
}

// mixedRecipes 职责：配置所抽目标的生产设备、喷涂和原料外供。使用：在量化前补全工作台请求。边界：只使用原配方可选设备与增产效果，额外目标仍由产线制造。
func mixedRecipes(req *quant.Request, data *quant.Dataset, supply int, rng *rand.Rand) {
	req.Settings.MineralizeList = map[string]bool{}
	req.Scheme.ItemRecipeChoices = map[string]int{}
	req.Scheme.SchemeForRecipe = make([]quant.RecipeScheme, len(data.Recipes))
	for _, target := range req.Targets {
		name := data.ByID[target.ItemID].Name
		choices := data.Choices[name]
		var eligible []int
		for i, index := range choices {
			recipe := data.Recipes[index]
			kind, _ := quant.MachineKind(recipe.Factories[0])
			if kind > 0 && !slices.Contains(recipe.Items, target.ItemID) {
				eligible = append(eligible, i)
			}
		}
		choice := 0
		if len(eligible) > 0 {
			choice = eligible[rng.IntN(len(eligible))]
		}
		req.Scheme.ItemRecipeChoices[name] = choice + 1
		index := choices[choice]
		recipe := data.Recipes[index]
		config := quant.RecipeScheme{Building: rng.IntN(len(recipe.Factories))}
		if effect := rng.IntN(3); effect > 0 && recipe.Proliferator&(1<<(effect-1)) != 0 {
			config.ProductionMode, config.IncreasePoints = effect, []int{1, 2, 4}[rng.IntN(3)]
		}
		req.Scheme.SchemeForRecipe[index] = config
		for _, input := range recipe.Items {
			if supply == 2 || (supply == 1 && rng.IntN(2) == 0) {
				req.Settings.MineralizeList[data.ByID[input].Name] = true
			}
		}
	}
	for _, target := range req.Targets {
		delete(req.Settings.MineralizeList, data.ByID[target.ItemID].Name)
	}
}
