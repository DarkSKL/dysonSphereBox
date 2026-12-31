package industryplan

import (
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// factorySearchDepth 表示原合同需要恢复的制造选区；初筛、四档中心和全部纬区分别去重。
type factorySearchDepth uint8

const (
	quickFactorySearch factorySearchDepth = iota
	retryQuickFactorySearch
	centerFactorySearch
	allFactoryRegions
)

// assignment 职责：记录有限搜索的一个分工索引；使用：候选构建；边界：中心固定时保持不变。
type assignment struct {
	// dryFactoryHosts 限定试验分工中因燃料量化新增的制造块。
	dryFactoryHosts []int64
	center          int64
	strategy        int
	// estimateLocalPower 给按地表分担的候选预留本地配送用电，最终船机和电源均按实际塔位结算。
	estimateLocalPower  bool
	estimateExportRelay bool
	// factoryLand 保存初排时已采样的连续陆地比例，供同一分工迁移制造后缀时估算承接量。
	// 此表在初排后只读；地形份额仅决定试摆顺序，所有设备仍由逐星施工核验。
	factoryLand map[int64]float64
	// verifyFirst 优先复核上一轮失败星球，避免为尚未修好的方案先重建其他星球。
	verifyFirst int64
	// verifyFleetFirst 在首要退件为本地机位超额时先核完这一星，再派其它工地。
	verifyFleetFirst bool
	// canOpenHost 表示跨星方案还有新的建设星可承接制造，候选仍须通过真实布局。
	canOpenHost bool
	// completeFeedback 为该后备分工及其修复保留原来的整批等待。
	completeFeedback bool
	// completeMeasuredPower 保留同一施工合同的完整制造后备，不把快速布局的用电或机位负荷当作下限。
	completeMeasuredPower bool
	// nearbyExportSite 在下游迁出后的原星报价中就近转运新增外销，实装时重新选塔。
	nearbyExportSite int64
	// splitFreightSite 只在工序改派的报价中预排分货发船与收货隔离，换线后依照新航向重算。
	splitFreightSite int64
	// fullSearch 记录已恢复完整选优的星球和查到的纬区。
	fullSearch map[int64]factorySearchDepth
	moves      map[string]int64
	changed    map[string]bool
	// excludedSources 只排除已由真实落位证明不可用的星球与物品组合。
	excludedSources map[resourceSite]bool
	// sourceLimits 限制本候选的取矿量，来自已接矿区容量或超额货运的试分流；剩余需求交给其他来源。
	sourceLimits map[resourceSite]float64
	// prioritySolid 让某个实测吃紧矿种的备选先排大矿源，避免多个矿种争用同一批小矿区。
	prioritySolid int
	// fullFactories 保留本次修复中制造容量已满的星球；已成功前缀可以留下，但不再加入新模块。
	fullFactories map[int64]bool
	// powerMultipliers 按实装负荷修正本星供电估算，不改变既有制造分工。
	powerMultipliers map[int64]float64
	// powerMargins 只供优先扩产分工尝试延续实装备用功率。
	powerMargins map[resourceSite]retainedPowerMargin
	// checkedGenerators 只保留同一次大单里已经实摆通过的自动燃料机组；用于修复时避免在供电边缘反复拆装一台。
	checkedGenerators map[int64]PowerSource
	// relayoutPower 仅用于下一份同工区补电试价，不能继承到后续换矿或迁厂候选。
	relayoutPower map[int64]factoryRelayoutPower
	// powerSiteLimits 是自动换电源支路的本星实放数量，原候选仍可迁移工序。
	powerSiteLimits  map[resourceSite]int
	localSurplusItem int
	// warehouseAvoid 仅记录本分工中已退件或航路未闭合的自动单仓候选，显式仓不继承它。
	warehouseAvoid map[int64]bool
	surveyedMining map[int]map[int64]float64
	// preferredMiningRoutes 先沿用上一档已接矿区到各工地的运输量，余额继续按当前航线规则分配。
	preferredMiningRoutes map[int][]Route
	// measuredCoalLocal 保存上档煤矿自用量；非 nil 时保留旧煤路，再共享实测余量。
	measuredCoalLocal map[int64]float64
	coalFirstSites    map[int64]bool
	// initialFuel 保存已结算候选的燃料账，供扩产或局部修复从邻近负荷重新闭环。
	initialFuel []quant.ItemRate
	// retainedWorksites 表示从获选实物构建的分工。先验证已有工地，初排聚类仍由普通后备候选执行。
	retainedWorksites bool
	// previousBlocks 保存各获选工地实际核验过的制造块顺序。
	previousBlocks map[int64][]string
	// miningWitnesses 只携带上一档获选施工的只读实物，普通备选不携带。
	miningWitnesses map[int64]any
	// preferredAutoPower 让扩产先试前一档可持续发电的设施。燃料、数量和跨星运输按新合同结算。
	preferredAutoPower map[int64]int
}

type resourceSite struct {
	planetID int64
	itemID   int
}

// SourcePlacementError 把不可放置的采集点带回分工层，下一轮可尝试同物料的其他来源。
type SourcePlacementError struct {
	ItemID int
	Err    error
	// AvailableRatePerMinute 为失败前已接通的实际速率；零表示没有可保留的采集能力。
	AvailableRatePerMinute float64
	// OtherMines 在同一预检保持已摆实体继续探查后所得；只作为联合修复候选，不排除单项修复。
	OtherMines []SourcePlacementLimit
	// Description 带有星球和物品名称的玩家提示；底层错误仍供诊断和换矿源使用。
	Description string
}

// SourcePlacementLimit 是在特定施工前缀下实接的部分矿量。
type SourcePlacementLimit struct {
	ItemID                 int
	AvailableRatePerMinute float64
}

func (e *SourcePlacementError) Error() string {
	if e.Description != "" {
		return e.Description
	}
	return e.Err.Error()
}
func (e *SourcePlacementError) Unwrap() error { return e.Err }

// PowerLoadError 职责：回传实装负荷及已知供电空间容量；使用：原星补电或按容量迁移制造；边界：缺省 AvailableMW 时仅表示需要补充电源。
type PowerLoadError struct {
	// MeasuredLayout 区分已装配布局的持续负荷和制造前计算的合同下界。
	MeasuredLayout bool
	RequiredMW     float64
	Err            error
	// AvailableMW 职责：记录燃料机组空间失败前已落位的供电容量；使用：确定可保留制造前缀；边界：nil 不限制容量，零表示本轮未放下有效电源。
	AvailableMW *float64
}

// Error 职责：保留供电不足的具体原因；使用：玩家提示与诊断；边界：不重复包装底层文案。
func (e *PowerLoadError) Error() string { return e.Err.Error() }

// Unwrap 职责：保留供电核对失败的原始原因；使用：错误分类；边界：不将普通落位失败改为负荷反馈。
func (e *PowerLoadError) Unwrap() error { return e.Err }

// FactoryPlacementError 职责：回传首个未能落位的制造模块；使用：真实容量失败后的批量迁移；边界：FirstUnplaced 是逐星 Productions 的零基下标，不表示已穷尽所有布局。
type FactoryPlacementError struct {
	FirstUnplaced   int
	DeferredRegions bool
	// TemplateTimedOut 表示当前工序的候选模板曾触发限时，不能据此认定本星无空间。
	TemplateTimedOut bool
	// DeferredTemplates 表示原模板尚未试放，复查须保留同星、同合同与同选区。
	DeferredTemplates bool
	// MinimumPowerMW 记录当前整份合同必需的持续负荷下限，修正分工之外还可在原星补电。
	MinimumPowerMW float64
	Err            error
}

// Error 职责：保留具体落位原因；使用：玩家提示与诊断；边界：不重复包装底层文案。
func (e *FactoryPlacementError) Error() string { return e.Err.Error() }

// Unwrap 职责：保留容量失败的原始原因；使用：错误分类；边界：不将普通生成错误改为容量不足。
func (e *FactoryPlacementError) Unwrap() error { return e.Err }

// SiteGeometryError 职责：标识本星实物未能通过原版几何终检；使用：提前结束初次并行工批。
// 边界：仅拒绝这份图纸，不能推断该星所有采集或制造布局均不可行。
type SiteGeometryError struct {
	// Err 保存原版严格检查的具体原因，供调度与玩家诊断使用。
	Err error
}

// Error 保留几何终检文案；使用：工批进度；边界：不将终检原因转成资源容量。
func (e *SiteGeometryError) Error() string { return e.Err.Error() }

// Unwrap 暴露底层几何错误；使用：诊断和错误分类；边界：不更动底层回执。
func (e *SiteGeometryError) Unwrap() error { return e.Err }

// evaluated 职责：随候选保留星球分工来源；使用：失败后定点重排；边界：不保存蓝图。
type evaluated struct {
	result Result
	policy assignment
	single bool
}

// planOnce 职责：联合量化、分工与实际蓝图复核；使用：共享同一父 context；边界：未通过的额定试排不得替换原比例搜索。
func planOnce(ctx context.Context, req Request, world World, validate Validator, progress func(Progress), incumbent *Result) (Result, error) {
	return withRatedFuelFactoryFallback(ctx, progress, func(ratedAttempt *bool) (Result, error) {
		return planWithFactoryBlocks(ctx, req, world, validate, progress, incumbent, ratedAttempt)
	})
}

// planWithFactoryBlocks 职责：执行一轮完整规划；使用：保留同一分块规则完成施工与燃料重算；边界：时间窗暂停保留搜索栈。
func planWithFactoryBlocks(ctx context.Context, req Request, world World, validate Validator, progress func(Progress), incumbent *Result, ratedAttempt *bool) (out Result, err error) {
	if req.organicOpeningSurvey != nil {
		var cancel context.CancelFunc
		ctx, cancel = req.organicOpeningSurvey.scope(ctx)
		defer cancel()
	}
	submitted := req
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if progress == nil {
		progress = func(Progress) {}
	}
	req, profile, err := normalize(req)
	if err != nil {
		return Result{}, err
	}
	// 首次选星只看存档本来就已知的资源与本轮勘察。上一订单的缓存仅兑现本轮已选中的勘察；
	// 充分开发也一样，因为首份通过的星球随后会成为不可变的扩产域。
	initialWorld := world
	if incumbent == nil && world.ResolveResources != nil {
		initialWorld.CachedResources = nil
	}
	planets, ids, buildable, err := validateWorld(req, initialWorld)
	if err != nil {
		return Result{}, err
	}
	req, err = prepareRetainedMining(ctx, req, world, incumbent, planets)
	if err != nil {
		return Result{}, err
	}
	if err := validateEnergy(req, planets); err != nil {
		return Result{}, err
	}
	hadSiliconSource := slices.Contains(req.Quant.Settings.DirectResourceItemIDs, 1003)
	req = planningDefaults(req, planets, world.ResolveResources != nil)
	autoSilicon := !hadSiliconSource && slices.Contains(req.Quant.Settings.DirectResourceItemIDs, 1003)
	progress(Progress{Phase: "quant", Total: 1})
	opening, err := quantifyPrimaryOpening(ctx, req, world)
	if err != nil {
		return Result{}, err
	}
	req.Quant.Scheme = opening.scheme
	base := opening.plan
	if req.byproductTrial != nil {
		base, err = quant.SolveForIndustry(ctx, req.Quant)
		if err != nil {
			return Result{}, err
		}
		if req.AllowByproductSupplement && len(base.ByproductTargets) > 0 {
			// 裂解可减少补氢余油，但只有不变更主单净物料账时才可替代。
			if trial, next, ok := compareOilCracking(ctx, req, world, base); ok {
				req, base, opening.replaced, opening.cracking = trial, next, true, true
			}
		}
	}
	if req.Dyson.Mode == "external" {
		defer func() {
			if err == nil && out.ExternalPhotonSupply == nil {
				// 未完成分工时也能展示已量化的需求；最终候选采用闭合后的燃料与配方账。
				out.ExternalPhotonSupply = externalPhotonSupply(req.Dyson, out.Plan, out.External)
			}
		}()
	}
	if opening.replaced {
		cracking := opening.cracking
		lattice := !cracking && submitted.Quant.Scheme.ItemRecipeChoices["卡西米尔晶体"] == 0 &&
			req.Quant.Scheme.ItemRecipeChoices["卡西米尔晶体"] > 0
		defer func() {
			if ctx.Err() != nil || err != nil {
				return
			}
			if out.Verified || validate == nil && (out.Status == "ready" || out.Status == "conditional") {
				if cracking {
					warnOilCracking(&out)
				}
				return
			}
			// 已按本轮实摆缺口决定缩减可选加工，让上层直接重算辅料和工地。
			if req.byproductTrial != nil && req.byproductTrial.reduce {
				return
			}
			if lattice {
				submitted.keepLatticeRecipe = true
			} else {
				submitted.keepOilRecipe = true
			}
			out, err = planWithFactoryBlocks(ctx, submitted, world, validate, progress, incumbent, ratedAttempt)
		}()
	}
	if req.byproductTrial != nil {
		// 重排配方后原工地的库存、矿口和供电退件已不对应本次量化；保留本档的重试规则。
		*req.byproductTrial = byproductTrial{last: req.byproductTrial.last, quant: req.Quant, plan: base, priorSources: req.byproductTrial.priorSources}
	}
	if opening.photonFallback {
		defer func() {
			if req.Dyson.Mode == "external" {
				out.Warnings = append(out.Warnings, "原自动配方的临界光子用量超过玩家外供上限，已按可用供给重新选择配方。")
			} else {
				out.Warnings = append(out.Warnings, "原自动配方的临界光子用量超过所选戴森球的余量，已按可用供给重新选择配方。")
			}
		}()
	}
	if len(base.UnsupportedInputs) != 0 {
		return unsupportedInputs(base), nil
	}
	if status, message := photonPrecondition(req, base); status != "" {
		// 主单已按光子上限选定配方；仅额外加工超出时，由上层缩量或回退主单。
		return Result{Plan: base, Status: status, Warnings: []string{message}}, nil
	}
	progress(Progress{Phase: "quant", Completed: 1, Total: 1, WorkTotal: 1 + base.MachineCount, SimpleLayout: simpleLayout(base), Trace: &ProgressTrace{Kind: "quant-ready", Quant: &base}})
	if err := validateDirectResources(req, planets, world.ResolveResources != nil); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	zeroPhotonImpossible := provenZeroPhotonDeficit(req, base)
	// 候选覆盖全部可建设星球；算力档只限制并发，时间窗由可恢复检查点控制。
	limit := 4 * len(buildable)
	inspected, limited, err := resolveCandidateResources(ctx, req, world, base, planets, ids, limit, progress)
	if err != nil {
		return Result{}, err
	}
	req = allowSharedMining(req, base, planets, ids, validate)
	if autoSilicon {
		for _, gap := range miningSupplyGaps(req, base, planets, ids) {
			if gap.ItemID != 1003 || gap.PendingPlanets > 0 || gap.UnknownPlanets > 0 {
				continue
			}
			// 自动选择的硅矿不足时回退制造；玩家明确选择的直接采集仍保留真实缺口。
			req.Quant.Settings.DirectResourceItemIDs = slices.DeleteFunc(slices.Clone(req.Quant.Settings.DirectResourceItemIDs), func(id int) bool { return id == 1003 })
			base, err = quant.SolveForIndustry(ctx, req.Quant)
			if err != nil {
				return Result{}, err
			}
			if req.byproductTrial != nil {
				req.byproductTrial.quant, req.byproductTrial.plan = req.Quant, base
			}
			count, capped, resolveErr := resolveCandidateResources(ctx, req, world, base, planets, ids, limit, progress)
			if resolveErr != nil {
				return Result{}, resolveErr
			}
			inspected += count
			limited = limited || capped
			req = allowSharedMining(req, base, planets, ids, validate)
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if blocked, ok := fixedCoalShortfall(ctx, &req, base, incumbent); ok {
		blocked.ResourcesInspected = inspected
		progress(Progress{Trace: &ProgressTrace{Kind: "process-resource-gap", ItemID: coalItemID, Reason: blocked.Warnings[0]}})
		return blocked, nil
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	bound, hasAuxiliary, err := mandatoryInputsLowerBound(ctx, req, base)
	if err != nil {
		return Result{}, err
	}
	if hasAuxiliary && world.ResolveResources != nil {
		count, _, resolveErr := resolveCandidateResources(ctx, req, world, bound, planets, ids, limit, progress)
		if resolveErr != nil {
			return Result{}, resolveErr
		}
		inspected += count
		req = allowSharedMining(req, bound, planets, ids, validate)
		gaps := miningSupplyGaps(req, bound, planets, ids)
		for _, gap := range gaps {
			if gap.PendingPlanets == 0 && gap.UnknownPlanets == 0 {
				return Result{Plan: bound, CenterPlanetID: req.CenterPlanetID, Preference: req.Preference, Logistics: req.Logistics,
					Status: "infeasible", ResourceGaps: gaps, ResourcesInspected: inspected,
					Warnings: []string{"当前配方连同光子接收所必需的透镜，最低原料需求已超过已确认矿源；请调整采矿设备或倍率、配方，或关闭透镜"}}, nil
			}
		}
	}
	unsplitBase := base
	ratedBlocks := req.Mining.MaximizeOutput && (req.DevelopFully || incumbent != nil)
	base, err = splitFactoryProductions(ctx, base, ratedBlocks)
	if err != nil {
		return Result{}, err
	}
	defer func() { out.ResourcesInspected += inspected }()
	if world.ResolveResources != nil && enabled(req.EnableMining, true) {
		if gaps := miningSupplyGaps(req, base, planets, ids); len(gaps) > 0 {
			// 矿点总供给已经是分工与运输能达到的上界，重排星球无法填平这个缺口。
			blocked := Result{Plan: base, CenterPlanetID: req.CenterPlanetID, Preference: req.Preference, Logistics: req.Logistics, Status: "missing_data", ResourceGaps: gaps}
			for _, gap := range gaps {
				if gap.PendingPlanets == 0 && gap.UnknownPlanets == 0 {
					blocked.Status, blocked.LimitStage = "infeasible", ""
					break
				}
				if limited && gap.PendingPlanets > 0 {
					blocked.Status, blocked.LimitStage = "budget_exhausted", "resources"
				}
			}
			return blocked, nil
		}
	}
	centers := centerOrder(req, base, planets, buildable)
	// 单星、重分工和换位共享最终量化配置。回退配方会重新调用 planOnce，并建立独立量化器。
	fuel := fuelQuantifier{request: req.Quant, ratedBlocks: ratedBlocks}
	defer func() { out.ResourcesInspected += fuel.extraInspected }()
	// 自动仓可将自产余料留在制造星。比较实际燃料与运输的新分工，原合同交给调用方保留。
	localWarehouse := func(seed evaluated) (evaluated, bool) {
		policy := seed.policy
		if policy.localSurplusItem != 0 {
			return seed, false
		}
		policy.localSurplusItem = excessWarehouseItem(req, seed.result)
		if policy.localSurplusItem == 0 {
			return seed, false
		}
		result := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, policy, progress)
		return evaluated{result: result, policy: policy}, improvesConstructionServices(seed.result, result) && !hasExtraUnfundedMining(seed.result, result)
	}
	ctx = context.WithValue(ctx, factoryEquipmentKey{}, newFactoryEquipmentCache())
	ctx = withBatchSourceSurvey(ctx, req, base.MachineCount)
	if ctx.Value(verifiedLayoutsKey{}) == nil {
		ctx = context.WithValue(ctx, verifiedLayoutsKey{}, map[int64]verifiedLayout{})
		ctx = context.WithValue(ctx, siteCheckStatsKey{}, map[int64]siteCheckStats{})
	}
	// 真正生成一颗星的完整合同前，先排除矿种、速率、交付与射线接收的硬缺口。
	required := base
	if hasAuxiliary {
		required = bound
	}
	singleReq := req
	singleReq.probeSharedMining = validate != nil
	singleIndex, singleEvaluations := 0, 0
	var sameRateLocal *evaluated
	nextSingle := func(tried map[string]bool) (evaluated, bool, error) {
		if original := sameRateLocal; original != nil && original.single {
			sameRateLocal = nil
			if !tried[fingerprint(original.result, nil)] {
				return *original, true, nil
			}
		}
		for singleIndex < len(centers) {
			if err := search.Checkpoint(ctx); err != nil {
				return evaluated{}, false, err
			}
			id := centers[singleIndex]
			singleIndex++
			p := planets[id]
			localReq, ok := singlePlanetRequest(singleReq, base, id)
			if !ok || !singlePlanetResources(localReq, required, p, p.ResourcesKnown || p.resourcesChecked) {
				continue
			}
			localIDs := []int64{id}
			if !p.ResourcesKnown && !p.resourcesChecked && world.ResolveResources != nil {
				count, _, err := resolveCandidateResources(ctx, localReq, world, required, planets, localIDs, 1, progress)
				if err != nil {
					return evaluated{}, false, err
				}
				inspected += count
				p = planets[id]
			}
			if !singlePlanetResources(localReq, required, p, true) {
				continue
			}
			policy := assignment{center: id}
			singleEvaluations++
			item := fuel.evaluateEnergy(ctx, localReq, base, world, planets, localIDs, localIDs, profile, policy, progress)
			progress(Progress{Phase: "assign", Completed: singleEvaluations, Total: len(centers), PlanetID: id, Trace: &ProgressTrace{Kind: "center-probe"}})
			if !singlePlanetDelivery(req, item, id) {
				continue
			}
			original := evaluated{result: item, policy: policy, single: true}
			site := item.Planets[0]
			if validate == nil || !localReq.EnableFuel || localReq.ConstructionDroneCargo <= 0 ||
				len(site.Plan.Productions) == 0 || site.Power == nil || site.Power.FuelItemID == 0 {
				return original, true, nil
			}
			// 自产燃料的工地也要把辅机与本星配送算进首次施工报价。预估增量占满矿源或地表时，仍可建原合同。
			policy.estimateLocalPower = true
			withShipping := fuel.evaluateEnergy(ctx, localReq, base, world, planets, localIDs, localIDs, profile, policy, progress)
			if singlePlanetDelivery(req, withShipping, id) && withShipping.Planets[0].Power != nil &&
				!slices.Equal(site.Power.Sources, withShipping.Planets[0].Power.Sources) {
				sameRateLocal = &original
				return evaluated{result: withShipping, policy: policy, single: true}, true, nil
			}
			return original, true, nil
		}
		return evaluated{}, false, nil
	}
	assignments := make([]assignment, 0, limit)
	// 在同一交付中心比较集中制造、就近加工和外围分工，再按玩家偏好选取实体布局。
	for _, center := range centers {
		for strategy := 0; strategy < 4; strategy++ {
			assignments = append(assignments, assignment{center: center, strategy: strategy})
		}
	}
	candidates := make([]evaluated, 0, len(assignments))
	seen := map[string]bool{}
	var rejected Result
	inspectedAssignments := 0
	initialSeed, closedZeroPhoton := true, false
	expansionPowerRetried := map[[2]int64]bool{}
	expansionCoalTried := map[[2]int64]bool{}
	nextCandidate := func(end int) (evaluated, bool) {
		for inspectedAssignments < end && ctx.Err() == nil {
			if search.Checkpoint(ctx) != nil {
				return evaluated{}, false
			}
			assignment := assignments[inspectedAssignments]
			inspectedAssignments++
			var item Result
			coalKey := [2]int64{assignment.center, int64(assignment.strategy)}
			if incumbent != nil && req.Preference == "construction" && !expansionCoalTried[coalKey] {
				if hinted, ok := expansionCoalRetry(ctx, assignment, incumbent, planets); ok {
					expansionCoalTried[coalKey] = true
					trial := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, hinted, progress)
					if (trial.Status == "ready" || trial.Status == "conditional") && len(trial.Planets) > 0 && !seen[hinted.searchFingerprint(trial)] {
						// 提示图必须经过全部实摆；原分工先不量化，但仍可在失败后原样生成。
						assignments = append(assignments, assignment)
						item, assignment = trial, hinted
					}
				}
			}
			if item.Status == "" {
				item = fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, assignment, progress)
			}
			if incumbent != nil && !assignment.retainedWorksites && settledRepairRejection(item) {
				// 只给同中心同策略的普通后备一次实装供电暖启；过量风机不是整线不可行的证明。
				powerKey := [2]int64{assignment.center, int64(assignment.strategy)}
				if !expansionPowerRetried[powerKey] {
					if warm, ok := expansionPowerRetry(req, assignment, *incumbent, base); ok {
						expansionPowerRetried[powerKey] = true
						if alternative := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, warm, progress); alternative.Status == "ready" || alternative.Status == "conditional" {
							item, assignment = alternative, warm
						}
					}
				}
			}
			progress(Progress{Phase: "assign", Completed: inspectedAssignments, Total: len(assignments), PlanetID: assignment.center, Trace: &ProgressTrace{Kind: "assignment-probe"}})
			if initialSeed && zeroPhotonImpossible && len(candidates) == 0 && closedZeroPhotonRejection(item) {
				item.Warnings = append(item.Warnings, "光子需求和缺口来自本候选已结算的全线账目。当前目标在零光子外供时没有可行的配方或联产来源，因此无需继续尝试其他星球分工。")
				rejected, closedZeroPhoton = item, true
				return evaluated{}, false
			}
			if item.Status != "ready" && item.Status != "conditional" || len(item.Planets) == 0 {
				switch {
				case rejected.Status == "", item.Status == "missing_data" && rejected.Status != "missing_data":
					rejected = item
				case item.Status == rejected.Status:
					supply, prior := item.ExternalPhotonSupply, rejected.ExternalPhotonSupply
					if prior == nil && (supply != nil || item.Score < rejected.Score) || supply != nil && prior != nil && supply.ShortfallPerMinute < prior.ShortfallPerMinute {
						rejected = item
					}
				}
				continue
			}
			key := assignment.searchFingerprint(item)
			if !seen[key] {
				seen[key] = true
				return evaluated{result: item, policy: assignment}, true
			}
		}
		return evaluated{}, false
	}
	orderSeeds := func() {
		sort.SliceStable(candidates, func(i, j int) bool {
			return preferCandidate(candidates[i].result, candidates[j].result, req.Preference)
		})
	}
	// 单星条件不满足时才比较同一交付中心的不同跨星分工。
	seedCandidates := func() {
		for len(candidates) == 0 && inspectedAssignments < len(assignments) && !closedZeroPhoton && ctx.Err() == nil {
			end := min(inspectedAssignments+4, len(assignments))
			for {
				candidate, ok := nextCandidate(end)
				if !ok {
					break
				}
				candidates = append(candidates, candidate)
			}
		}
		orderSeeds()
	}
	defer func() { out.Candidates += inspectedAssignments + singleEvaluations }()
	current, single, err := nextSingle(nil)
	if err != nil {
		return Result{}, err
	}
	next := 0
	ratedFuelTrial := false
	retainedFirst := !single && incumbent != nil && incumbent.Verified && len(incumbent.Planets) > 1 && req.Preference == "construction"
	var retainedPending []retainedExpansionSeed
	coalOrderProbed := false
	freshExpansionSourcesProbed := false
	coalExchangesProbed := map[int64]bool{}
	resumeRetained := func() {
		evaluate := func(policy assignment) Result {
			return fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, policy, progress)
		}
		pending := nextRetainedExpansion(ctx, &retainedPending, incumbent, planets, evaluate)
		if !coalOrderProbed && len(pending) > 0 && pending[0].policy.measuredCoalLocal != nil && world.CheckSourceSites != nil &&
			significant(unsurveyedCoal(pending[0].result, pending[0].policy.surveyedMining[coalItemID])) {
			coalOrderProbed = true
			if scoped, ok := probeRetainedCoalOrder(ctx, pending[0].policy, pending[0].result, planets, world.CheckSourceSites, req.ConstructionBeltLevel); ok {
				trial := evaluate(scoped)
				if improvesRetainedCoalCoverage(pending[0].result, trial, pending[0].policy.surveyedMining[coalItemID], scoped.surveyedMining[coalItemID]) {
					candidates = append(candidates, evaluated{result: trial, policy: scoped})
					if len(scoped.miningWitnesses) > 0 {
						scoped.miningWitnesses = nil
						candidates = append(candidates, evaluated{result: trial, policy: scoped})
					}
				}
			}
		}
		candidates = append(candidates, pending...)
	}
	if !single {
		if !retainedFirst {
			seedCandidates()
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if len(candidates) > 0 && validate != nil && (req.Preference == "energy" || req.Preference == "logistics") {
			if spread, ok := spreadFactorySeed(ctx, candidates[0], planets, buildable, world, req); ok {
				item := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, spread, progress)
				if (item.Status == "ready" || item.Status == "conditional") && len(item.Planets) > 1 {
					candidates = append(candidates, evaluated{result: item, policy: spread})
					if matched, changed := matchedFactoryPolicy(item, spread, nil); len(changed) > 0 {
						paired := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, matched, progress)
						if improvesFactoryFreight(item, paired) {
							candidates = append(candidates, evaluated{result: paired, policy: matched})
						}
					}
					// 集中、分担和换位分工都服从玩家偏好。首选无法施工时，后续仍可核验其余合同。
					orderSeeds()
				}
			}
		}
		prioritizeSphereSpread(req, candidates)
		if retainedFirst {
			policy := expansionAssignment(*incumbent, base)
			policies := []assignment{policy}
			if balanced, changed := distributeExpansionBlocks(policy, *incumbent, base, req, planets); changed {
				policies = append([]assignment{balanced}, policies...)
			}

			for _, fixed := range slices.Clone(policies) {
				// 上档矿口是可直接兑现的额度。新增燃料或原矿可以另开矿区，同时保留已施工的工厂和航线。
				if len(fixed.sourceLimits) != 0 {
					grow := fixed
					grow.sourceLimits = nil
					policies = append(policies, grow)
				}
			}
			var withMargins []assignment
			margins := retainedFactoryPowerMargins(req, *incumbent)
			if len(margins) > 0 {
				for _, attempt := range policies {
					attempt.powerMargins = margins
					withMargins = append(withMargins, attempt)
				}
			}
			policies = append(withMargins, policies...)
			// 先试上一档量到的真实出油口；精确合同依旧全量验证。若失败，未限额的固定工地与普通分工都可继续。
			if hinted, ok := expansionOilPolicy(ctx, policies[0], planets); ok {
				retainedPending = append(retainedPending, retainedExpansionSeed{policy: hinted})
			}
			for _, policy := range policies {
				if len(policy.sourceLimits) == 0 {
					retainedPending = append(retainedPending, retainedExpansionSeed{policy: policy, coalIncrement: true})
					// 只用已有联合失败量收紧煤口，原不设限的同工地候选仍紧随其后。
					retainedPending = append(retainedPending, retainedExpansionSeed{policy: policy, coalGrowth: true})
				}
				retainedPending = append(retainedPending, retainedExpansionSeed{policy: policy})
			}
			if fed, changed := spreadExpansionInputBlocks(policies[0], *incumbent, base, planets); changed {
				// 作为固定工地候选的后备，不把输入分摊与电源、矿序启发组合展开。
				// 新增需求可以另开矿区，但仍需实体核验；之前的保留合同保持原次序。
				fed.sourceLimits, fed.powerMargins = nil, margins
				retainedPending = append(retainedPending, retainedExpansionSeed{policy: fed})
			}
			retainedPending = withRetainedCoalFallback(retainedPending)
			resumeRetained()
			if len(candidates) == 0 {
				seedCandidates()
				retainedFirst = false
			}
		}
		if len(candidates) == 0 {
			if incumbent == nil && !opening.replaced && ctx.Err() == nil {
				if retry, cracking, ok := fuelConflictRetry(ctx, submitted, req, world, unsplitBase, rejected); ok {
					progress(Progress{Trace: &ProgressTrace{Kind: "fuel-conflict-retry", ItemID: retry.conserveFuelRaw}})
					result, err := planWithFactoryBlocks(ctx, retry, world, validate, progress, incumbent, ratedAttempt)
					if err == nil && cracking && (result.Verified || validate == nil && rank(result.Status) <= rank("conditional")) &&
						slices.ContainsFunc(result.Plan.Productions, func(p quant.Production) bool { return p.RecipeID == 58 }) {
						warnOilCracking(&result)
					}
					return result, err
				}
			}
			if limited && rejected.Status == "missing_data" {
				rejected.Status, rejected.LimitStage = "budget_exhausted", "resources"
			}
			return rejected, nil
		}
		if ratedAttempt != nil && !*ratedAttempt && incumbent == nil && !opening.replaced && canTryRatedFuelFactoryBlocks(ctx, req, world, validate) && hasManufacturedPowerFuel(candidates[0].result) {
			// 旧首选只作低成本的适用性证明。真正施工从额定首轮开始，首份合同与辅助燃料共用同一切分规则。
			if ratedBase, splitErr := splitFactoryProductions(ctx, unsplitBase, true); splitErr == nil {
				original := candidates[0]
				survey := maps.Clone(planets)
				trialFuel := fuelQuantifier{request: req.Quant, ratedBlocks: true}
				quote := trialFuel.evaluateEnergy(ctx, req, ratedBase, world, survey, ids, buildable, profile, original.policy, progress)
				if rank(quote.Status) <= rank(original.result.Status) && hasManufacturedPowerFuel(quote) {
					*ratedAttempt, ratedFuelTrial = true, true
					base, fuel = ratedBase, trialFuel
					maps.Copy(planets, survey)
					candidates = []evaluated{{result: quote, policy: original.policy}}
					// 额定只试固定首选策略及接下来的局部修复，跨中心和其它原始策略留给比例后备。
					assignments = assignments[:inspectedAssignments:inspectedAssignments]
					progress(Progress{PlanetID: quote.CenterPlanetID, Trace: &ProgressTrace{Kind: "factory-rated-fuel-trial"}})
				}
			}
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
		}
		current, next = candidates[0], 1
		if req.conserveFuelRaw != 0 {
			// 供电自用可能让整线达到批量矿区预检规模，即使主单本身未达到。
			ctx = withBatchSourceSurvey(ctx, req, current.result.Plan.MachineCount)
		}
		if incumbent == nil && validate != nil && req.Preference == "construction" {
			if priority := tightestSolidInput(req, base, planets, ids); priority != 0 {
				preferred := current.policy
				preferred.prioritySolid = priority
				var surveyed int
				// 流体探测使用首选分工已经计入辅助燃料的需求。固矿仍沿用基础目标的探测深度。
				supplyPlan := current.result.Plan
				if len(supplyPlan.RawInputs) == 0 {
					supplyPlan = base
				}
				preferred, surveyed = scoutPrioritySource(ctx, req, world, base, planets, ids, preferred, priority, "solid", progress)
				inspected += surveyed
				if base.MachineCount >= 24576 {
					preferred, surveyed = scoutPrioritySource(ctx, req, world, supplyPlan, planets, ids, preferred, 1007, "oil", progress)
					inspected += surveyed
					preferred, surveyed = scoutPrioritySource(ctx, req, world, supplyPlan, planets, ids, preferred, 1000, "liquid", progress)
					inspected += surveyed
				}
				if err := ctx.Err(); err != nil {
					return Result{}, err
				}
				trial := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, preferred, progress)
				if len(trial.Planets) > 0 && rank(trial.Status) <= rank(current.result.Status) &&
					preferred.searchFingerprint(trial) != current.policy.searchFingerprint(current.result) {
					// 原分工仍是后备；先尝试分配矿压最大的物品不改变需求，也不视为可行性证据。
					current, next = evaluated{result: trial, policy: preferred}, 0
				}
			}
		}
	}
	var sameRateSources, surveyedFallback *evaluated
	var priorShortfalls map[int64]bool
	if !ratedFuelTrial && incumbent == nil && req.Preference == "construction" && validate != nil {
		if warmed, ok := req.byproductTrial.replaySources(ctx, current, world, planets, func(p assignment, known map[int64]Planet) Result {
			return fuel.evaluateEnergy(ctx, req, base, world, known, ids, buildable, profile, p, progress)
		}); ok {
			original := current
			sameRateSources = &original
			priorShortfalls = measuredShortfallSites(ctx)
			candidates = slices.Insert(candidates, next, original)
			current = warmed
			trace := &ProgressTrace{Kind: "byproduct-source-replay"}
			if n := len(req.byproductTrial.sourceSteps); n > 0 {
				trace.Kind = "byproduct-source-prefix"
				trace.Reason = fmt.Sprintf("分段复核后从第 %d 次矿源调整继续", n+1)
			}
			progress(Progress{PlanetID: current.policy.center, Trace: trace})
		}
	}
	initialSeed = false
	// 待验队列只向后读取。已取出的候选可能携带完整工地和采矿实物，不再让队列持有它们。
	clear(candidates[:next])
	var expansionRepairEnergy repairEnergyAttempts
	var retainedSourceHistory retainedSourceRepairs
	fleetExportHistory := map[resourceSite]fleetExportTrial{}
	retainedSurveyMerged := false
	var previous, failed Result
	var retainedFullSearch []evaluated
	var singlePowerFallbacks []evaluated
	retainedGrowthMoved := map[string]bool{}
	var retainedPrefix retainedPrefixRepair
	var nextFactoryFallback *timedFactoryFallback
	var lastFailure int64
	lastFleetOverflow := false
	sameRateFleet := supplyFallbacks{}
	// 分流后有时先要修正其它星球的矿口。修矿不会复核原工地的机位。
	var nextFleetSite int64
	// 只有紧接原地补电的下一份分工可以使用上轮的风险顺序，换候选即失效。
	var nextPowerCheck *powerCheckOrder
	warehouseShifts := map[int64]bool{}
	originalBatches := map[int64]bool{}
	originalMeasuredBatches := map[string]bool{}
	surveyedCenters := map[int64]bool{}
	dryCenters := map[int64]bool{}
	preliminaryDryCenters := map[int64]bool{}
	var failures []string
	defer func() {
		if !out.Verified && len(failures) > 0 {
			out.Warnings = append(out.Warnings, failures...)
		}
	}()
	initialKey := current.policy.searchFingerprint(current.result)
	tried := map[string]bool{initialKey: true}
	// 单星补电在原星重算整条自用燃料链，仍须保留固定的取货、仓储、能源和可用矿源。
	priceSinglePower := func(candidate evaluated, book Result, site int64, cause error) (evaluated, bool) {
		var power *PowerLoadError
		if !errors.As(cause, &power) || power.AvailableMW != nil {
			return evaluated{}, false
		}
		localIDs := []int64{site}
		policy, ok := repairAssignment(candidate.policy, book, site, cause, planets, localIDs)
		if !ok {
			return evaluated{}, false
		}
		localReq, ok := singlePlanetRequest(singleReq, base, site)
		if !ok {
			return evaluated{}, false
		}
		policy.completeMeasuredPower = false
		rebuilt := fuel.evaluateEnergy(ctx, localReq, base, world, planets, localIDs, localIDs, profile, policy, progress)
		if !singlePlanetDelivery(req, rebuilt, site) || IsDeferredLayoutPower(cause) && !increasedMeasuredSupply(book, rebuilt, site, power.RequiredMW) {
			return evaluated{}, false
		}
		key := fingerprint(rebuilt, nil)
		if tried[key] {
			return evaluated{}, false
		}
		tried[key] = true
		return evaluated{result: rebuilt, policy: policy, single: true}, true
	}
	timing, _ := ctx.Value(layoutTimingKey{}).(*layoutTiming)
	var repairElapsed func() time.Duration
	finishRepair := func() {
		if repairElapsed != nil {
			timing.repair += repairElapsed()
			timing.RepairMillis = timing.repair.Milliseconds()
			repairElapsed = nil
		}
	}
	defer finishRepair()
	verify := func(item *Result, previous Result, policy assignment) (int64, error) {
		if req.byproductTrial != nil && len(item.Plan.ByproductTargets) != 0 && !req.canDistributeStorage() && policy.verifyFirst == 0 {
			// 仓位是可选加工量的一部分。重仓提前退件时，不用先复核该份分工的其余工地。
			policy.verifyFirst = biggestByproductWarehouse(*item)
		}
		return verifyCandidate(ctx, item, previous, policy, world, validate, progress)
	}
	for repairs := 0; ; repairs++ {
		factoryFallback := nextFactoryFallback
		nextFactoryFallback = nil
		divertedSite := nextFleetSite
		nextFleetSite = 0
		powerCheck := nextPowerCheck
		nextPowerCheck = nil
		finishRepair()
		if err := search.Checkpoint(ctx); err != nil {
			return Result{}, err
		}
		item := current.result
		if ratedFuelTrial && !hasManufacturedPowerFuel(item) {
			return Result{}, nil
		}
		item.Repairs = repairs
		if validate == nil {
			return item, nil
		}
		current.policy.verifyFirst = lastFailure
		current.policy.verifyFleetFirst = lastFleetOverflow
		if item.autoWarehouseID != 0 && (lastFailure == 0 || current.policy.warehouseAvoid[lastFailure]) {
			current.policy.verifyFirst, current.policy.verifyFleetFirst = item.autoWarehouseID, false
		}
		current.policy.canOpenHost = !current.single && len(item.Planets) > 1 && len(buildable) > len(current.policy.fullFactories)+1
		// 聚类和旱星分工询问同一批矿区。每个实际分工单独勘查一次，下一轮若有换址仍重新取证。
		surveyCurrent := sync.OnceValue(func() error {
			sites := slices.Clone(item.Planets)
			for i := range sites {
				sites[i].CanRelocate = current.policy.canOpenHost && current.policy.fullSearch[sites[i].PlanetID] == quickFactorySearch
			}
			id, err := surveySourceSites(withMiningArtifacts(ctx, current.policy.miningWitnesses), sites, world)
			if err == nil {
				req.byproductTrial.rememberSources(current.policy)
			}
			observeExpansionOil(ctx, id, err)
			return err
		})
		// 大单先确定同批矿区均可接驳，再用这些建设星按物料联系分担制造。
		// 匹配当前供电/采矿下限的回执由读档会话内的任务缓存复用，输出仍经全星施工。
		if !current.single && !current.policy.retainedWorksites && !surveyedCenters[current.policy.center] && world.CheckSourceSites != nil &&
			len(current.policy.fullFactories) == 0 && req.Preference == "construction" && len(item.Planets) >= 3 &&
			peakFactoryUnits(item) >= max(2048, 2*item.Plan.MachineCount/len(item.Planets)) {
			if surveyCurrent() == nil {
				surveyedCenters[current.policy.center] = true
				if grouped, ok := clusteredConstructionSeed(ctx, current, planets, world, req); ok {
					layout := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, grouped, progress)
					if (layout.Status == "ready" || layout.Status == "conditional") && rank(layout.Status) <= rank(item.Status) &&
						len(layout.Planets) <= len(item.Planets) && peakFactoryUnits(layout) < peakFactoryUnits(item) {
						var alternatives []evaluated
						originalGrouped := evaluated{result: layout, policy: grouped}
						if powered, ok := clusteredConstructionSeed(ctx, current, planets, world, req, true); ok && !maps.Equal(powered.moves, grouped.moves) {
							balanced := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, powered, progress)
							if improvesConstructionServices(layout, balanced) {
								alternatives = append(alternatives, evaluated{result: balanced, policy: powered})
							}
						}
						retained := originalGrouped
						if len(alternatives) > 0 {
							retained = alternatives[0]
						}
						if distributed, better := localWarehouse(retained); better {
							alternatives = append(alternatives, distributed)
						}
						// 只把实际下降的候选放到原计划之前，原矿源、仓储顺序与完整回退仍可恢复。
						alternatives = append([]evaluated{originalGrouped}, alternatives...)
						reference := alternatives[len(alternatives)-1].result
						if dry, added, ok := dryConstructionSeed(ctx, current, reference, planets, buildable, world, req); ok {
							dryResult := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, dry, progress)
							if acceptableDryConstruction(reference, dryResult, added) {
								alternatives = append(alternatives, evaluated{result: dryResult, policy: dry})
							}
						}
						plain := alternatives[len(alternatives)-1]
						surveyed := plain.policy
						surveyed.surveyedMining = surveyedMineRates(item)
						supplied := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, surveyed, progress)
						if preferSurveyedSources(plain.result, supplied, surveyed.surveyedMining) {
							alternatives = append(alternatives, evaluated{result: supplied, policy: surveyed})
						}
						last := len(alternatives) - 1
						layout, grouped = alternatives[last].result, alternatives[last].policy
						key := grouped.searchFingerprint(layout)
						if !tried[key] {
							// 从最后一次改善开始，按原有顺序逐个退回前一方案。
							slices.Reverse(alternatives)
							// 换档补齐尾段以后，制造重新聚类可能又使已接足的矿区超额。
							// 此时先在已勘查的分工上试分散制造，原聚类仍可在队列里恢复。
							deferred := false
							if sameRateSources != nil {
								if id, shortage := preferCurrentSources(ctx, world, alternatives[0]); shortage {
									deferred = true
									progress(Progress{PlanetID: id, Trace: &ProgressTrace{Kind: "byproduct-source-deferred", Reason: "分组后出现新矿口缺额，先复核已接通的分工"}})
								} else {
									original := current
									surveyedFallback = &original
								}
							}
							if deferred {
								candidates = slices.Insert(candidates, next, alternatives...)
							} else {
								pending := append(alternatives[1:], current)
								candidates = slices.Insert(candidates, next, pending...)
								delete(tried, current.policy.searchFingerprint(item))
								tried[key] = true
								current = alternatives[0]
								continue
							}
						}
					}
				}
			}
		}
		sphereDry := sphereDryEnabled(req, item)
		// 拥挤取决于单个工地的设备数。用已勘查工地和附近旱星分摊峰值，原合同仍可回退。
		largeDry := req.Preference == "construction" && enabled(req.EnableLogistics, true) && peakFactoryUnits(item) > 2*dryFactoryTargetUnits
		if !current.single && !current.policy.retainedWorksites && !dryCenters[current.policy.center] && len(current.policy.fullFactories) == 0 &&
			(sphereDry || largeDry) && world.CheckSourceSites != nil {
			surveyErr := surveyCurrent()
			allowPartial := largeDry && !sphereDry && !preliminaryDryCenters[current.policy.center]
			if supply, ok := drySeedSupply(item, surveyErr, allowPartial); ok {
				if surveyErr == nil {
					dryCenters[current.policy.center] = true
				} else {
					preliminaryDryCenters[current.policy.center] = true
				}
				mode := balanceDryFactories
				if sphereDry {
					mode = avoidReceiverSites
				}
				if dry, added, ok := dryFactorySeed(ctx, current, item, planets, buildable, world, req, mode); ok {
					dry.surveyedMining = supply
					if surveyErr == nil && largeDry && !sphereDry {
						dry.preferredMiningRoutes = miningRoutesAfterSourceSurvey(item)
					}
					price := func(policy assignment) Result {
						return fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, policy, progress)
					}
					layout := price(dry)
					eligible := acceptableDryConstruction(item, layout, added)
					freightCapped := false
					if !sphereDry {
						eligible = acceptableBalancedConstruction(item, layout, added, dry.dryFactoryHosts, surveyErr == nil)
						if !eligible && largeDry {
							if partial, ok := dryFreightOverflow(ctx, current.policy, dry, item, planets, req); ok {
								known := maps.Clone(planets)
								trial := fuel.evaluateEnergy(ctx, req, base, world, known, ids, buildable, profile, partial, progress)
								if acceptableBalancedConstruction(item, trial, added, partial.dryFactoryHosts, surveyErr == nil) && freightNotIncreased(item, trial) {
									maps.Copy(planets, known)
									dry, layout, eligible = partial, trial, true
									freightCapped = true
								}
							}
						}
					}
					if eligible && dry.searchFingerprint(layout) != current.policy.searchFingerprint(item) {
						key := dry.searchFingerprint(layout)
						if !tried[key] {
							candidates = slices.Insert(candidates, next, current)
							delete(tried, current.policy.searchFingerprint(item))
							seed := evaluated{result: layout, policy: dry}
							// 只有可用曲速且原同系方案保留为后备时，才优先核验新的邻系分工。
							if mode == balanceDryFactories && !freightCapped && profile.WarpSpeed > 0 {
								if wide, ok := nearbyFactoryAlternative(ctx, current, seed, planets, buildable, world, req, surveyErr == nil, price); ok {
									if nextKey := wide.policy.searchFingerprint(wide.result); !tried[nextKey] {
										candidates = slices.Insert(candidates, next, seed)
										if req.byproductTrial != nil {
											local := seed
											sameRateLocal = &local
										}
										seed, dry, layout, key = wide, wide.policy, wide.result, nextKey
									}
								}
							}
							// 拆散的制造工区可能仍把全部副产物运往一处。只优先实算后降低峰值的自动分仓，原工区合同继续待验。
							if distributed, better := localWarehouse(seed); better && (!freightCapped || freightNotIncreased(item, distributed.result)) {
								localKey := distributed.policy.searchFingerprint(distributed.result)
								if localKey != key && !tried[localKey] {
									candidates = slices.Insert(candidates, next, seed)
									dry, layout, key = distributed.policy, distributed.result, localKey
								}
							}
							if sameRateSources != nil && surveyErr == nil && mode == balanceDryFactories && !freightCapped {
								// 聚集度下降不保证真实航程变短。先验已接通的分工，
								// 另留一份不增加工地、通过新矿口勘查的分流后备。
								original := evaluated{policy: dry, result: layout}
								known := maps.Clone(planets)
								spread, ok := spreadDryFactoryFreight(ctx, original, known, func(p assignment) Result {
									return fuel.evaluateEnergy(ctx, req, base, world, known, ids, buildable, profile, p, progress)
								})
								if ok {
									changed := spread.policy.searchFingerprint(spread.result)
									if changed != key && !tried[changed] {
										if _, err := surveySourceReplay(ctx, world, spread.policy, spread.result); err == nil && ctx.Err() == nil {
											maps.Copy(planets, known)
											candidates = slices.Insert(candidates, next, spread)
											surveyedFallback = &spread
										}
									}
								}
							}
							tried[key] = true
							current = evaluated{result: layout, policy: dry}
							continue
						}
					}
				}
			}
		}
		var badSite int64
		var verifyErr error
		verifyCtx, measuredReview := distributedPowerReview(ctx, current.policy, item.Planets)
		if trial := req.byproductTrial; trial != nil && trial.passedSources == nil && !current.single && !ratedFuelTrial && !current.policy.completeFeedback {
			verifyCtx = context.WithValue(verifyCtx, sourceTrialKey{}, trial)
		}
		if measuredReview != nil {
			measuredReview.allowFleet = !current.single && (req.byproductTrial == nil || req.byproductTrial.last)
			if !current.policy.completeFeedback && current.policy.verifyFirst == lastFailure {
				measuredReview.divertedSite = divertedSite
			}
			measuredReview.priorShortfalls = priorShortfalls
			measuredReview.rebalancing = sameRateSources != nil && !current.policy.completeFeedback &&
				!current.single && len(item.Planets) > max(world.LayoutWorkers, world.LayoutVerificationWorkers) &&
				world.LayoutWorkers > 1 && req.byproductTrial.passedSources != nil
			measuredReview.probeFleet = measuredReview.rebalancing && !current.policy.verifyFleetFirst
			// 对保留完整合同的可调档工地，实测共塔争机时先核另一种发货分工。
			measuredReview.checkSharedTower = !isMaterialQuote(ctx) && !current.policy.completeFeedback &&
				!current.single && req.byproductTrial != nil && !req.byproductTrial.last && !current.policy.verifyFleetFirst
			measuredReview.powerCheck = powerCheck
		}
		if current.single && !current.policy.completeMeasuredPower {
			verifyCtx = context.WithValue(verifyCtx, measuredPowerReviewKey{}, &measuredPowerReview{})
		}
		originalMeasured := current
		if measuredReview != nil && !measuredReview.allowFleet && !measuredReview.rebalancing && !current.single &&
			!ratedFuelTrial && !current.policy.completeFeedback && !isMaterialQuote(ctx) {
			measuredReview.keepSupplyFallback = func() bool { return sameRateFleet.keep(originalMeasured, tried) }
		}
		current, item, badSite, verifyErr = verifyMeasuredPowerFirst(verifyCtx, current, item,
			func(checkCtx context.Context, candidate *Result, policy assignment) (int64, error) {
				id, err := verifyCandidate(checkCtx, candidate, previous, policy, world, validate, progress)
				observeExpansionOil(ctx, id, err)
				return id, err
			},
			func(site int64, original Result, cause error) (evaluated, bool) {
				var measured *PowerLoadError
				if !errors.As(cause, &measured) {
					return evaluated{}, false
				}
				option, ok := repairAssignment(current.policy, original, site, cause, planets, buildable)
				if !ok {
					return evaluated{}, false
				}
				progress(Progress{Phase: "repair", Completed: repairs, PlanetID: site, RepairReason: cause.Error(), Trace: repairTrace(cause)})
				rebuilt := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, option, progress)
				key := option.searchFingerprint(rebuilt)
				if (rebuilt.Status != "ready" && rebuilt.Status != "conditional") || tried[key] ||
					ratedFuelTrial && !hasManufacturedPowerFuel(rebuilt) ||
					!increasedMeasuredSupply(original, rebuilt, site, measured.RequiredMW) {
					return evaluated{}, false
				}
				tried[key] = true
				option.verifyFirst = site
				option.verifyFleetFirst = false
				return evaluated{result: rebuilt, policy: option}, true
			})
		if verifyErr != nil {
			if policy, ok := distributedPowerFallback(originalMeasured.policy, measuredReview); ok {
				originalMeasured.policy = policy
				key := policy.searchFingerprint(originalMeasured.result)
				if !originalMeasuredBatches[key] {
					originalMeasuredBatches[key] = true
					candidates = slices.Insert(candidates, next, originalMeasured)
				}
			}
		}
		var early *earlySiteFeedback
		if verifyErr != nil && !current.policy.retainedWorksites && errors.As(verifyErr, &early) && !originalBatches[current.policy.center] {
			originalBatches[current.policy.center] = true
			fallback := current
			fallback.policy.completeFeedback = true
			candidates = slices.Insert(candidates, next, fallback)
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if verifyErr == nil {
			if !current.single && len(item.Planets) > 1 && (req.Preference == "energy" || req.Preference == "logistics") {
				// 候选只在刚刚验证过的建设星中重新配平，保留已有的矿区容量和电力反馈。
				fixed := make([]int64, 0, len(item.Planets))
				for _, site := range item.Planets {
					fixed = append(fixed, site.PlanetID)
				}
				incumbent := item
				incumbent.Verified = true
				improvement := current.policy
				// 整星已严格通过。二次改善恢复所有已建候选，保留可回滚的实物作为底稿。
				improvement.dryFactoryHosts = nil
				item = improveVerifiedFreight(ctx, incumbent, improvement, func(p assignment) Result {
					if timing != nil {
						repairElapsed = search.ActiveTimer(ctx)
						defer finishRepair()
					}
					return fuel.evaluateEnergy(ctx, req, base, world, planets, fixed, fixed, profile, p, progress)
				}, func(next *Result, p assignment) (int64, error) {
					return verify(next, incumbent, p)
				}, func(p assignment, next Result, id int64, err error) (assignment, bool) {
					return repairAssignment(p, next, id, err, planets, fixed)
				})
				if err := ctx.Err(); err != nil {
					return Result{}, err
				}
			}
			item.Verified = true
			if req.retainDevelopmentSeed || req.Preference == "construction" && incumbent != nil {
				seed := current.policy
				item.expansionSeed = &seed
			}
			if req.retainDevelopmentSeed {
				item.developmentSeed = &developmentSeed{request: req, base: base, planets: planets, profile: profile, layoutWarnings: len(item.Warnings)}
			}
			finalizeVerifiedFleet(&item)
			progress(Progress{Phase: "verified", Completed: len(item.Planets), Total: len(item.Planets)})
			return item, nil
		}
		lastFailure = badSite
		// 联合修正也可能仍让首颗星的同一带口满载。先复核该星，未解决时保留完整反馈后备。
		lastFleetOverflow = overCapacityLocalFleet(verifyErr)
		if timing != nil {
			timing.recordAdjustment(verifyErr)
			repairElapsed = search.ActiveTimer(ctx)
		}
		previous = item
		item.Actuals = nil
		item.Status = "layout_not_found"
		// 原布局工作流会合并各候选相同的错误，保留每轮首个差异以解释真正的局部瓶颈。
		seenLines := map[string]bool{}
		var lines []string
		for _, line := range strings.Split(verifyErr.Error(), "\n") {
			if line != "" && !seenLines[line] {
				lines = append(lines, line)
				seenLines[line] = true
			}
		}
		failures = append(failures, fmt.Sprintf("第 %d 次布局　%s", repairs+1, strings.Join(lines, "\n")))
		failed = item
		firstReason, _, _ := strings.Cut(verifyErr.Error(), "\n")
		progress(Progress{Phase: "repair", Completed: repairs, PlanetID: badSite, RepairReason: firstReason, Trace: repairTrace(verifyErr)})
		if !current.single && !warehouseShifts[badSite] {
			if option, ok := reviseAutomaticWarehouse(req, current.policy, previous, badSite, verifyErr); ok {
				warehouseShifts[badSite] = true
				original := current
				option.initialFuel = slices.Clone(previous.EnergyNeeds)
				quote := func(policy assignment) Result {
					return fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, policy, progress)
				}
				paired, combined := preferAutomaticWarehouseWithPower(option, previous, verifyErr, tried, quote)
				moved := false
				for len(option.warehouseAvoid) <= 3 && ctx.Err() == nil {
					picked := paired
					if !combined {
						picked = evaluated{result: quote(option), policy: option}
					}
					local := picked.result
					id := local.autoWarehouseID
					if id == 0 || option.warehouseAvoid[id] {
						break
					}
					key := picked.policy.searchFingerprint(local)
					if local.StoragePlanetID == id && (local.Status == "ready" || local.Status == "conditional") && !tried[key] {
						current, tried[key], moved = picked, true, true
						if combined {
							// 组合报价未能实摆时，仍可用这份不增加机组的迁仓后备。
							assignments = slices.Insert(assignments, inspectedAssignments, option)
						}
						progress(Progress{PlanetID: badSite, Trace: &ProgressTrace{Kind: "warehouse-shift", ToPlanetID: id}})
						break
					}
					option.warehouseAvoid[id] = true
				}
				if moved {
					var power *PowerSiteError
					if errors.As(verifyErr, &power) {
						// 换仓可释放电厂用地；若新航路或新仓未通过，仍可按原仓合同换电源或迁厂。
						candidates = slices.Insert(candidates, next, original)
						delete(tried, original.policy.searchFingerprint(original.result))
					}
					continue
				}
			}
		}
		if current.single && IsDeferredLayoutPower(verifyErr) {
			// 此测值取自一份快图。更高的用电报价失败时，原合同仍可用其它工区和矿路完整试摆。
			original := current
			original.policy.completeMeasuredPower = true
			singlePowerFallbacks = append(singlePowerFallbacks, original)
		}
		if current.single && len(singlePowerFallbacks) > 0 {
			if powered, ok := priceSinglePower(current, previous, badSite, verifyErr); ok {
				current = powered
			} else {
				last := len(singlePowerFallbacks) - 1
				current = singlePowerFallbacks[last]
				singlePowerFallbacks = singlePowerFallbacks[:last]
			}
			continue
		}
		// 尚有完整原图可验的试摆机位不能单独触发降档。
		probe := measuredReview != nil && measuredReview.probeFleet && measuredReview.deferred.Load() && overCapacityLocalFleet(verifyErr)
		var shared *sharedTowerProbe
		probe = probe || errors.As(verifyErr, &shared)
		if !probe && req.byproductTrial != nil && len(item.Plan.ByproductTargets) != 0 &&
			req.byproductTrial.shouldRetune(ctx, req, item, badSite, verifyErr) {
			if fallback := sameRateFleet[current.policy.center]; req.byproductTrial.retrySameRate(fallback, current.policy.center, tried) {
				delete(sameRateFleet, current.policy.center)
				current = *fallback
				lastFailure, lastFleetOverflow = 0, false
				continue
			}
			if req.byproductTrial.retrySameRate(sameRateLocal, current.policy.center, tried) {
				current, sameRateLocal = *sameRateLocal, nil
				lastFailure, lastFleetOverflow = 0, false
				continue
			}
			// 旧矿口只是同档试算的捷径。普通分工尚未试过时，不能因旧限量产生的退件再降一档。
			if req.byproductTrial.retrySameRate(surveyedFallback, current.policy.center, tried) {
				current, surveyedFallback = *surveyedFallback, nil
			} else if req.byproductTrial.retrySameRate(sameRateSources, current.policy.center, tried) {
				current, sameRateSources, surveyedFallback = *sameRateSources, nil, nil
			} else {
				req.byproductTrial.reduce = true
				return failed, nil
			}
			req.byproductTrial.passedSources = nil
			delete(surveyedCenters, current.policy.center)
			delete(dryCenters, current.policy.center)
			delete(preliminaryDryCenters, current.policy.center)
			lastFailure, lastFleetOverflow = 0, false
			continue
		}
		if current.single {
			if powered, ok := priceSinglePower(current, previous, badSite, verifyErr); ok {
				current = powered
				continue
			}
			alternative, ok, err := nextSingle(tried)
			if err != nil {
				return Result{}, err
			}
			if ok {
				current = alternative
				tried[fingerprint(current.result, nil)] = true
				continue
			}
		}
		var placement *FactoryPlacementError
		if errors.As(verifyErr, &placement) && placement.MinimumPowerMW > 0 {
			// 当前电源不足以运行全部制造块。保留原星补电候选，以便同星已试放的前缀分工失败时恢复完整选区。
			power := &PowerLoadError{RequiredMW: placement.MinimumPowerMW, Err: verifyErr}
			if powered, ok := repairAssignment(current.policy, previous, badSite, power, planets, buildable); ok {
				// 保留原星补电作为后备。跨中心的待核分工也可能复用本中心已开工的上下游。
				assignments = append(assignments, powered)
			}
		}
		if errors.As(verifyErr, &placement) {
			single := current.single || len(item.Planets) == 1
			if fallback, ok := nextFactorySearch(current.policy, badSite, placement, single); ok {
				if incumbent != nil && !single {
					if moved, block, ok := retainedPrefix.offer(current.policy, previous, *incumbent, badSite, placement, planets); ok {
						alternative := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, moved, progress)
						key := moved.searchFingerprint(alternative)
						if (alternative.Status == "ready" || alternative.Status == "conditional") && len(alternative.Planets) > 0 && !tried[key] {
							// 保留原合同和剩余纬区。未施工的承接候选不能覆盖现有成功回执。
							fallback.verifyFirst = badSite
							retainedFullSearch = queueRetainedFullSearch(retainedFullSearch, evaluated{result: current.result, policy: fallback})
							tried[key] = true
							current = evaluated{result: alternative, policy: moved}
							if move := retainedFactoryMoveTrace(previous, badSite, moved.moves[block], block); move != nil {
								progress(Progress{Phase: "repair", PlanetID: badSite, RepairReason: firstReason, Trace: move})
							}
							continue
						}
					}
				}
				if incumbent != nil && !single && current.policy.fullSearch[badSite] == quickFactorySearch {
					if growth, block, moved := repairRetainedFactoryGrowth(current.policy, previous, *incumbent, badSite, placement, planets); moved && !retainedGrowthMoved[block] {
						retainedGrowthMoved[block] = true
						alternative := fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, growth, progress)
						key := growth.searchFingerprint(alternative)
						if (alternative.Status == "ready" || alternative.Status == "conditional") && len(alternative.Planets) > 0 && !tried[key] {
							// 增量迁出只是额外候选；原合同下一档慢搜仍可恢复。
							fallback.verifyFirst = badSite
							retainedFullSearch = queueRetainedFullSearch(retainedFullSearch, evaluated{result: current.result, policy: fallback})
							tried[key] = true
							current = evaluated{result: alternative, policy: growth}
							if move := retainedFactoryMoveTrace(previous, badSite, growth.moves[block], block); move != nil {
								progress(Progress{Phase: "repair", PlanetID: badSite, RepairReason: firstReason, Trace: move})
							}
							continue
						}
					}
				}
				if current.policy.retainedWorksites && !single && fallback.fullSearch[badSite] == allFactoryRegions {
					// 全纬区可能需要多套新模板，排在其他保留工地及第一组普通候选之后。
					fallback.verifyFirst = badSite
					retainedFullSearch = queueRetainedFullSearch(retainedFullSearch, evaluated{result: current.result, policy: fallback})
				} else if single || current.policy.retainedWorksites {
					// 同一份已量化的保留工地合同只换搜索档。成功星仍可用完整回执，其他候选保持原队列。
					current.policy = fallback
					continue
				} else {
					assignments = slices.Insert(assignments, inspectedAssignments, fallback)
				}
			}
		}
		current.policy.fullSearch = nil
		policy, ok := repairAssignment(current.policy, previous, badSite, verifyErr, planets, buildable)
		var options []assignment
		var retryFallback *timedFactoryFallback
		var batch *siteFeedbackBatch
		if errors.As(verifyErr, &batch) && batch.storage.planetID != 0 {
			if local, distributed := repairWarehouseBatch(req, current.policy, previous, batch, planets, buildable); distributed {
				options = append(options, local)
			}
		}
		if local, distributed := repairWarehousePowerSite(req, current.policy, previous, badSite, verifyErr); distributed {
			options = append(options, local)
		}
		if alternative, switched := repairPowerSite(req, current.policy, previous, badSite, verifyErr); switched {
			options = append(options, alternative)
		}
		deferPartialSource := -1
		var intakeItem int
		var sharedMove string
		if ok {
			repairs := []assignment{policy}
			var source *SourcePlacementError
			combined, changed := combineSourcePlacementLimits(policy, previous, badSite, verifyErr, planets, buildable)
			if batch != nil {
				for _, extra := range batch.others {
					if adjusted, applied := repairAssignment(combined, previous, extra.planetID, extra.err, planets, buildable); applied {
						combined, changed = adjusted, true
					}
					if adjusted, applied := combineSourcePlacementLimits(combined, previous, extra.planetID, extra.err, planets, buildable); applied {
						combined, changed = adjusted, true
					}
				}
			}
			if changed {
				repairs = []assignment{combined, policy}
				if batch != nil {
					if powered, applies := repairMeasuredBatchPower(current.policy, previous, badSite, batch); applies {
						repairs = []assignment{combined, powered, policy}
					}
				}
				if errors.As(verifyErr, &source) && source.ItemID > 0 {
					deferPartialSource = len(options)
				}
			}
			var fleet *LocalFleetError
			if !ratedFuelTrial && errors.As(verifyErr, &fleet) {
				// 额定燃料试探不排队未选分工。只在能保留原单块后备时优先试批量疏解。
				if grouped, moved := fleet.extendFactoryMove(current.policy, combined, previous, badSite); moved {
					repairs = slices.Insert(repairs, 0, grouped)
				} else if diverted, applied := fleet.divertRemainingExports(fleetExportHistory, req.byproductTrial, current.policy, combined, previous, badSite); applied {
					repairs = slices.Insert(repairs, 0, diverted)
				}
				if grouped, changed := fleet.combineFleetLoads(repairs[0], previous, badSite, planets, buildable); changed {
					repairs = slices.Insert(repairs, 0, grouped)
				}
				if spread, ok := fleet.spreadFactoryLoad(current.policy, repairs[0], previous, badSite, planets, buildable); ok {
					repairs = slices.Insert(repairs, 0, spread)
				}
				// 矿塔与制造共塔在同一次实摆各自阻塞时，同时试迁已核实的父块。
				// 原矿源分流不变，联合候选仍需燃料重价、矿口预检和整星施工。
				if joint, moved := fleet.combineSharedFactory(current.policy, repairs[0], previous, badSite, planets, buildable); moved {
					sharedMove = fleet.SharedFactoryBlock
					repairs = slices.Insert(repairs, 0, joint)
				}
				if held, changed := retainSharedMineExports(current.policy, repairs[0], batch); changed {
					repairs = slices.Insert(repairs, 0, held)
				}
				// 报价阶段先试疏解对端收发共塔。原迁移、比例分流与完整合同仍可回退。
				if batch == nil && isMaterialQuote(ctx) && measuredReview != nil && !measuredReview.allowFleet {
					if moved, ok := fleet.quoteMovedIntake(current.policy, policy, previous, badSite); ok {
						intakeItem = fleet.ItemID
						repairs = slices.Insert(repairs, 0, moved)
					}
					if reserved, ok := fleet.reserveRelayMargin(policy, previous, badSite); ok {
						repairs = slices.Insert(repairs, 0, reserved)
						if aligned, ok := fleet.alignRelayMining(req, reserved, previous, badSite, planets); ok {
							repairs = slices.Insert(repairs, 0, aligned)
						}
					}
					if next, block := fleet.moveDownstream(current.policy, policy, previous, badSite, planets, buildable); block != "" {
						sharedMove = block
						repairs = slices.Insert(repairs, 0, next)
					}
				}
				if measuredReview != nil && measuredReview.rebalancing {
					if relieved, changed := relieveFleetHosts(ctx, current.policy, repairs[0], previous, badSite, planets); changed {
						repairs = slices.Insert(repairs, 0, relieved)
					}
					if batch == nil {
						if supply, changed := fleet.rebalanceMineSupply(current.policy, policy, previous, badSite); changed {
							// 单独缩矿不解除另一座制造塔的超额。让已核实的联合候选先报价。
							at := 0
							for sharedMove != "" && at < len(repairs) && repairs[at].changed[sharedMove] {
								at++
							}
							repairs = slices.Insert(repairs, at, supply)
						}
					}
				}
			}
			if incumbent != nil && policy.retainedWorksites && len(coalExchangesProbed) < 4 {
				id, shortage := nextRetainedCoalExchange(req, *incumbent, coalExchangesProbed, badSite, verifyErr, batch)
				if shortage != nil {
					coalExchangesProbed[id] = true
					if exchanged, found := probeRetainedCoalExchange(ctx, req, profile, world, combined, *incumbent, planets, id, shortage); found {
						repairs = slices.Insert(repairs, 0, exchanged)
						if deferPartialSource >= 0 {
							deferPartialSource++
						}
					}
				}
			}
			if incumbent != nil && policy.retainedWorksites && !freshExpansionSourcesProbed &&
				errors.As(verifyErr, &source) && largeFreshSourceShortfall(req, previous, badSite, source) {
				freshExpansionSourcesProbed = true
				if fresh, found := probeExpansionFreshSources(ctx, req, profile, world, combined, previous, *incumbent, planets); found {
					// 经过实摆的新入口作为本轮联合候选，原矿口修复仍独立排队。
					repairs = append([]assignment{fresh}, repairs...)
					if deferPartialSource >= 0 {
						deferPartialSource++
					}
				}
			}
			if incumbent != nil && errors.As(verifyErr, &source) {
				if paired, ok := retainedSourceHistory.offer(repairs[0], previous, *incumbent, badSite, source, batch); ok {
					repairs = slices.Insert(repairs, 0, paired)
					if deferPartialSource >= 0 {
						deferPartialSource++
					}
				}
			}
			if batch != nil && len(batch.surveyedMining) > 0 && !policy.retainedWorksites {
				preferred := combined
				preferred.surveyedMining = batch.surveyedMining
				preferredOptions := []assignment{preferred}
				// 初排尚未分散的中心不固定。已平衡工地另外试保留制造位置和原航线，不替换原矿源优先候选。
				if BatchSourceSurvey(ctx) && len(current.policy.dryFactoryHosts) > 0 {
					preferredOptions = slices.Insert(preferredOptions, 0, preserveSurveyedWorksites(preferred, previous))
				}
				repairs = append(preferredOptions, repairs...)
				if deferPartialSource >= 0 {
					deferPartialSource += len(preferredOptions)
				}
			} else if batch != nil && policy.retainedWorksites && !retainedSurveyMerged && errors.As(verifyErr, &source) {
				if preferred, accepted := mergeRetainedSurveyedSources(repairs[0], batch.surveyedMining, source.ItemID); accepted {
					retainedSurveyMerged = true
					if surveyedGainsCoverShortfalls(repairs[0], preferred, previous, badSite, source, batch) {
						repairs = slices.Insert(repairs, 0, preferred)
						if deferPartialSource >= 0 {
							deferPartialSource++
						}
					} else {
						// 小的正增量仍可试，但不能抢占已有实测缺额的联合修复。
						repairs = append(repairs, preferred)
					}
				}
			}
			if !current.policy.fullFactories[badSite] {
				if spread, changed := distributeFactoryOverflow(policy, previous, badSite, planets); changed {
					// 分散制造只是一个新增候选，不丢弃同批已取得的补电和矿源修复。
					repairs = slices.Insert(repairs, 0, spread)
					deferPartialSource = -1
				}
			}
			if batch == nil && !ratedFuelTrial && placement != nil && placement.TemplateTimedOut && isMaterialQuote(ctx) {
				if retry, ok := retryTimedFactoryBlock(current.policy, previous, badSite, placement, planets, buildable); ok {
					retryFallback = &timedFactoryFallback{site: badSite, block: placement.failedBlockID(previous, badSite), original: repairs[0]}
					repairs = slices.Insert(repairs, 0, retry)
					if spread, ok := distributeFactoryOverflow(retry, previous, badSite, planets); ok {
						repairs = slices.Insert(repairs, 0, spread)
					}
				}
			}
			if batch == nil && !ratedFuelTrial {
				if original, restore := factoryFallback.offer(previous, badSite, placement); restore {
					// 连续迁移作为后备，保留已排队的完整选区和其它候选。
					repairs = slices.Insert(repairs, 0, original)
				}
			}
			if batch != nil && len(batch.factoryCuts) > 0 {
				if grouped, ok := repairFactoryWorksites(current.policy, previous, batch, planets, buildable); ok {
					repairs = append([]assignment{grouped}, repairs...)
				}
			}
			if BatchSourceSurvey(ctx) && world.CheckSourceSites != nil && len(previous.Planets) > 1 &&
				!policy.retainedWorksites && (errors.As(verifyErr, &placement) || batch != nil && len(batch.factoryCuts) > 0) {
				// 制造错误发生在整批矿源通过后。优先保留当前已接通的供给，再按新工厂目的地补货。
				// 联合迁厂也可采用这份矿源优先级；普通迁厂后备不会被覆盖。
				preferred := repairs[0]
				preferred.surveyedMining = surveyedMineRates(previous)
				if len(preferred.surveyedMining) > 0 {
					preferred.preferredMiningRoutes = miningRoutesAfterSourceSurvey(previous)
					repairs = append([]assignment{preferred}, repairs...)
				}
			}
			options = append(options, repairs...)
		}
		if len(options) > 0 {
			if BatchSourceSurvey(ctx) {
				stable, changed := retainCheckedGenerators(req, options[0], previous, verifyErr)
				if changed {
					options = slices.Insert(options, 0, stable)
					if deferPartialSource >= 0 {
						deferPartialSource++
					}
				}
				if reserve, ok := withFactoryRelayoutPower(req, stable, previous, verifyErr); ok {
					options = slices.Insert(options, 0, reserve)
					if deferPartialSource >= 0 {
						deferPartialSource++
					}
				}
			}
			var inFlightPower []siteFailure
			if ok {
				var paired assignment
				paired, inFlightPower = earlyPowerQuote(policy, previous, verifyErr)
				if len(inFlightPower) > 0 {
					inFlightPower = append(inFlightPower, siteFailure{badSite, verifyErr})
					// 仅新增原星联合报价。仓位、原单星报价与完整施工后备均沿用原顺序。
					options = slices.Insert(options, 0, paired)
					if deferPartialSource >= 0 {
						deferPartialSource++
					}
				}
			}
			var parallel *fleetWithSupply
			if !ratedFuelTrial && !current.single && batch == nil && len(inFlightPower) == 0 && errors.As(verifyErr, &parallel) {
				peer := parallel.supply
				if adjusted, applied := repairAssignment(current.policy, previous, peer.planetID, peer.err, planets, buildable); applied {
					options = slices.Insert(options, 0, adjusted)
					inFlightPower = []siteFailure{peer}
				}
			}
			repaired := false
			for i, option := range options {
				if BatchSourceSurvey(ctx) {
					option = seedRepairFuel(option, previous, verifyErr)
				}
				evaluateRepair := func() Result {
					return fuel.evaluateEnergy(ctx, req, base, world, planets, ids, buildable, profile, option, progress)
				}
				var local Result
				if incumbent != nil {
					var triedInput bool
					local, triedInput = expansionRepairEnergy.run(ctx, planets, option, evaluateRepair)
					if !triedInput {
						continue
					}
				} else {
					local = evaluateRepair()
				}
				// 完整模板复查只针对发出退件的那份合同。迁厂或补电后先试新方案的实测值，
				// 已核验过该快图才直接恢复完整模式。新方案一旦延后，仍有自己的完整后备。
				if option.completeMeasuredPower && !option.retainedWorksites && world.LayoutWorkers > 1 &&
					local.Plan.MachineCount >= parallelRepairMachines && len(local.Planets) > max(world.LayoutWorkers, world.LayoutVerificationWorkers) {
					quick := option
					quick.completeMeasuredPower, quick.completeFeedback = false, false
					if !tried[quick.searchFingerprint(local)] {
						option = quick
					}
				}
				key := option.searchFingerprint(local)
				if (local.Status != "ready" && local.Status != "conditional") || len(local.Planets) == 0 || tried[key] {
					continue
				}
				if i == 0 && len(inFlightPower) != 0 && !supportsEarlyPowerQuote(previous, local, inFlightPower) {
					continue
				}
				// 联合迁出在原星试分货，单块改派仅核对承接星的新增报价。
				if intakeItem > 0 && option.splitFreightSite != 0 && option.splitFreightSite != badSite &&
					!option.keepsMovedIntake(current.policy, local, intakeItem) {
					continue
				}
				if sharedMove != "" && option.changed[sharedMove] {
					to := option.moves[sharedMove]
					if to == 0 || to == badSite || !option.keepsFactoryMoves(current.policy, local) {
						continue
					}
					if move := retainedFactoryMoveTrace(previous, badSite, to, sharedMove); move != nil {
						progress(Progress{Phase: "blueprint", PlanetID: badSite, Trace: move})
					}
				}
				if i == 0 && len(inFlightPower) == 1 && parallel != nil {
					// 实耗已经补足，但机位尚未确认。同档重查原合同的机会先于副产物缩量。
					sameRateFleet.keep(originalMeasured, tried)
					lastFailure, lastFleetOverflow = parallel.supply.planetID, false
					nextPowerCheck = &powerCheckOrder{supplySite: lastFailure, fleetSite: badSite}
					publishLayoutTrace(progress, Progress{Phase: "blueprint", PlanetID: lastFailure}, "power-before-redispatch", false)
				}
				// 已保存机位原合同而改用同批欠电首退时，也要在补足实耗后安排联合复核。
				// 合同改派、联合补电和未补足的报价不能沿用这份顺序。
				if i == 0 && len(inFlightPower) <= 1 && parallel == nil && measuredReview != nil &&
					measuredReview.pairedRecheck != nil && measuredReview.pairedRecheck.supplySite == badSite {
					if load := measuredEarlyLoad(verifyErr); load != nil && increasedMeasuredSupply(previous, local, badSite, load.RequiredMW) {
						nextPowerCheck = measuredReview.pairedRecheck
					}
				}
				if i == 0 && len(inFlightPower) > 1 {
					nextPowerCheck = &powerCheckOrder{jointSite: badSite}
					for _, paired := range inFlightPower[:len(inFlightPower)-1] {
						if progress != nil {
							progress(Progress{Phase: "blueprint", PlanetID: paired.planetID,
								Trace: &ProgressTrace{Kind: "joint-power-trial", ToPlanetID: badSite}})
						}
					}
				}
				if !ratedFuelTrial {
					// 额定先核验本分工的可闭合修复，不展开未选中的组合。
					if i == deferPartialSource {
						// 把仅修首星的后备放到待核分工之后。
						assignments = append(assignments, options[i+1:]...)
					} else {
						assignments = slices.Insert(assignments, inspectedAssignments, options[i+1:]...)
					}
				}
				option.relayoutPower = nil
				if !current.policy.completeFeedback && !option.completeFeedback && !option.completeMeasuredPower &&
					!option.retainedWorksites && option.center == current.policy.center {
					nextFleetSite = measuredReview.pendingFleetSite(badSite, verifyErr)
				}
				if req.byproductTrial != nil && req.byproductTrial.last && !current.single && !ratedFuelTrial &&
					!option.completeMeasuredPower && !option.completeFeedback && !option.retainedWorksites {
					nextPowerCheck = repairedPowerOrder(previous, local, option, badSite, verifyErr)
				} else if measuredReview != nil && measuredReview.interrupted != nil &&
					measuredReview.interrupted.first == badSite && measuredEarlyLoad(verifyErr) != nil {
					// 只调整紧跟这份退件的短批等待策略。其它工地的燃料报价变化不影响同批识别。
					nextPowerCheck = &powerCheckOrder{interrupted: measuredReview.interrupted}
				}
				if !current.single && !ratedFuelTrial && !BatchSourceSurvey(ctx) {
					req.byproductTrial.recordSourceStep(option, badSite, verifyErr)
				}
				if retryFallback != nil && option.moves[retryFallback.block] == badSite && option.fullFactories[badSite] {
					nextFactoryFallback = retryFallback
				}
				current = evaluated{result: local, policy: option}
				tried[key], repaired = true, true
				break
			}
			if repaired {
				continue
			}
		}
		if len(candidates) == 0 {
			seedCandidates()
		}
		pickedRetainedFullSearch := false
		for {
			if next == len(candidates) && retainedFirst {
				resumeRetained()
				if next == len(candidates) {
					// 只在所有保留分工及其修复都未通过后，才结算原来的跨星普通分工首组。
					checked := candidates
					candidates = nil
					seedCandidates()
					candidates = append(checked, candidates...)
					retainedFirst = false
				}
			}
			if next == len(candidates) && len(retainedFullSearch) > 0 {
				// 同一份已量化合同只改选区，不让未纳入各种矿源字段的普通指纹吞掉候选。
				current = retainedFullSearch[0]
				retainedFullSearch[0] = evaluated{}
				retainedFullSearch = retainedFullSearch[1:]
				lastFailure, lastFleetOverflow, pickedRetainedFullSearch = current.policy.verifyFirst, false, true
				break
			}
			if next == len(candidates) {
				candidate, ok := nextCandidate(len(assignments))
				if !ok {
					candidate, ok = sameRateFleet.take(tried)
					if !ok {
						break
					}
				}
				candidates = append(candidates, candidate)
			}
			if !tried[candidates[next].policy.searchFingerprint(candidates[next].result)] {
				break
			}
			candidates[next] = evaluated{}
			next++
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if pickedRetainedFullSearch {
			continue
		}
		if next == len(candidates) {
			break
		}
		current = candidates[next]
		candidates[next] = evaluated{}
		tried[current.policy.searchFingerprint(current.result)] = true
		next++
	}
	if failed.LimitStage == "" && len(assignments) < 4*len(centers) {
		failed.Status, failed.LimitStage = "budget_exhausted", "assign"
	}
	return failed, nil
}

// verifyCandidate 职责：逐星球回收蓝图反馈；使用：初选和修复；边界：仅复用物理合同相同且实装供电足够的成功回执。
func verifyCandidate(ctx context.Context, item *Result, previous Result, policy assignment, world World, validate Validator, progress func(Progress)) (int64, error) {
	ctx = withMiningArtifacts(ctx, policy.miningWitnesses)
	item.Actuals = map[int64]PlanetActual{}
	var total, available int
	for _, site := range item.Planets {
		total += layoutWork(site)
		if !policy.fullFactories[site.PlanetID] {
			available++
		}
	}
	// 采集预检和完整施工使用同一搜索档位。中心档和完整搜索仍可先取得实际可建前缀。
	layoutInput := func(site PlanetPlan) PlanetPlan {
		depth := policy.fullSearch[site.PlanetID]
		site.CanRelocate = depth == retryQuickFactorySearch || depth == quickFactorySearch &&
			(policy.canOpenHost || available > 1 || available == 1 && policy.fullFactories[site.PlanetID])
		site.DeferFactoryFallback = depth == quickFactorySearch && site.CanRelocate && len(item.Planets) > 1 &&
			(!previous.Verified || compactDevelopmentCheck(ctx)) && canDeferFactoryDuringReview(ctx)
		site.RetryFactoryTemplates = depth == retryQuickFactorySearch
		site.SinglePlanet = len(item.Planets) == 1
		site.NearbyExportRelays = site.MaterialQuote() && site.PlanetID == policy.nearbyExportSite && !policy.completeMeasuredPower
		site.CenterRegionsOnly = depth == centerFactorySearch && !site.SinglePlanet
		return site
	}
	survey := func(proven map[int64]bool) (int64, error) {
		if world.CheckSourceSites == nil || len(item.Planets) < 2 {
			return 0, nil
		}
		surveys := make([]PlanetPlan, len(item.Planets))
		for i, site := range item.Planets {
			surveys[i] = layoutInput(site)
		}
		id, failure := surveySourceSites(ctx, surveys, world, proven)
		if trial, _ := ctx.Value(sourceTrialKey{}).(*byproductTrial); failure == nil && trial != nil && ctx.Err() == nil {
			trial.rememberSources(policy)
		}
		if opening, ok := ctx.Value(openingSurveyKey{}).(*openingSurvey); ok && ctx.Err() == nil {
			opening.observe(failure)
		}
		if opening, ok := ctx.Value(organicOpeningSurveyKey{}).(*organicOpeningSurvey); ok && ctx.Err() == nil {
			opening.observe(id, failure)
		}
		return id, failure
	}
	reuseSurvey := world.CheckSourceSites != nil && len(item.Planets) > 1 && (policy.retainedWorksites || previous.Verified)
	if !reuseSurvey {
		// 普通分工先查矿，避免大量矿口不成立时反复比较尚未能动工的制造合同。
		if id, err := survey(nil); err != nil {
			if r, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview); r != nil && r.divertedSite != 0 && ctx.Err() == nil {
				var source *SourcePlacementError
				r.surveyRejected = errors.As(err, &source) && source.ItemID > 0
			}
			return id, err
		}
	}
	// 每颗星只保留最近一次成功的合同。中途先在另一颗星失败也不会丢掉可复用的实物。
	verified, _ := ctx.Value(verifiedLayoutsKey{}).(map[int64]verifiedLayout)
	// 换位可能覆盖某颗星的最近回执，整线保留的原施工合同仍可直接使用。
	var incumbent map[int64]verifiedLayout
	if previous.Verified || verified == nil {
		incumbent = make(map[int64]verifiedLayout, len(previous.Actuals))
		for _, site := range previous.Planets {
			if actual, ok := previous.Actuals[site.PlanetID]; ok {
				incumbent[site.PlanetID] = verifiedLayout{site: site, actual: actual}
			}
		}
		if verified == nil {
			verified, incumbent = incumbent, nil
		}
	}
	timing, _ := ctx.Value(layoutTimingKey{}).(*layoutTiming)
	checks, _ := ctx.Value(siteCheckStatsKey{}).(map[int64]siteCheckStats)
	review, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview)
	reviewSites := review != nil && !policy.completeMeasuredPower && !policy.completeFeedback && !policy.retainedWorksites
	fleetTrial := reviewSites && review.allowFleet
	foldHosts, _ := ctx.Value(foldHostsKey{}).(map[int64]bool)
	sites := item.Planets
	workers := max(world.LayoutWorkers, world.LayoutVerificationWorkers)
	compact := compactDevelopmentCheck(ctx)
	serialPower := workers <= 1 && len(sites) > 1 && BatchSourceSurvey(ctx) && len(policy.powerMultipliers) > 0 &&
		!previous.Verified && !policy.retainedWorksites && !policy.verifyFleetFirst && !compact && len(foldHosts) == 0
	preferUnchecked := false
	if (policy.verifyFirst != 0 || previous.Verified || policy.retainedWorksites) && len(sites) > 1 {
		sites = slices.Clone(sites)
		_, checkedWarehouse := verified[item.autoWarehouseID]
		var warehouseWork int
		if serialPower && !policy.completeFeedback && !checkedWarehouse && item.autoWarehouseID != 0 {
			for _, site := range sites {
				if site.PlanetID == item.autoWarehouseID {
					warehouseWork = layoutWork(site)
					break
				}
			}
		}
		preferUnchecked = workers <= 1 && fleetTrial && BatchSourceSurvey(ctx) && !previous.Verified &&
			canDeferFactoryDuringReview(ctx) && !compact && len(foldHosts) == 0 && warehouseWork == 0
		// 锁定退件优先级。并行发工可以提前开始慢工地，不得用发工次序解释失败。
		sort.SliceStable(sites, func(i, j int) bool {
			a, b := sites[i], sites[j]
			if first, second := foldHosts[a.PlanetID], foldHosts[b.PlanetID]; first != second {
				return first
			}
			if a.PlanetID == policy.verifyFirst || b.PlanetID == policy.verifyFirst {
				return a.PlanetID == policy.verifyFirst && b.PlanetID != policy.verifyFirst
			}
			if x, y := checks[a.PlanetID].failureRate(), checks[b.PlanetID].failureRate(); x != y {
				return x > y
			}
			// 迁仓会改动全线燃料和航路。先收轻量纯矿工地的欠电，再核验仓星，避免为旧报价派出大厂。
			if warehouseWork > 0 {
				if x, y := warehouseCheckPriority(a, item.autoWarehouseID, warehouseWork), warehouseCheckPriority(b, item.autoWarehouseID, warehouseWork); x != y {
					return x < y
				}
			}
			if policy.retainedWorksites {
				// 固定工地扩产仍须等整书完工。已知风险相同时先派大厂，让长工地与其他星并行。
				return layoutWork(a) > layoutWork(b)
			}
			return layoutWork(a) < layoutWork(b)
		})
	}
	p := Progress{Phase: "blueprint", Total: len(sites), WorkTotal: total, SimpleLayout: simpleLayout(item.Plan)}
	jobs := make([]siteLayoutCheck, len(sites))
	var provenSources map[int64]bool
	for i, site := range sites {
		old, ok := verified[site.PlanetID]
		if ok {
			old.actual, ok = old.actualFor(site)
		}
		if !ok {
			old, ok = incumbent[site.PlanetID]
			if ok {
				old.actual, ok = old.actualFor(site)
			}
		}
		input := layoutInput(site)
		job := siteLayoutCheck{input: input, reused: ok, actual: old.actual}
		if ok && reuseSurvey {
			if provenSources == nil {
				provenSources = make(map[int64]bool)
			}
			provenSources[site.PlanetID] = true
		}
		if !ok && policy.miningWitnesses[site.PlanetID] == nil {
			stats := checks[site.PlanetID]
			for _, saved := range stats.powerFailures {
				if saved.err != nil && reflect.DeepEqual(saved.input, input) {
					job.err, job.reused = saved.err, true
					break
				}
			}
			if fleetTrial && !job.reused {
				for _, saved := range stats.deferredFleet {
					if saved != nil && reflect.DeepEqual(saved.input, input) {
						job.err, job.reused = saved.err, true
						break
					}
				}
			}
		}
		jobs[i] = job
	}
	var originalOrder map[int64]int
	if preferUnchecked {
		// 大单单工位先查尚未通过的工地，避免每修一星都重摆前面已通过但报价有变的工地。
		// 上轮刚通过可以覆盖更早的失败史。首验星和精确回执不推迟，组内保留原顺序。
		originalOrder = make(map[int64]int, len(jobs))
		for i, job := range jobs {
			originalOrder[job.input.PlanetID] = i
		}
		postpone := func(job siteLayoutCheck) bool {
			id := job.input.PlanetID
			_, passed := verified[id]
			_, recent := previous.Actuals[id]
			return id != policy.verifyFirst && !job.reused && (recent || passed && checks[id].failures == 0)
		}
		sort.SliceStable(jobs, func(i, j int) bool { return !postpone(jobs[i]) && postpone(jobs[j]) })
	}
	if reuseSurvey {
		// 只复用本轮完整匹配的成功回执，失败缓存不能跳过独立预检。
		if id, err := survey(provenSources); err != nil {
			return id, err
		}

	}
	var checked []siteLayoutCheck
	var inFlightPower []siteFailure
	early, shortGeometry := false, false
	if serialPower && !policy.completeFeedback {
		jobs, early = knownSerialPowerFeedback(jobs)
	}
	// 大单初排与沿用工地的扩产均收齐各星独立的欠电回执，换厂时再合并在途工位的失败前缀。
	openBatchFeedback := !previous.Verified && !policy.completeFeedback && BatchSourceSurvey(ctx) && workers > 1 && len(jobs) > workers
	// 副产物非末档也可先验新工地和改派工序，但不能拿快图机位退件直接降档。
	// 仅末档的 fleetTrial 允许延后原图，其他档仍在本星实摆完整后备。
	revised := reviewSites && (fleetTrial || len(item.Plan.ByproductTargets) != 0) && !previous.Verified && !compact && world.LayoutWorkers > 1 &&
		len(jobs) > workers && item.Plan.MachineCount >= parallelRepairMachines && canDeferFactoryDuringReview(ctx)
	batchFeedback := compact || openBatchFeedback || revised
	checkBatch := func(shortGeometry bool) []siteLayoutCheck {
		if workers > 1 && len(jobs) > 1 && policy.verifyFirst != 0 && !previous.Verified && !policy.retainedWorksites && !policy.verifyFleetFirst && !compact {
			return checkTimedRepairBatch(ctx, jobs, workers, policy.verifyFirst, checks, validate, p, progress, shortGeometry)
		}
		batchCtx := ctx
		if shortGeometry {
			batchCtx = context.WithValue(ctx, stopOnFinalGeometry{}, true)
		} else if serialPower {
			// 大单已有实测补电修正时，后续工地仍逐星施工。把同份分工上独立的实装欠电一次交回，
			// 避免每增加一颗发电星就改写全线燃料合同，重复摆放已经验过的制造工区。
			batchCtx = context.WithValue(ctx, collectSerialPower{}, true)
		}
		return checkLayoutBatch(batchCtx, jobs, workers, validate, p, progress)
	}
	if len(foldHosts) != 0 {
		// 被迁入的工地必须先能容纳新增合同。若其中一颗失败，无须启动其它星球的大厂施工。
		n := 0
		for n < len(jobs) && foldHosts[jobs[n].input.PlanetID] {
			n++
		}
		checked = checkLayoutBatch(ctx, jobs[:n], workers, validate, p, progress)
		if _, err := layoutBatchFailure(checked); err == nil && ctx.Err() == nil {
			for _, job := range checked {
				p.Completed++
				p.WorkDone += layoutWork(job.input)
			}
			checked = append(checked, checkLayoutBatch(ctx, jobs[n:], workers, validate, p, progress)...)
		}
	} else if revised {
		if !fleetTrial {
			validate = retryMeasuredFleetBlocks(validate, checks)
		}
		checked, early, inFlightPower = checkRevisedLayout(ctx, jobs, workers, policy, verified, validate, p, progress)
	} else if batchFeedback {
		if policy.verifyFleetFirst && jobs[0].input.PlanetID == policy.verifyFirst && (!jobs[0].reused || overCapacityLocalFleet(jobs[0].err)) {
			checked, early = checkFleetRepairBatch(ctx, jobs, workers, validate, p, progress)
		} else {
			shortGeometry = openBatchFeedback && !policy.retainedWorksites && !compact
			checked = checkBatch(shortGeometry)
		}
	} else if !policy.completeFeedback && world.LayoutWorkers > 1 && len(jobs) > world.LayoutWorkers && item.Plan.MachineCount >= parallelRepairMachines && !previous.Verified {
		// 先复核刚分流的星。验证工位足够时，已知更快的运力退件可与慢工地同时复核。
		// 仍使用原来的提前取消和完整后备，首批通过后其余工地立即恢复并发。
		first, later := jobs, []siteLayoutCheck(nil)
		focused := policy.verifyFleetFirst && jobs[0].input.PlanetID == policy.verifyFirst && !jobs[0].reused
		canPair := reviewSites && !fleetTrial && len(item.Plan.ByproductTargets) != 0 && len(jobs) <= workers && canDeferFactoryDuringReview(ctx)
		if focused {
			first, later = jobs[:1], jobs[1:]
			if canPair {
				first, later = fleetRepairGroup(jobs, checks)
			}
		} else if canPair && !policy.verifyFleetFirst && checks[policy.verifyFirst].hadMeasuredShortfall {
			first, later = resumeFleetGroup(jobs, checks)
		}
		if !policy.verifyFleetFirst && len(jobs) <= workers && len(later) == 0 && checks[policy.verifyFirst].unplacedFactory {
			first, later = deferExpandedFactories(jobs, policy.verifyFirst, checks, verified)
			if len(later) != 0 {
				publishLayoutTrace(progress, Progress{Phase: p.Phase, PlanetID: policy.verifyFirst, Total: p.Total}, "factory-before-expansion", false)
			}
		}
		checked, early, inFlightPower = checkEarlyLayoutBatch(ctx, first, workers, validate, p, progress)
		if focused && early && ctx.Err() == nil && !slices.ContainsFunc(checked, func(job siteLayoutCheck) bool {
			return job.input.PlanetID == policy.verifyFirst
		}) {
			// 工位已全部收回。未完成不是新退件，只记住尚未完成的首星复核。
			stats := checks[policy.verifyFirst]
			stats.interruptedFleet = true
			checks[policy.verifyFirst] = stats
		}
		var rebuild []siteLayoutCheck
		if focused && canPair && !early && ctx.Err() == nil {
			later, rebuild = supplyBeforeRebuild(later, checks)
			if len(rebuild) > 0 {
				publishLayoutTrace(progress, p, "power-before-rebuild", false)
			}
		}
		completed := checked
		for _, group := range [][]siteLayoutCheck{later, rebuild} {
			if len(group) == 0 || early || ctx.Err() != nil {
				break
			}
			for _, job := range completed {
				p.Completed++
				p.WorkDone += layoutWork(job.input)
			}
			completed, early, inFlightPower = checkEarlyLayoutBatch(ctx, group, workers, validate, p, progress)
			checked = append(checked, completed...)
		}
	} else if previous.Verified && world.LayoutWorkers > 1 && item.Plan.MachineCount >= 2048 {
		checked = checkImprovedLayout(ctx, jobs, world.LayoutWorkers, validate, p, progress)
	} else if prefix := fleetBlockerPrefix(jobs, workers, policy, checks); prefix > 0 && !previous.Verified {
		checked = checkFleetBlockerBatch(ctx, jobs, prefix, workers, validate, p, progress)
	} else {
		checked = checkBatch(false)
	}

	byID := make(map[int64]PlanetPlan, len(sites))
	for _, site := range sites {
		byID[site.PlanetID] = site
	}
	for _, result := range checked {
		// 失败批次中的取消工位可能留下非连续回执，按工地身份取其原始合同。
		site := byID[result.input.PlanetID]
		if s := checks[site.PlanetID]; s.interruptedFleet {
			s.interruptedFleet = false
			checks[site.PlanetID] = s
		}
		if result.reused {
			if fleetTrial && result.err != nil {
				// 只为实际取用的退件恢复完整后备，排在失败工地之后尚未执行的任务不计。
				DeferFastLayoutFleet(ctx, result.err)
			}
			if timing != nil {
				timing.Reuses++
			}
		} else {
			// 分货、试拆均可能被本星后备替换。只采信实际归还的共塔退件。
			var shared *sharedTowerProbe
			if review != nil && ctx.Err() == nil && errors.As(result.err, &shared) {
				review.deferred.Store(true)
			}
			if checks != nil {
				s := checks[site.PlanetID]
				s.elapsed += result.elapsed
				var unplaced *FactoryPlacementError
				s.fleetAfterRebuild = s.unplacedFactory && s.lastSuccess == 0 && overCapacityLocalFleet(result.err)
				s.unplacedFactory = errors.As(result.err, &unplaced) && unplaced.MinimumPowerMW == 0
				if revised && !fleetTrial {
					s.fleetBlock = measuredFleetBlock(site, result.err)
				}
				if result.err == nil {
					s.lastSuccess = result.elapsed
					clear(s.deferredFleet[:])
				} else {
					s.failures++
					if ctx.Err() == nil && measuredEarlyLoad(result.err) != nil {
						s.hadMeasuredShortfall = true
					}
					if reviewSites && !fleetTrial && ctx.Err() == nil && overCapacityLocalFleet(result.err) {
						s.lastFleetFailure = result.elapsed
					}
					var power *PowerLoadError
					// 只有确定的实装缺电可复用。制造模板受限时可能改用另一版布局，仍走原核验。
					if ctx.Err() == nil && policy.miningWitnesses[site.PlanetID] == nil && len(result.input.Plan.Productions) == 0 && errors.As(result.err, &power) && power.AvailableMW == nil {
						s.powerFailures[1] = s.powerFailures[0]
						s.powerFailures[0] = siteLayoutFailure{input: result.input, err: result.err}
					} else if fleetTrial && ctx.Err() == nil && policy.miningWitnesses[site.PlanetID] == nil && review.deferred.Load() && overCapacityLocalFleet(result.err) {
						// 分流和迁厂交替尝试时，不让相邻的另一份合同立刻覆盖原回执。
						copy(s.deferredFleet[1:], s.deferredFleet[:])
						s.deferredFleet[0] = &siteLayoutFailure{input: result.input, err: result.err}
					}
				}
				checks[site.PlanetID] = s
			}
			if timing != nil {
				timing.Rebuilds++
				timing.rebuild += result.elapsed
				timing.RebuildMillis = timing.rebuild.Milliseconds()
			}
			if result.err == nil {
				verified[site.PlanetID] = verifiedLayout{site: site, actual: result.actual}
			}
		}
		if result.err == nil {
			item.Actuals[site.PlanetID] = result.actual
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	id, failure := layoutBatchFailure(checked)
	if serialPower {
		id, failure = serialPowerBatchFailure(checked, id, failure)
	}
	if failure != nil && originalOrder != nil {
		// 只有退件越过了原本排在它前面且尚未核验的工地，才保留同合同原序完整后备。
		for _, pending := range jobs[len(checked):] {
			if !pending.reused && originalOrder[pending.input.PlanetID] < originalOrder[id] {
				review.deferred.Store(true)
				break
			}
		}
	}
	var geometry *SiteGeometryError
	early = early || shortGeometry && errors.As(failure, &geometry)
	if batchFeedback && !policy.retainedWorksites && failure != nil {
		failure = collectFactoryTails(failure, checked)
	}
	if failure != nil && early {
		return id, &earlySiteFeedback{cause: failure, pendingPower: inFlightPower}
	}
	return id, failure
}

// repairAssignment 职责：负荷不足原星补电，容量失败迁移未落位后缀，其他失败迁移单条最大产线；使用：有限局部修复；边界：保留成功前缀和其他分工，不声称穷尽所有布局。
func repairAssignment(policy assignment, previous Result, badSite int64, cause error, planets map[int64]Planet, buildable []int64) (assignment, bool) {
	var powerError *PowerLoadError
	if errors.As(cause, &powerError) && powerError.AvailableMW != nil {
		var capacityError *FactoryPlacementError
		for _, site := range previous.Planets {
			if site.PlanetID != badSite {
				continue
			}
			first, ok := powerCapacityPrefix(site, powerError)
			if !ok {
				return policy, false
			}
			capacityError = &FactoryPlacementError{FirstUnplaced: first, Err: cause}
			break
		}
		if capacityError == nil {
			return policy, false
		}
		cause = capacityError
	} else if powerError != nil {
		for _, site := range previous.Planets {
			if site.PlanetID != badSite || site.Power == nil {
				continue
			}
			adjusted, ok := policy.withMeasuredPower(site, powerError.RequiredMW)
			if !ok {
				return policy, false
			}
			policy = adjusted
			policy.moves = policy.fixedBlockMoves(previous)
			return policy, true
		}
		return policy, false
	}
	var sourceError *SourcePlacementError
	if errors.As(cause, &sourceError) && sourceError.ItemID > 0 {
		key := resourceSite{planetID: badSite, itemID: sourceError.ItemID}
		if !policy.excludedSources[key] {
			available := sourceError.AvailableRatePerMinute
			old, limited := policy.sourceLimits[key]
			if finite(available) && available > 0 && (!limited || available < old) {
				policy.sourceLimits = maps.Clone(policy.sourceLimits)
				if policy.sourceLimits == nil {
					policy.sourceLimits = map[resourceSite]float64{}
				}
				policy.sourceLimits[key] = available
				return policy, true
			}
			policy.excludedSources = maps.Clone(policy.excludedSources)
			if policy.excludedSources == nil {
				policy.excludedSources = map[resourceSite]bool{}
			}
			policy.excludedSources[key] = true
			return policy, true
		}
		return policy, false
	}
	var freight *LocalFleetError
	if errors.As(cause, &freight) && len(buildable) > 1 {
		for _, site := range previous.Planets {
			if site.PlanetID == badSite {
				if next, changed := freight.divertMineExports(policy, site); changed {
					return next, true
				}
				break
			}
		}
	}
	if policy.retainedWorksites {
		// 已验分工只修复原地矿源和供电。迁移未摆下的后缀属于普通分工的搜索空间。
		return policy, false
	}
	var factoryError *FactoryPlacementError
	if errors.As(cause, &factoryError) {
		return moveFactoryTail(policy, previous, badSite, factoryError.FirstUnplaced, planets, buildable)
	}
	next, moved := moveFactoryBlock(policy, previous, badSite, planets, buildable, func(line quant.Production) float64 {
		if freight != nil && freight.ItemID > 0 {
			// 物流反馈优先迁移真实占用该物料带口的工序。
			return math.Abs(recipeItemRate(line.Outputs, freight.ItemID) - recipeItemRate(line.Inputs, freight.ItemID))
		}
		return float64(line.MachineCount)
	})
	return next, moved != ""
}

// moveFactoryBlock 从未迁移的工序中选取影响最大的正权重块，按物料关联选承接星。
// 使用：原机位退件和下游消费改派共用。边界：只复制候选分工，不改写已排队的后备。
func moveFactoryBlock(policy assignment, previous Result, badSite int64, planets map[int64]Planet, buildable []int64, weight func(quant.Production) float64) (assignment, string) {
	var move quant.Production
	moveID := ""
	var impact float64
	used := map[int64]bool{}
	for _, site := range previous.Planets {
		used[site.PlanetID] = true
		if site.PlanetID != badSite {
			continue
		}
		if len(site.BlockIDs) != len(site.Plan.Productions) {
			return policy, ""
		}
		for i, line := range site.Plan.Productions {
			blockID := site.BlockIDs[i]
			score := weight(line)
			if !policy.changed[blockID] && score > impact {
				move = line
				moveID = blockID
				impact = score
			}
		}
	}
	if moveID == "" || move.MachineCount == 0 {
		return policy, ""
	}
	selected := connectedFactoryDestination(badSite, []quant.Production{move}, previous, used, policy.fullFactories, planets, buildable)
	if selected == 0 {
		return policy, ""
	}
	policy.moves = policy.fixedBlockMoves(previous)
	policy.moves[moveID] = selected
	policy.changed = maps.Clone(policy.changed)
	if policy.changed == nil {
		policy.changed = map[string]bool{}
	}
	policy.changed[moveID] = true
	return policy, moveID
}

// powerCapacityPrefix 职责：按实际可放供电容量保留制造前缀；使用：燃料机组空间反馈；边界：仅扣除迁移必定释放的机器额定负荷，辅助设备和其他基础设施仍保留在固定需求中，下一轮重新核算并严格布局。
func powerCapacityPrefix(site PlanetPlan, feedback *PowerLoadError) (int, bool) {
	if site.Power == nil || feedback.AvailableMW == nil || len(site.Plan.Productions) == 0 || len(site.BlockIDs) != len(site.Plan.Productions) {
		return 0, false
	}
	available, required := *feedback.AvailableMW, max(site.Power.RequiredMW, feedback.RequiredMW)
	if !finite(available) || available < 0 || !finite(required) || required <= available+1e-6 {
		return 0, false
	}
	loads := make([]float64, len(site.Plan.Productions))
	manufacturing := 0.0
	for i, production := range site.Plan.Productions {
		load := production.PowerMW
		if production.Capacity != nil {
			load = production.Capacity.PowerMW
		}
		if !finite(load) || load < 0 {
			return 0, false
		}
		loads[i] = load
		manufacturing += load
	}
	if !finite(manufacturing) || manufacturing <= 0 || required+1e-6 < manufacturing || required-manufacturing > available+1e-6 {
		return 0, false
	}
	first := len(loads)
	for first > 0 && required > available+1e-6 {
		first--
		required -= loads[first]
	}
	return first, first < len(loads) && required <= available+1e-6
}

// factoryDestination 先复用已开工的星球，再按可建设地表、距离和星球编号选择制造承接星。
func factoryDestination(from int64, used, full map[int64]bool, planets map[int64]Planet, buildable []int64) int64 {
	var selected int64
	for _, id := range buildable {
		if id == from || full[id] {
			continue
		}
		if selected == 0 || preferFactoryHost(planets[from], planets[id], planets[selected], used) {
			selected = id
		}
	}
	return selected
}

// validateWorld 职责：校验星球主键、坐标和实际建设目标；使用：Plan；边界：未知资源可在求解结果中诊断。
func validateWorld(req Request, world World) (map[int64]Planet, []int64, []int64, error) {
	planets := make(map[int64]Planet, len(world.Planets))
	buildable := []int64{}
	for _, planet := range world.Planets {
		if !planet.ResourcesKnown && enabled(req.EnableMining, true) && world.CachedResources != nil {
			if resources, known, found := world.CachedResources(planet.ID); found {
				planet.Resources, planet.ResourcesKnown, planet.resourcesChecked = resources, known, true
			}
		}
		if planet.ID <= 0 || planet.StarID <= 0 || !finite(planet.Position[0]) || !finite(planet.Position[1]) || !finite(planet.Position[2]) {
			return nil, nil, nil, fmt.Errorf("星球身份或坐标无效")
		}
		if planet.Radius < 0 || !finite(planet.Radius) {
			return nil, nil, nil, fmt.Errorf("星球 %d 的运输半径无效", planet.ID)
		}
		if _, exists := planets[planet.ID]; exists {
			return nil, nil, nil, fmt.Errorf("存在重复星球 %d", planet.ID)
		}
		resources := map[int]bool{}
		for _, resource := range planet.Resources {
			if resources[resource.ItemID] || resource.ItemID <= 0 {
				return nil, nil, nil, fmt.Errorf("星球 %d 存在重复或无效资源 %d", planet.ID, resource.ItemID)
			}
			resources[resource.ItemID] = true
			for _, value := range []float64{resource.BaseRatePerMinute, resource.Count, resource.CapacityPerMinute, resource.UnitRatePerMinute} {
				if !finite(value) || value < 0 {
					return nil, nil, nil, fmt.Errorf("星球 %d 的资源能力无效", planet.ID)
				}
			}
			if resource.RemainingItems != nil && (!finite(*resource.RemainingItems) || *resource.RemainingItems < 0) {
				return nil, nil, nil, fmt.Errorf("星球 %d 的资源储量无效", planet.ID)
			}
		}
		planets[planet.ID] = planet
		if planet.Buildable {
			buildable = append(buildable, planet.ID)
		}
	}
	if len(buildable) == 0 {
		return nil, nil, nil, fmt.Errorf("存档中没有可建设星球")
	}
	if req.CenterPlanetID != 0 && !planets[req.CenterPlanetID].Buildable {
		return nil, nil, nil, fmt.Errorf("中心星球不可建设或不存在")
	}
	if req.StoragePlanetID != 0 && !planets[req.StoragePlanetID].Buildable {
		return nil, nil, nil, fmt.Errorf("仓储星球不可建设或不存在")
	}
	targets := map[int]bool{}
	if len(req.TargetPlanetIDs) > 0 && len(req.TargetPlanetIDs) != len(req.Quant.Targets) {
		return nil, nil, nil, fmt.Errorf("每个交付目标须对应一颗目的星或自动选择")
	}
	for i, id := range req.TargetPlanetIDs {
		if id != 0 && !planets[id].Buildable {
			return nil, nil, nil, fmt.Errorf("第 %d 项交付星球不可建设或不存在", i+1)
		}
	}
	for _, target := range req.Quant.Targets {
		targets[target.ItemID] = true
	}
	for item, id := range req.DeliveryPlanetIDs {
		if !targets[item] || id != 0 && !planets[id].Buildable {
			return nil, nil, nil, fmt.Errorf("物品 %d 的交付星球不适用", item)
		}
	}
	slices.Sort(buildable)
	return planets, slices.Sorted(maps.Keys(planets)), buildable, nil
}

// centerOrder 职责：优先考虑靠近目标交付及原料的中心；使用：有限候选顺序；边界：固定中心不参与排序。
func centerOrder(req Request, base quant.Result, planets map[int64]Planet, buildable []int64) []int64 {
	if req.CenterPlanetID != 0 {
		return []int64{req.CenterPlanetID}
	}
	demand := map[int]float64{}
	for _, item := range base.RawInputs {
		demand[item.ItemID] += item.RatePerMinute
	}
	score := map[int64]float64{}
	for _, id := range buildable {
		planet := planets[id]
		for _, resource := range planet.Resources {
			capacity, _, _ := resourceCapacity(req, resource, demand[resource.ItemID])
			score[id] += math.Min(capacity, demand[resource.ItemID])
		}
		for index, target := range req.Quant.Targets {
			if location := req.deliveryPlanet(index, target.ItemID); location != 0 {
				score[id] -= math.Log1p(distance(planet, planets[location])) * target.RatePerMinute
			}
		}
	}
	order := slices.Clone(buildable)
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if score[a] != score[b] {
			return score[a] > score[b]
		}
		return !planets[a].HasFactory && planets[b].HasFactory
	})
	return order
}

// evaluate 职责：对一个分工同时结清所有物料；使用：候选搜索；边界：只输出可重建逐星球守恒图的切片。
func evaluate(ctx context.Context, req Request, base quant.Result, planets map[int64]Planet, ids, buildable []int64, profile transport.VesselProfile, assignment assignment, rules func(int64, int64, int64) (bool, bool)) Result {
	miningBeltLevel := req.ConstructionBeltLevel
	if !assignment.estimateLocalPower {
		req.ConstructionDroneCargo = 0
		req.ConstructionBeltLevel = 0
	}
	result := Result{CenterPlanetID: assignment.center, Plan: base, Preference: req.Preference, Status: "ready", Logistics: req.Logistics}
	if len(base.UnsupportedInputs) != 0 {
		return unsupportedInputs(base)
	}
	c := candidate{ctx: ctx, req: req, center: assignment.center, ids: ids, world: make(map[int64]*location, len(ids)), profile: profile, result: result}
	if shared, _ := ctx.Value(unitFuelQuantifierKey{}).(*fuelQuantifier); shared != nil {
		c.geometry = shared.geometryFor(ids, planets)
	}
	c.miningBeltLevel = miningBeltLevel
	c.excludedSources = assignment.excludedSources
	c.sourceLimits = assignment.sourceLimits
	c.prioritySolid = assignment.prioritySolid
	c.surveyedMining = assignment.surveyedMining
	c.preferredMiningRoutes = assignment.preferredMiningRoutes
	c.measuredCoalLocal = assignment.measuredCoalLocal
	c.powerMultipliers = assignment.powerMultipliers
	c.checkedGenerators = assignment.checkedGenerators
	c.relayoutPower = assignment.relayoutPower
	if assignment.retainedWorksites {
		c.powerMargins = assignment.powerMargins
	}
	c.localSurplusItem = assignment.localSurplusItem
	c.estimateExportRelay = assignment.estimateExportRelay
	c.powerSiteLimits = assignment.powerSiteLimits
	c.remoteRules = rules
	for _, id := range ids {
		c.world[id] = &location{planet: planets[id], balance: map[int]float64{}, plan: PlanetPlan{PlanetID: id}}
		c.world[id].plan.SplitFreightQuote = id == assignment.splitFreightSite && isMaterialQuote(ctx)
	}
	items, raw, explicit := map[int]bool{}, map[int]bool{}, map[int]bool{}
	for _, item := range base.RawInputs {
		raw[item.ItemID] = true
	}
	for _, item := range base.ExternalInputItemIDs {
		explicit[item] = true
	}
	blockIDs := productionBlockIDs(base.Productions)
	usedFactories := map[int64]bool{}
	hosts := buildable
	if len(assignment.dryFactoryHosts) != 0 {
		hosts = assignment.dryFactoryHosts
	}
	for _, id := range assignment.moves {
		usedFactories[id] = true
	}
	var scores placementScores
	for index, p := range base.Productions {
		blockID := blockIDs[index]
		site := c.world[assignment.moves[blockID]]
		if site == nil || len(assignment.dryFactoryHosts) != 0 && !slices.Contains(assignment.dryFactoryHosts, site.planet.ID) {
			strategy := assignment.strategy
			if len(assignment.dryFactoryHosts) != 0 {
				strategy = 3
			}
			site = c.placement(p, hosts, strategy, raw, explicit, &scores)
			if assignment.fullFactories[site.planet.ID] {
				scores.values = scores.values[:0]
				destination := factoryDestination(site.planet.ID, usedFactories, assignment.fullFactories, planets, hosts)
				if destination == 0 {
					c.result.Status = "layout_not_found"
					c.result.Warnings = append(c.result.Warnings, "本轮已尝试的星球没有剩余制造容量，无法安放新增模块")
					return c.result
				}
				site = c.world[destination]
			}
		} else {
			// 指定工地改变了该星的余额，下一块重新给全部候选评分。
			scores.values = scores.values[:0]
		}
		usedFactories[site.planet.ID] = true
		site.plan.BlockIDs = append(site.plan.BlockIDs, blockID)
		site.plan.Plan.Productions = append(site.plan.Plan.Productions, p)
		site.plan.Plan.MachineCount += p.MachineCount
		site.plan.Plan.PowerMW += p.PowerMW
		for _, input := range p.Inputs {
			items[input.ItemID] = true
			site.balance[input.ItemID] -= input.RatePerMinute
		}
		for _, output := range p.Outputs {
			items[output.ItemID] = true
			site.balance[output.ItemID] += output.RatePerMinute
		}
	}
	if assignment.retainedWorksites {
		for id, order := range assignment.previousBlocks {
			if site := c.world[id]; site != nil {
				retainFactoryBlockOrder(&site.plan, order)
			}
		}
	}
	deliver := func(id int64, target quant.Target) {
		c.world[id].balance[target.ItemID] -= target.RatePerMinute
		c.world[id].add(Port{ItemID: target.ItemID, Kind: "delivery", RatePerMinute: target.RatePerMinute})
		items[target.ItemID] = true
	}
	for index, target := range req.Quant.Targets {
		id := req.deliveryPlanet(index, target.ItemID)
		if id == 0 {
			id = assignment.center
		}
		deliver(id, target)
	}
	for _, product := range base.ByproductTargets {
		deliver(assignment.center, product)
	}
	// 先采集/制造辅助燃料并汇集至中心，确保这部分采矿负荷进入本轮电源计算。
	for _, supply := range req.energySupply {
		c.world[c.center].balance[supply.ItemID] -= supply.RatePerMinute
		items[supply.ItemID] = true
	}
	c.selectWarehouse(base, buildable, assignment)
	itemOrder := slices.Sorted(maps.Keys(items))
	if i := slices.Index(itemOrder, c.prioritySolid); i > 0 {
		copy(itemOrder[1:i+1], itemOrder[:i])
		itemOrder[0] = c.prioritySolid
	}
	for _, item := range itemOrder {
		if ctx.Err() != nil {
			return c.result
		}
		c.missing = false
		c.allocate(item, raw[item], explicit[item], false)
		if c.failure != "" {
			c.result.Status = "infeasible"
			if c.missing {
				c.result.Status = "missing_data"
			}
			c.result.Warnings = append(c.result.Warnings, c.failure)
			return c.result
		}
	}
	for _, supply := range req.energySupply {
		c.world[c.center].balance[supply.ItemID] += supply.RatePerMinute
	}
	beforePower := make(map[int64]float64, len(c.world))
	for id, site := range c.world {
		beforePower[id] = site.plan.OutboundVesselMW
	}
	if err := c.planPower(); err != nil {
		c.result.Status = "infeasible"
		c.result.Warnings = append(c.result.Warnings, err.Error())
		return c.result
	}
	if !matchingEnergySupply(req.energySupply, c.result.EnergyNeeds) {
		if !energyCovered(c.result.EnergyNeeds, req.energySupply) {
			// 换电或减少机组后先改辅助目标，再结算仓储。保留本轮已核准的自动电源以免去煤后重新选煤。
			c.result.settledAutoPower = map[int64]int{}
			for _, id := range c.ids {
				power := c.world[id].plan.Power
				if power != nil && power.FacilityID > 0 && req.energyChoice(id).Mode == "auto" {
					c.result.settledAutoPower[id] = power.FacilityID
				}
			}
		}
		return c.result
	}
	for _, item := range itemOrder {
		c.missing = false
		c.allocateSurplus(item)
		if c.failure != "" {
			c.result.Status = "infeasible"
			if c.missing {
				c.result.Status = "missing_data"
			}
			c.result.Warnings = append(c.result.Warnings, c.failure)
			return c.result
		}
	}
	// 确定燃料、透镜、电池循环和副产物的真实航线后，重做本候选的供电和燃料量化。
	for id, site := range c.world {
		extra := site.plan.OutboundVesselMW - beforePower[id]
		if extra > req.postPowerShipping[id]+quant.FlowTolerance(extra, req.postPowerShipping[id]) {
			if c.result.postPowerShipping == nil {
				c.result.postPowerShipping = make(map[int64]float64, len(req.postPowerShipping)+1)
				maps.Copy(c.result.postPowerShipping, req.postPowerShipping)
			}
			c.result.postPowerShipping[id] = extra
		}
	}
	if len(c.result.postPowerShipping) > 0 {
		return c.result
	}
	if err := c.finalize(ctx, base); err != nil {
		c.result.Status = "infeasible"
		c.result.Planets = nil
		c.result.Warnings = append(c.result.Warnings, err.Error())
		return c.result
	}
	if err := c.checkGrid(); err != nil {
		c.result.Status = "infeasible"
		c.result.Planets = nil
		c.result.Warnings = append(c.result.Warnings, err.Error())
		return c.result
	}
	c.result.Score, c.result.ScoreBasis = c.score()
	// 仓星和缓冲条件共用实际施工端口，不沿用量化阶段的余料估算。
	var sitesWithStorage int
	for _, site := range c.result.Planets {
		if slices.ContainsFunc(site.Ports, func(port Port) bool { return port.Kind == "storage" }) {
			c.result.StoragePlanetID = site.PlanetID
			sitesWithStorage++
		}
	}
	if sitesWithStorage > 1 {
		c.result.StoragePlanetID = 0
		c.result.Warnings = append(c.result.Warnings, fmt.Sprintf("余料按施工清单分别暂存在 %d 颗星球，请逐星留出仓容并持续消纳。", sitesWithStorage))
	}
	for _, external := range c.result.External {
		if external.Kind == "resource-data" {
			c.result.Status = "missing_data"
			break
		}
		if external.Kind == "resource-shortfall" || external.Kind == "collector-placement" {
			c.result.Status = "infeasible"
		} else if c.result.Status == "ready" {
			c.result.Status = "conditional"
		}
	}
	if len(c.result.Routes) > 0 {
		c.result.Warnings = append(c.result.Warnings, "航线按存档与船运科技估算。请保留各发货塔的曲速距离，飞船排队、转向和避障会影响实际到货时间。")
	}
	if sitesWithStorage > 0 {
		c.result.Warnings = append(c.result.Warnings, fmt.Sprintf("副产物仓储覆盖 %.4g 分钟，装满前须清理或持续消耗", req.StorageMinutes))
		if c.result.Status == "ready" {
			c.result.Status = "conditional"
		}
	}
	for i := range c.result.Planets {
		if assignment.coalFirstSites[c.result.Planets[i].PlanetID] {
			c.result.Planets[i] = coalFirstOnSite(c.result.Planets[i])
		}
	}
	return c.result
}

// placementScores 供同一分工的相邻制造块复用。候选星序、策略、可用矿区和外供声明在这次分工内固定。
type placementScores struct {
	values          []float64
	inputs, outputs []quant.ItemRate
	last            int
}

// placement 职责：在固定中心及外围就近策略中为整条产线选址；使用：候选构建；边界：保留逐项评分和同分顺序。
func (c *candidate) placement(production quant.Production, buildable []int64, strategy int, raw, external map[int]bool, scores *placementScores) *location {
	center := c.world[c.center]
	if strategy == 0 {
		scores.values = scores.values[:0]
		return center
	}
	if strategy < 3 {
		var receiver int64
		var largestDelivery float64
		for index, target := range c.req.Quant.Targets {
			if id := c.req.deliveryPlanet(index, target.ItemID); target.ItemID == production.MainItemID && id != 0 && target.RatePerMinute > largestDelivery {
				receiver, largestDelivery = id, target.RatePerMinute
			}
		}
		if receiver != 0 {
			scores.values = scores.values[:0]
			return c.world[receiver]
		}
	}
	// 相邻块的进出料相同，只有刚接单的星球改变了余额；其余星球对这一块的评分逐位相同。
	repeat := len(scores.values) == len(buildable) && slices.Equal(scores.inputs, production.Inputs) && slices.Equal(scores.outputs, production.Outputs)
	if !repeat {
		scores.values = slices.Grow(scores.values[:0], len(buildable))[:len(buildable)]
		scores.inputs, scores.outputs = production.Inputs, production.Outputs
	}
	bestID, bestScore := c.center, math.Inf(-1)
	changed := scores.last
	for i, id := range buildable {
		if !repeat || i == changed {
			site := c.world[id]
			if !site.centerKnown {
				site.centerPenalty = math.Log1p(distance(center.planet, site.planet))
				site.centerKnown = true
			}
			score := 0.0
			for _, in := range production.Inputs {
				balance := site.balance[in.ItemID]
				localOutput := min(in.RatePerMinute, max(0, balance))
				score += localOutput * float64(strategy)
				if raw[in.ItemID] && !external[in.ItemID] {
					score += c.miningContribution(site, in.ItemID, max(0, -balance), in.RatePerMinute-localOutput)
				}
			}
			for _, out := range production.Outputs {
				score += math.Min(out.RatePerMinute, math.Max(0, -site.balance[out.ItemID]))
			}
			scores.values[i] = score - site.centerPenalty/float64(strategy)
		}
		score := scores.values[i]
		if score > bestScore || score == bestScore && id == c.center {
			bestID, bestScore, scores.last = id, score, i
		}
	}
	return c.world[bestID]
}

// rank 职责：优先无附加前提的候选；使用：排序；边界：缺资源数据的方案仍可作为带条件草案验证。
func rank(status string) int {
	switch status {
	case "ready":
		return 0
	case "conditional":
		return 1
	default:
		return 2
	}
}

// fingerprint 职责：避免为相同产线布局重复生成；使用：候选去重；边界：保留分工与端口差异。
func fingerprint(item Result, fullSearch map[int64]factorySearchDepth) string {
	var key strings.Builder
	fmt.Fprint(&key, item.CenterPlanetID)
	for _, id := range slices.Sorted(maps.Keys(fullSearch)) {
		fmt.Fprintf(&key, "/选区%d=%d", id, fullSearch[id])
	}
	for _, site := range item.Planets {
		fmt.Fprint(&key, "/", site.PlanetID, ":", site.Plan.PlanID, site.BlockIDs, site.Ports, site.Power, site.Photons, site.OutboundFleet, site.Inbound, site.WarpDisabled)
		if site.SplitFreightQuote {
			key.WriteString("/分货报价")
		}
	}
	return key.String()
}
