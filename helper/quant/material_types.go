package quant

// 文件职责：定义量化求解中间账本及经过校验的约束。使用：物料闭包、精确求解和余料加工共用。边界：数据仅在请求内持有，不写入全局缓存。

import (
	"math/big"
)

// parsedFixedSupply 职责：保存校验并归一化后的单物品外部供给约束；使用：solveMaterialsExact 内部建模；边界：mode 仅限 "exact" 或 "cap"。
type parsedFixedSupply struct {
	// itemID 职责：保存物品编号；使用：约束绑定；边界：存在于数据集。
	itemID int
	// mode 职责：保存归一化模式；使用：exact 固定外供或 cap 上界外供；边界：仅限 "exact" / "cap"。
	mode string
	// rate 职责：保存精确每分钟供给量；使用：LP 代入或上界；边界：exact > 0，cap >= 0。
	rate *big.Rat
}

// parsedPinnedRecipe 职责：保存校验并归一化后的单配方锁定规模；使用：solveMaterialsExact 内部代入；边界：同一配方只保留一条无冲突锁定。
type parsedPinnedRecipe struct {
	// recipeIndex 职责：保存过滤后数据集中的配方序号；使用：索引 recipeFact；边界：有效序号。
	recipeIndex int
	// mainItemID 职责：保存展示主产物编号；使用：Production.MainItemID；边界：净系数严格为正。
	mainItemID int
	// runs 职责：保存精确锁定执行速率（次/min）；使用：直接代入 LP 常量项；边界：严格为正。
	runs *big.Rat
	// deliverProduct 职责：保存可选派生交付开关；使用：判定主产物余量归属；边界：nil 表示按缺省规则自动判定。
	deliverProduct *bool
	// fact 职责：保存该配方的精确事实对象；使用：避免重复构造；边界：非 nil。
	fact *recipeFact
}

// parsedExtension 职责：保存校验并去重后的显式扩展配方；使用：solveMaterialsExact 闭包构建；边界：同配方 ID 合并约束但只执行一次。
type parsedExtension struct {
	// recipeIndex 职责：保存过滤后数据集中的配方序号；使用：活跃配方表；边界：有效序号。
	recipeIndex int
	// mainItemID 职责：保存首个声明的主产物编号；使用：节点展示；边界：净系数严格为正。
	mainItemID int
	// fact 职责：保存该配方的精确事实对象；使用：LP 建列与产线构造；边界：非 nil。
	fact *recipeFact
}

// materialDrivers 保存校验完成的主订单约束。使用：构图、求解和可选加工共用。边界：不包含尚未确认的余料加工量。
type materialDrivers struct {
	settings            Settings
	explicitDemands     map[int]*big.Rat
	explicitTargetOrder []int
	fixedSupplies       map[int]parsedFixedSupply
	zeroSurplusItems    map[int]bool
	pinnedRecipes       map[int]parsedPinnedRecipe
	extensions          map[int]parsedExtension
	deliverableItems    map[int]bool
	directResources     map[int]bool
}

// solvedMaterialPlan 职责：承载配方级精确 LP 的无损输出明细；使用：Solve 组装 Result；边界：全部速率均为精确 *big.Rat。
type solvedMaterialPlan struct {
	// settings 职责：保存归一化后的设置；使用：PlanID 指纹与结果构建；边界：非零默认值已补齐。
	settings Settings
	// drivers 供余料加工核对直采、定量供给、锁定和交付约束。只在当前订单内读取。
	drivers *materialDrivers
	// recipeOrder 职责：保存活跃且有正执行量的配方序号（稳定升序）；使用：按序构建 Productions；边界：无重复。
	recipeOrder []int
	// facts 职责：保存各活跃配方的精确事实；使用：产线、能力与冷启动分析；边界：键为 recipeIndex。
	facts map[int]*recipeFact
	// recipeMainItem 职责：保存各活跃配方展示主产物；使用：Production.MainItemID；边界：键为 recipeIndex。
	recipeMainItem map[int]int
	// runs 职责：保存各配方精确执行速率（次/min）；使用：产线构造；边界：均严格 > 0。
	runs map[int]*big.Rat
	// itemOrder 职责：保存活跃物品稳定顺序；使用：外供、剩余与 Amounts 确定性输出；边界：无重复。
	itemOrder []int
	// rawInputs 职责：保存实际外供量 > 0 的物品精确速率；使用：Result.RawInputs；边界：键为 itemID。
	rawInputs map[int]*big.Rat
	// unsupportedFactory 职责：记录因设施不受支持回退为外供的物品及设施名；使用：生成告警；边界：仅包含实际取用外供的物品。
	unsupportedFactory map[int]string
	// explicitTargetOrder 职责：保存原请求显式目标物品去重顺序；使用：Result.Targets 排序稳定；边界：只含显式目标。
	explicitTargetOrder []int
	// explicitDemands 职责：保存原请求显式目标精确速率；使用：与派生交付合并；边界：严格为正。
	explicitDemands map[int]*big.Rat
	// deliverItemIDs 职责：保存经闭包校验的显式交付选择；使用：结果投影与指纹；边界：按 ID 升序去重，不随余量变化。
	deliverItemIDs []int
	// derivedDeliveries 职责：保存正算/消化派生交付精确增量；使用：Result.DerivedTargets；边界：严格为正且来源于本地制造。
	derivedDeliveries map[int]*big.Rat
	// leftovers 职责：保存最终持续剩余副产物精确速率；使用：Result.Leftovers；边界：严格为正。
	leftovers map[int]*big.Rat
	// lpCost 职责：保存含固定列常数项在内的主目标精确成本；使用：Result.LPCostExact；边界：非 nil。
	lpCost *big.Rat
	// canonicalRequestPayload 职责：保存区分任意精确分数差异的规范请求指纹；使用：Result.PlanID；边界：非空。
	canonicalRequestPayload interface{}
}

// recipeSchemeAt 职责：按过滤后配方索引安全读取配方配置；使用：构图与锁定校验；边界：越界返回零值默认配置。
func recipeSchemeAt(scheme Scheme, recipeIndex int) RecipeScheme {
	if recipeIndex >= 0 && recipeIndex < len(scheme.SchemeForRecipe) {
		return scheme.SchemeForRecipe[recipeIndex]
	}
	return RecipeScheme{}
}

// itemOverflowCost 职责：以精确有理数读取物品的副产物过剩处理成本；使用：LP 剩余变量成本构建；边界：未配置返回 0，格式非法返回错误。
func itemOverflowCost(scheme Scheme, itemName string) (*big.Rat, error) {
	extra, ok := scheme.CostWeight.ItemExtraCost[itemName]
	if !ok {
		return ratZero(), nil
	}
	return parseOptionalExactRat(extra.OverflowCostExact, extra.OverflowCost)
}
