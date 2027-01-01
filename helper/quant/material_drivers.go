package quant

// 文件职责：校验量化目标、供给以及锁定和扩展配方。使用：构建配方闭包前。边界：不在解析时选择额外制造量。

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
)

// parseMaterialDrivers 归一化精确速率、锁定规模和交付约束。使用：量化和预览共用。边界：拒绝互斥的供给和交付方式。
// 逻辑流：1. 校验输入规模和显式目标 => 2. 解析定量供给与台数锁定 => 3. 汇总扩展与零剩余要求 => 4. 校验地面直采。
func parseMaterialDrivers(d *Dataset, req Request) (*materialDrivers, error) {
	settings, err := normalizeSettings(req.Settings)
	if err != nil {
		return nil, err
	}
	hasExtensions := len(req.FixedSupplies) > 0 || len(req.PinnedRecipes) > 0 || len(req.Extensions) > 0
	if hasExtensions && len(settings.NaturalProductionLine) > 0 {
		return nil, qerror("Q_E_BAD_REQUEST", "扩展驱动模式暂不支持同时使用旧版 NaturalProductionLine，请改用 PinnedRecipes")
	}
	if len(req.Targets) > 100 || len(req.FixedSupplies) > 100 || len(req.PinnedRecipes) > 100 || len(req.Extensions) > 100 {
		return nil, qerror("Q_E_BAD_REQUEST", "目标、定量供给、锁定产线或扩展配方各自不能超过 100 项")
	}
	if len(req.Targets) == 0 && len(req.FixedSupplies) == 0 && len(req.PinnedRecipes) == 0 {
		return nil, qerror("Q_E_BAD_REQUEST", "请设置 1 到 100 个正产量目标，或至少配置一个定量原输入/锁定产线")
	}

	// 1. 解析显式目标（支持 Exact+RateExact 无损回放，合并同物品并统一校验合计值域与位宽）。
	explicitDemands := map[int]*big.Rat{}
	explicitTargetOrder := []int{}
	for _, target := range req.Targets {
		item, ok := d.ByID[target.ItemID]
		if !ok {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("物品 %d 不在数据集中", target.ItemID))
		}
		rate, rErr := parseTargetExactRate(target, false)
		if rErr != nil {
			return nil, rErr
		}
		if err := exactRateLimitCheck(rate, false, fmt.Sprintf("目标 %s 每分钟产量", item.Name)); err != nil {
			return nil, err
		}
		if _, seen := explicitDemands[item.ID]; !seen {
			explicitTargetOrder = append(explicitTargetOrder, item.ID)
		}
		merged := ratAdd(explicitDemands[item.ID], rate)
		if !ratBitLenOk(merged) {
			return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("目标 %s 合计精确值位宽超出限制", item.Name))
		}
		if err := exactRateLimitCheck(merged, false, fmt.Sprintf("目标 %s 合计每分钟产量", item.Name)); err != nil {
			return nil, err
		}
		explicitDemands[item.ID] = merged
	}

	// 2. 解析定量原输入与限量配额。
	fixedSupplies := map[int]parsedFixedSupply{}
	zeroSurplusItems := map[int]bool{}
	for _, fs := range req.FixedSupplies {
		item, ok := d.ByID[fs.ItemID]
		if !ok {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("供给约束物品 %d 不在数据集中", fs.ItemID))
		}
		mode := strings.TrimSpace(strings.ToLower(fs.Mode))
		if mode == "" {
			mode = "exact"
		}
		if mode != "exact" && mode != "cap" {
			return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("物品 %s 的供给约束模式 %q 无效，仅支持 exact 或 cap", item.Name, fs.Mode))
		}
		if _, dup := fixedSupplies[item.ID]; dup {
			return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("物品 %s 重复配置了供给约束", item.Name))
		}
		rate, rErr := parseDriverExactRate(fs.Exact, fs.RateExact, fs.RatePerMinute, false, fmt.Sprintf("原输入 %s ", item.Name))
		if rErr != nil {
			return nil, rErr
		}
		if err := exactRateLimitCheck(rate, mode == "cap", fmt.Sprintf("原输入 %s 供给速率", item.Name)); err != nil {
			return nil, err
		}
		if mode == "exact" && explicitDemands[item.ID] != nil && explicitDemands[item.ID].Sign() > 0 {
			return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("物品 %s 已设为定量吃满原输入，不能同时作为显式交付目标", item.Name))
		}
		fixedSupplies[item.ID] = parsedFixedSupply{itemID: item.ID, mode: mode, rate: rate}
		if mode == "exact" {
			zeroSurplusItems[item.ID] = true
		}
	}

	// 旧无扩展模式下沿用无配方目标入口校验（有 cap/exact 供给时即使无配方仍可外供满足）。
	for _, id := range explicitTargetOrder {
		name := d.ByID[id].Name
		if _, hasFS := fixedSupplies[id]; hasFS {
			continue
		}
		if len(d.Choices[name]) == 0 && !d.ExternalOnly[name] && !settings.MineralizeList[name] {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("物品 %d %s 没有配方", id, name))
		}
	}

	// 3. 解析锁定产线（整数满负荷台数或主产物净速率）。
	pinnedRecipes := map[int]parsedPinnedRecipe{}
	for _, pin := range req.PinnedRecipes {
		rIdx, ok := d.RecipeByID[pin.RecipeID]
		if !ok {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("锁定配方 %d 不在数据集中", pin.RecipeID))
		}
		if _, ok := d.ByID[pin.MainItemID]; !ok {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("锁定配方 %d 的主产物 %d 不存在", pin.RecipeID, pin.MainItemID))
		}
		fact, fErr := buildRecipeFact(d, rIdx, recipeSchemeAt(req.Scheme, rIdx), settings)
		if fErr != nil {
			return nil, fErr
		}
		if fact.unsupportedFactory {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("锁定配方 %d (%s) 的设施 %s 不受制造产线支持", pin.RecipeID, fact.recipe.Name, fact.factory.Name))
		}
		netMain := fact.net[pin.MainItemID]
		inResults := false
		for _, rid := range fact.recipe.Results {
			if rid == pin.MainItemID {
				inResults = true
				break
			}
		}
		if !inResults || netMain == nil || netMain.Sign() <= 0 {
			return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("锁定配方 %d 对主产物 %d 无严格正净产出", pin.RecipeID, pin.MainItemID))
		}
		hasMachine := strings.TrimSpace(pin.MachineCountExact) != "" || pin.MachineCount != 0
		hasRate := pin.Exact != nil || strings.TrimSpace(pin.RateExact) != "" || pin.RatePerMinute != 0
		if !hasMachine && !hasRate {
			return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("锁定配方 %d 必须指定正整数台数或正主产物速率", pin.RecipeID))
		}
		var runsFromMachine, runsFromRate *big.Rat
		if hasMachine {
			mRat, mErr := parseOptionalExactRat(pin.MachineCountExact, pin.MachineCount)
			if mErr != nil {
				return nil, mErr
			}
			if mRat.Sign() <= 0 || !mRat.IsInt() {
				return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("锁定配方 %d 的满负荷台数必须为正整数（部分负载请改用速率锁定）", pin.RecipeID))
			}
			if mRat.Cmp(ratInt(maxAllowedMachineCount)) > 0 {
				return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("锁定配方 %d 的台数超过 100 万上限", pin.RecipeID))
			}
			runsFromMachine = ratMul(mRat, fact.runsPerMachinePerMinute)
		}
		if hasRate {
			pRat, pErr := parseDriverExactRate(pin.Exact, pin.RateExact, pin.RatePerMinute, false, fmt.Sprintf("锁定配方 %d 主产物速率", pin.RecipeID))
			if pErr != nil {
				return nil, pErr
			}
			if err := exactRateLimitCheck(pRat, false, fmt.Sprintf("锁定配方 %d 主产物速率", pin.RecipeID)); err != nil {
				return nil, err
			}
			runsFromRate = ratQuo(pRat, netMain)
			if _, cErr := ceilMachineCount(ratQuo(runsFromRate, fact.runsPerMachinePerMinute)); cErr != nil {
				return nil, cErr
			}
		}
		var pinnedRuns *big.Rat
		if hasMachine && hasRate {
			if runsFromMachine.Cmp(runsFromRate) != 0 {
				return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("锁定配方 %d 同时指定的台数与主产物速率不一致", pin.RecipeID))
			}
			pinnedRuns = runsFromMachine
		} else if hasMachine {
			pinnedRuns = runsFromMachine
		} else {
			pinnedRuns = runsFromRate
		}
		if prev, dup := pinnedRecipes[rIdx]; dup {
			if prev.runs.Cmp(pinnedRuns) != 0 {
				return nil, qerror("Q_E_INFEASIBLE", fmt.Sprintf("配方 %d (%s) 存在冲突的重复锁定", pin.RecipeID, fact.recipe.Name))
			}
			if prev.mainItemID != pin.MainItemID {
				return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("配方 %d 重复锁定时主产物不一致", pin.RecipeID))
			}
			if prev.deliverProduct == nil && pin.DeliverProduct != nil {
				v := *pin.DeliverProduct
				prev.deliverProduct = &v
				pinnedRecipes[rIdx] = prev
			} else if prev.deliverProduct != nil && pin.DeliverProduct != nil && *prev.deliverProduct != *pin.DeliverProduct {
				return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("配方 %d 重复锁定时交付设置冲突", pin.RecipeID))
			}
			continue
		}
		var deliverPtr *bool
		if pin.DeliverProduct != nil {
			v := *pin.DeliverProduct
			deliverPtr = &v
		}
		pinnedRecipes[rIdx] = parsedPinnedRecipe{recipeIndex: rIdx, mainItemID: pin.MainItemID, runs: pinnedRuns, deliverProduct: deliverPtr, fact: fact}
	}

	// 4. 解析显式扩展配方（向后接续、副产物消化、油氢闭环与同物品多配方）。
	// 先按与 PlanID 指纹完全一致的规范序排列扩展声明，确保交换等价扩展顺序后主产物选择与最终快照严格一致。
	sortedExts := make([]RecipeExtension, len(req.Extensions))
	copy(sortedExts, req.Extensions)
	sort.Slice(sortedExts, func(i, j int) bool {
		if sortedExts[i].RecipeID != sortedExts[j].RecipeID {
			return sortedExts[i].RecipeID < sortedExts[j].RecipeID
		}
		if sortedExts[i].MainItemID != sortedExts[j].MainItemID {
			return sortedExts[i].MainItemID < sortedExts[j].MainItemID
		}
		if sortedExts[i].ConsumeItemID != sortedExts[j].ConsumeItemID {
			return sortedExts[i].ConsumeItemID < sortedExts[j].ConsumeItemID
		}
		ri := strings.TrimSpace(strings.ToLower(sortedExts[i].Role))
		if ri == "" {
			ri = "forward"
		}
		rj := strings.TrimSpace(strings.ToLower(sortedExts[j].Role))
		if rj == "" {
			rj = "forward"
		}
		if ri != rj {
			return ri < rj
		}
		return !sortedExts[i].DeliverProduct && sortedExts[j].DeliverProduct
	})
	extensions := map[int]parsedExtension{}
	deliverableItems := map[int]bool{}
	for _, ext := range sortedExts {
		role := strings.TrimSpace(strings.ToLower(ext.Role))
		if role == "" {
			role = "forward"
		}
		if role != "forward" && role != "consume" && role != "cycle" {
			return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("扩展配方 %d 的角色 %q 无效，仅支持 forward/consume/cycle", ext.RecipeID, ext.Role))
		}
		rIdx, ok := d.RecipeByID[ext.RecipeID]
		if !ok {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("扩展配方 %d 不在数据集中", ext.RecipeID))
		}
		if _, ok := d.ByID[ext.MainItemID]; !ok {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("扩展配方 %d 的主产物 %d 不存在", ext.RecipeID, ext.MainItemID))
		}
		fact, fErr := buildRecipeFact(d, rIdx, recipeSchemeAt(req.Scheme, rIdx), settings)
		if fErr != nil {
			return nil, fErr
		}
		if fact.unsupportedFactory {
			return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("扩展配方 %d (%s) 的设施 %s 不受制造产线支持", ext.RecipeID, fact.recipe.Name, fact.factory.Name))
		}
		inResults := false
		for _, rid := range fact.recipe.Results {
			if rid == ext.MainItemID {
				inResults = true
				break
			}
		}
		if !inResults || fact.net[ext.MainItemID] == nil || fact.net[ext.MainItemID].Sign() <= 0 {
			return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("扩展配方 %d 对主产物 %d 无严格正净产出", ext.RecipeID, ext.MainItemID))
		}
		if ext.ConsumeItemID != 0 {
			cItem, cOk := d.ByID[ext.ConsumeItemID]
			if !cOk {
				return nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("扩展配方 %d 声明的消化物品 %d 不存在", ext.RecipeID, ext.ConsumeItemID))
			}
			// 严格校验宣称消化某物品的配方对该物品的净系数为负（例如 X 射线裂解对氢净系数为 +1，不可作为消化氢配方）。
			if netC := fact.net[ext.ConsumeItemID]; netC == nil || netC.Sign() >= 0 {
				return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("配方 %s 对 %s 的净产出非负，不能作为该物品的消化配方", fact.recipe.Name, cItem.Name))
			}
			zeroSurplusItems[ext.ConsumeItemID] = true
		}
		if ext.DeliverProduct {
			if fs, ok := fixedSupplies[ext.MainItemID]; ok && fs.mode == "exact" {
				return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("物品 %s 已设为定量吃满原输入，不能同时作为派生交付目标", d.ByID[ext.MainItemID].Name))
			}
			deliverableItems[ext.MainItemID] = true
		}
		if _, exists := extensions[rIdx]; !exists {
			extensions[rIdx] = parsedExtension{recipeIndex: rIdx, mainItemID: ext.MainItemID, fact: fact}
		}
	}
	// 应用锁定产线的交付偏好（缺省仅对非显式目标且非零剩余约束的主产物开启自动交付）。
	for _, pin := range pinnedRecipes {
		if pin.deliverProduct != nil {
			if *pin.deliverProduct {
				if fs, ok := fixedSupplies[pin.mainItemID]; ok && fs.mode == "exact" {
					return nil, qerror("Q_E_BAD_REQUEST", fmt.Sprintf("物品 %s 已设为定量吃满原输入，不能同时作为派生交付目标", d.ByID[pin.mainItemID].Name))
				}
				deliverableItems[pin.mainItemID] = true
			}
		} else {
			if explicitDemands[pin.mainItemID] == nil && !zeroSurplusItems[pin.mainItemID] {
				if fs, ok := fixedSupplies[pin.mainItemID]; !ok || fs.mode != "exact" {
					deliverableItems[pin.mainItemID] = true
				}
			}
		}
	}
	// 零剩余约束与派生交付互斥：禁止对声明零剩余的物品做派生交付。
	for id := range zeroSurplusItems {
		delete(deliverableItems, id)
	}

	direct, err := req.directResources(d)
	if err != nil {
		return nil, err
	}
	return &materialDrivers{
		settings: settings, explicitDemands: explicitDemands, explicitTargetOrder: explicitTargetOrder,
		fixedSupplies: fixedSupplies, zeroSurplusItems: zeroSurplusItems, pinnedRecipes: pinnedRecipes,
		extensions: extensions, deliverableItems: deliverableItems, directResources: direct,
	}, nil
}
