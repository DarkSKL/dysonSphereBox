package quant

// 文件职责：展开主订单所需的原料和联产配方。使用：量化、余料预览共用。边界：不改写数据集或玩家指定的工艺。

import (
	"context"
	"fmt"
	"sort"
)

// materialClosure 记录可用配方、边界输入与实际交付选择。使用：构建精确 LP。边界：活跃配方未必具有正执行量。
type materialClosure struct {
	naturalLines              map[int]parsedNaturalLine
	activeRecipes             map[int]*recipeFact
	recipeMainItem            map[int]int
	unsupportedExternal       map[int]string
	expandableRecipes         map[int]bool
	selectedDeliveries        []int
	itemOrder, allRecipeOrder []int
}

// expandMaterialDrivers 由目标和锁定行沿毛输入扩展生产者。使用：LP 建模前。边界：直采、固定供给及不支持的设施均停止展开。
// 逻辑流：1. 注册固定和扩展配方 => 2. 按毛输入展开依赖 => 3. 校验交付选择 => 4. 确定稳定行列序号。
func expandMaterialDrivers(ctx context.Context, d *Dataset, req Request, drivers *materialDrivers) (*materialClosure, error) {
	settings, explicitTargetOrder := drivers.settings, drivers.explicitTargetOrder
	pinnedRecipes, fixedSupplies, extensions := drivers.pinnedRecipes, drivers.fixedSupplies, drivers.extensions
	zeroSurplusItems, deliverableItems := drivers.zeroSurplusItems, drivers.deliverableItems
	// 5. 兼容旧版 NaturalProductionLine（仅在无扩展驱动字段时启用）：解析为预置最低运行量并纳入守恒与结果账本。
	naturalLines := map[int]parsedNaturalLine{}
	if len(settings.NaturalProductionLine) > 0 {
		var nErr error
		naturalLines, nErr = parseNaturalLinesExact(d, settings)
		if nErr != nil {
			return nil, nErr
		}
	}

	// 6. 构建活跃物品与活跃配方闭包。
	activeItems := map[int]bool{}
	activeRecipes := map[int]*recipeFact{}
	recipeMainItem := map[int]int{}
	unsupportedExternal := map[int]string{}
	expandedProducer := map[int]bool{}
	producerQueue := []int{}

	enqueueProducer := func(id int) {
		activeItems[id] = true
		if !expandedProducer[id] {
			expandedProducer[id] = true
			producerQueue = append(producerQueue, id)
		}
	}
	registerRecipe := func(fact *recipeFact, mainItemID int) {
		if _, exists := activeRecipes[fact.recipeIndex]; !exists {
			activeRecipes[fact.recipeIndex] = fact
		}
		if recipeMainItem[fact.recipeIndex] == 0 && mainItemID > 0 {
			recipeMainItem[fact.recipeIndex] = mainItemID
		}
		// 纳入全部毛输入（含供剂）与全部联产物；毛输入继续向上游展开生产者。
		inIDs := make([]int, 0, len(fact.grossInputs))
		for id := range fact.grossInputs {
			inIDs = append(inIDs, id)
		}
		sort.Ints(inIDs)
		for _, id := range inIDs {
			enqueueProducer(id)
		}
		for id := range fact.grossOutputs {
			activeItems[id] = true
		}
	}

	for _, id := range explicitTargetOrder {
		enqueueProducer(id)
	}
	natIndices := make([]int, 0, len(naturalLines))
	for rIdx := range naturalLines {
		natIndices = append(natIndices, rIdx)
	}
	sort.Ints(natIndices)
	for _, rIdx := range natIndices {
		nat := naturalLines[rIdx]
		recipeMainItem[rIdx] = nat.mainItemID
		registerRecipe(nat.fact, nat.mainItemID)
	}
	for id := range fixedSupplies {
		activeItems[id] = true
	}
	// 先注册锁定产线与显式扩展配方（按稳定配方序号），锁定产线的主产物优先级最高。
	pinIndices := make([]int, 0, len(pinnedRecipes))
	for rIdx := range pinnedRecipes {
		pinIndices = append(pinIndices, rIdx)
	}
	sort.Ints(pinIndices)
	for _, rIdx := range pinIndices {
		pin := pinnedRecipes[rIdx]
		recipeMainItem[rIdx] = pin.mainItemID
		registerRecipe(pin.fact, pin.mainItemID)
	}
	expandableRecipes := map[int]bool{}
	extIndices := make([]int, 0, len(extensions))
	for rIdx := range extensions {
		extIndices = append(extIndices, rIdx)
	}
	sort.Ints(extIndices)
	for _, rIdx := range extIndices {
		ext := extensions[rIdx]
		expandableRecipes[rIdx] = true
		registerRecipe(ext.fact, ext.mainItemID)
	}

	// BFS 展开上游生产者：exact 固定供给、矿物化与纯外部原料不再向上展开配方；cap 配额若有本地配方仍展开以便不足时本地补足。
	for len(producerQueue) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, qerror("Q_E_TIMEOUT", "量化超过 5 秒")
		}
		itemID := producerQueue[0]
		producerQueue = producerQueue[1:]
		name := d.ByID[itemID].Name
		fs, hasFS := fixedSupplies[itemID]
		if hasFS && fs.mode == "exact" {
			continue
		}
		if drivers.directResources[itemID] || !hasFS && (settings.MineralizeList[name] || d.ExternalOnly[name]) {
			continue
		}
		choices := d.Choices[name]
		if len(choices) == 0 {
			if hasFS {
				// cap 配额物品无本地配方完全合法，仅由配额变量提供外供。
				continue
			}
			return nil, qerror("Q_E_NO_RECIPE", "物料没有来源: "+name)
		}
		choice := req.Scheme.ItemRecipeChoices[name]
		if choice == 0 {
			choice = 1
		}
		if choice < 1 || choice > len(choices) {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("物品 %d %s 的配方选项 %d 不存在", itemID, name, choice))
		}
		rIdx := choices[choice-1]
		// 若已有产线使用了同配方但用户为增建指定了不同设备或喷涂，显式报错而不静默改用旧配置。
		if nat, hasNat := naturalLines[rIdx]; hasNat {
			userFact, fErr := buildRecipeFact(d, rIdx, recipeSchemeAt(req.Scheme, rIdx), settings)
			if fErr != nil {
				return nil, fErr
			}
			if userFact.scheme != nat.fact.scheme {
				return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("已有产线与配方 %d (%s) 的新增设备或喷涂配置不一致，请统一配置或改用不同配方", nat.fact.recipe.ID, nat.fact.recipe.Name))
			}
		}
		fact, exists := activeRecipes[rIdx]
		if !exists {
			var fErr error
			fact, fErr = buildRecipeFact(d, rIdx, recipeSchemeAt(req.Scheme, rIdx), settings)
			if fErr != nil {
				return nil, fErr
			}
		}
		if fact.unsupportedFactory {
			unsupportedExternal[itemID] = fact.factory.Name
			continue
		}
		if netV := fact.net[itemID]; netV == nil || netV.Sign() <= 0 {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("配方 %d 对 %s 无净产出", fact.recipe.ID, name))
		}
		expandableRecipes[rIdx] = true
		registerRecipe(fact, itemID)
	}

	selectedDeliveries, err := validateDeliverItems(d, req.DeliverItemIDs, activeRecipes, fixedSupplies)
	if err != nil {
		return nil, err
	}
	// 可交付的本地余量有实际出货口，沿用原有交付物品的免溢出成本；严格消化仍要求精确零剩余。
	for _, id := range selectedDeliveries {
		if !zeroSurplusItems[id] {
			deliverableItems[id] = true
		}
	}

	// 7. 确立物品与配方的稳定确定性顺序。
	itemOrder := make([]int, 0, len(activeItems))
	addedItem := map[int]bool{}
	for _, name := range d.Order {
		id := d.ByName[name].ID
		if activeItems[id] {
			itemOrder = append(itemOrder, id)
			addedItem[id] = true
		}
	}
	extraIDs := []int{}
	for id := range activeItems {
		if !addedItem[id] {
			extraIDs = append(extraIDs, id)
		}
	}
	sort.Ints(extraIDs)
	itemOrder = append(itemOrder, extraIDs...)

	allRecipeOrder := make([]int, 0, len(activeRecipes))
	for rIdx := range activeRecipes {
		allRecipeOrder = append(allRecipeOrder, rIdx)
	}
	sort.Ints(allRecipeOrder)

	return &materialClosure{
		naturalLines: naturalLines, activeRecipes: activeRecipes, recipeMainItem: recipeMainItem,
		unsupportedExternal: unsupportedExternal, expandableRecipes: expandableRecipes,
		selectedDeliveries: selectedDeliveries, itemOrder: itemOrder, allRecipeOrder: allRecipeOrder,
	}, nil
}
