package industryplan

// 文件职责：将可选副产物加工接入制造、物流和蓝图核验；使用：产业订单；边界：失败缩量不更改主目标或用户选项。

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// PreviewByproductProducts 职责：用主订单有效配方和净余量筛选可加工品；使用：选择加工品前；
// 边界：不读取新矿点、不分工，不把尚未确定的燃料量或布局能力当作供给。
// 逻辑流：先应用同一世界的量化默认值，再比较自动配方，最后用该配方的主单净余料独立试算各成品。
func PreviewByproductProducts(ctx context.Context, req Request, world World) ([]quant.ItemRate, []quant.Target, error) {
	targets, err := quant.ProjectIndustryTargets(req.Quant.Targets)
	if err != nil {
		return nil, nil, err
	}
	req.Quant.Targets = targets
	req, _, err = normalize(req)
	if err != nil {
		return nil, nil, err
	}
	world.CachedResources = nil
	planets, _, _, err := validateWorld(req, world)
	if err != nil {
		return nil, nil, err
	}
	req = planningDefaults(req, planets, world.ResolveResources != nil)
	if err := validateDirectResources(req, planets, world.ResolveResources != nil); err != nil {
		return nil, nil, err
	}
	opening, err := quantifyPrimaryOpening(ctx, req, world)
	if err != nil {
		return nil, nil, err
	}
	req.Quant.Scheme = opening.scheme
	return quant.ByproductCandidates(ctx, req.Quant, !req.AllowByproductSupplement)
}

// Plan 职责：生成主订单及能施工的可选加工；使用：产业工作区；边界：可选加工不阻塞原单交付，候选完整复核后才接收。
func Plan(ctx context.Context, req Request, world World, validate Validator, progress func(Progress)) (Result, error) {
	return planByproductOrders(ctx, req, world, validate, progress, nil)
}

// planByproductOrders 在首档物料报价因实测机位不足即将缩量时，可先用同档完整的实物运输合同试一次。
// 普通联合规划没有另一个入口，重试失败时仍按原退件决定下档，不混用两轮的供需或工地回执。
func planByproductOrders(ctx context.Context, req Request, world World, validate Validator, progress func(Progress), fullFreight func(Request, quant.Result) (Result, bool)) (Result, error) {
	// 后续可能缩放目标或为同一物品追加发电自用量，先统一成跨星球使用的每分钟速率。
	targets, err := quant.ProjectIndustryTargets(req.Quant.Targets)
	if err != nil {
		return Result{}, err
	}
	req.Quant.Targets = targets
	if len(req.ByproductProductIDs) == 0 {
		return planOrder(ctx, req, world, validate, progress)
	}
	dataset, err := quant.LoadVanillaDataset(req.Quant.Dataset)
	if err != nil {
		return Result{}, err
	}
	name := func(id int) string {
		if item := dataset.ByID[id].Name; item != "" {
			return item
		}
		return strconv.Itoa(id)
	}
	ctx = context.WithValue(ctx, verifiedLayoutsKey{}, map[int64]verifiedLayout{})
	ctx = context.WithValue(ctx, siteCheckStatsKey{}, map[int64]siteCheckStats{})
	withProducts := req
	ordered := req.Quant.WithByproductProducts(req.ByproductProductIDs, !req.AllowByproductSupplement)
	var limits map[int]float64
	var preferred *byproductPriorityQuote
	var excluded map[int]byproductLimitReason
	var failedStages []string
	var priorSources *byproductSources
	// 满额退件后按实际缺口下探两档。优先成品的恢复报价若不能施工，仍试这一档原有的保守加工量。
	for attempt := 0; attempt < 3; {
		trial := byproductTrial{last: attempt == 2 && preferred == nil, priorSources: priorSources}
		withProducts.byproductTrial = &trial
		withProducts.Quant = ordered.WithByproductOutputLimits(limits)
		book, err := planOrder(ctx, withProducts, world, validate, progress)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		priorSources = trial.passedSources
		ready := err == nil && (book.Status == "ready" || book.Status == "conditional") && (validate == nil || book.Verified)
		if ready {
			book.ByproductProducts = slices.Clone(book.Plan.ByproductTargets)
			if attempt == 0 || len(book.ByproductProducts) > 0 && (preferred == nil || preferred.improves(book.Plan)) {
				if attempt > 0 {
					book.Warnings = append(book.Warnings, failedStages...)
					book.Warnings = append(book.Warnings, "副产物加工已按较低产量通过复核。")
				}
				return summarizeByproductProducts(book, req.ByproductProductIDs, excluded, name), nil
			}
			if preferred == nil {
				break
			}
		}
		targets := book.Plan.ByproductTargets
		if len(targets) == 0 {
			targets = trial.plan.ByproductTargets
		} else if len(trial.plan.ByproductTargets) == 0 {
			// 燃料制造形成的余料只在加上辅助目标后出现。用退件量化的同一份主单及燃料目标下探，而非跳过小档。
			trial.plan = book.Plan
			trial.quant.Targets = slices.Clone(book.Plan.Targets[:len(book.Plan.Targets)-len(targets)])
		}
		if fullFreight != nil && attempt == 0 && err == nil && len(targets) > 0 && trial.retryFullFreight(book) {
			want := quant.Result{ByproductTargets: targets}
			if joint, ok := fullFreight(withProducts, want); ok {
				joint.ByproductProducts = slices.Clone(joint.Plan.ByproductTargets)
				return summarizeByproductProducts(joint, req.ByproductProductIDs, excluded, name), nil
			}
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
		}
		rates := make([]string, 0, len(targets))
		for _, target := range targets {
			rates = append(rates, fmt.Sprintf("%s %g 件/分钟", name(target.ItemID), target.RatePerMinute))
		}
		stage := fmt.Sprintf("副产物加工第 %d 档", attempt+1)
		if preferred != nil {
			stage += "的优先加工报价"
		}
		if len(rates) > 0 {
			stage += "（" + strings.Join(rates, "、") + "）"
		}
		detail := trial.failureReason(book, name)
		if ready {
			detail = "结算配套消耗后，优先增量与原低档各项净交付未能同时保留"
		}
		reason := stage + "未通过，" + detail + "。"
		failedStages = append(failedStages, reason)
		if preferred != nil {
			limits, preferred = preferred.fallback, nil
		} else {
			if trial.last || len(trial.plan.ByproductTargets) == 0 {
				break
			}
			limits, excluded = trial.lowerLimits(ctx, req.ByproductProductIDs, attempt)
			preferred = trial.restorePriorityWithinSupply(ctx, book, limits, req.Quant.Targets)
			if preferred != nil {
				limits = preferred.limits
			}
			attempt++
		}
		if progress != nil {
			progress(Progress{Trace: &ProgressTrace{Kind: "byproduct-scale-down", Reason: reason}})
		}
	}
	primary, primaryErr := planOrder(ctx, req, world, validate, progress)
	if primaryErr == nil && (primary.Status == "ready" || primary.Status == "conditional") {
		primary.Warnings = append(primary.Warnings, failedStages...)
		primary.Warnings = append(primary.Warnings, "副产物加工各档均未通过复核，本次按主订单交付。")
	}
	return primary, primaryErr
}

// summarizeByproductProducts 职责：提示没有额外交付的候选；使用：已获选工包；边界：不把加工目标混入原订单。
func summarizeByproductProducts(book Result, ids []int, excluded map[int]byproductLimitReason, name func(int) string) Result {
	seen := make(map[int]bool, len(ids))
	var pending []string
	for _, id := range ids {
		if seen[id] || byproductTargetRate(book.Plan, id) > 0 {
			continue
		}
		seen[id] = true
		if reason, ok := excluded[id]; ok {
			limit := name(reason.itemID) + "的采集接驳缺口"
			if reason.storage {
				limit = name(reason.itemID) + "仓缺少塔位"
			}
			book.Warnings = append(book.Warnings, fmt.Sprintf("副产物加工未产出%s，依据本轮实测的%s，此档将该成品的加工量限制为 0。", name(id), limit))
		} else {
			pending = append(pending, name(id))
		}
	}
	if len(pending) > 0 {
		book.Warnings = append(book.Warnings, fmt.Sprintf("副产物加工未能额外交付%s。", strings.Join(pending, "、")))
	}
	return book
}

// byproductTrial 职责：记录本次失败候选的量化与实际缺口；使用：从逐星施工转交量化重试；边界：仅提供下一轮的估计，不认定其它布局不可行。
type byproductTrial struct {
	priorSources    *byproductSources                  // 同单上一报价的已勘查分配，仅用于优先试算。
	passedSources   *byproductSources                  // 本档首次通过矿区预检的修复值，不带工厂或物流退件。
	sourceSteps     []sourceLimitStep                  // 普通分配实际采用的矿口修复顺序，不累计实摆之后的退件。
	quant           quant.Request                      // 实际选用的量化配置，包括自动配方和存档约束。
	plan            quant.Result                       // 定施工回退上限的量化，默认不含燃料；仅在燃料引入首批余料时采用退件量化。
	primary         *quant.Result                      // 同配方的无加工量化，用于判断实接缺口是否值得缩减可选工序。
	storage         *StorageSiteError                  // 缺少可施工塔位的物品和数量。
	storageCapacity float64                            // 同次合同和已放塔数估算的库存吞吐，单位件/分钟。
	other           error                              // 记录最后一次施工退件，供失败分类。
	sourceItem      int                                // 多矿区实测缺额或同矿持续退件所涉及的原料。
	sourceGap       float64                            // 触发本档缩量的实测接驳缺额，单位件/分钟。
	sourceCapacity  float64                            // 按此次原料退件推算的试排用量上限，不作为矿源全局授权。
	sourceMisses    map[resourceSite]byproductSiteMiss // 同矿同物料的缺口进展，仅用于切换加工档。
	fleetMisses     map[resourceSite]byproductSiteMiss // 同星同货的机位超额比例，独立于塔序与文案中的速率。
	incrementScale  float64                            // 多矿区同时受阻时用于下次试排的增量比例，零表示沿用通常的缩量。
	repeats         map[string]int                     // 计数同星且相同实测退件，区分停滞与发现新可修复问题。
	last            bool                               // 最低试算档保留正常修复搜索，不按同类退件提前结束。
	reduce          bool                               // 本档因实际反馈结束。外层不再跑更重的自动配方后备。
}

// byproductSiteMiss 职责：追踪同星同货的实测缺口；使用：矿口与机位各自比较；边界：不跨候选累加缺口。
type byproductSiteMiss struct {
	best float64 // 本档最近一次显著缩小后的正缺口。
	seen int     // 未进一步缩小缺口的实测反馈数。
}

// observe 职责：记录一次正缺口；使用：同星同货连续实摆后决定是否下探；边界：显著改善时重新计算停滞次数。
func (m byproductSiteMiss) observe(gap float64) byproductSiteMiss {
	if m.best == 0 || gap < 0.9*m.best {
		m.best, m.seen = gap, 0
	}
	m.seen++
	return m
}

// retrySameRate 在邻系方案触发缩量时先试尚未经施工的同系报价；新工地沿用本档量化，重新测量实物缺口。
func (t *byproductTrial) retrySameRate(local *evaluated, center int64, tried map[string]bool) bool {
	if local == nil || local.policy.center != center {
		return false
	}
	key := local.policy.searchFingerprint(local.result)
	if tried[key] {
		return false
	}
	tried[key] = true
	*t = byproductTrial{last: t.last, quant: t.quant, plan: t.plan, primary: t.primary, passedSources: t.passedSources}
	return true
}

// biggestByproductWarehouse 职责：优先派发最重的仓储星；使用：实际核验可选加工；边界：其他场地仍须全部实摆。
func biggestByproductWarehouse(book Result) int64 {
	var id int64
	var largest int
	for _, site := range book.Planets {
		for _, port := range site.Ports {
			if port.Kind == "storage" && port.StorageItems > largest {
				id, largest = site.PlanetID, port.StorageItems
			}
		}
	}
	return id
}

// shouldRetune 职责：识别仓位缺口或持续施工退件；使用：同加工量的布局失败后；边界：轻微缺口允许先修布局，单星仓不改成分仓。
func (t *byproductTrial) shouldRetune(ctx context.Context, req Request, book Result, id int64, cause error) bool {
	t.other = cause
	var storage *StorageSiteError
	if errors.As(cause, &storage) && storage.MissingStations > 0 {
		perTower, _ := transport.StationItemCapacity(2104)
		for _, site := range book.Planets {
			if site.PlanetID != id || perTower <= 0 {
				continue
			}
			for _, port := range site.Ports {
				if port.Kind != "storage" || port.ItemID != storage.ItemID || port.StorageItems <= 0 {
					continue
				}
				required := 1 + (port.StorageItems-1)/perTower
				t.storage = storage
				t.storageCapacity = port.RatePerMinute * float64(max(0, required-storage.MissingStations)) / float64(required)
				// 最低档的自动单星仓仍可试同档其他仓星和分工。明确指定仓星的订单不能通过换星消解缺口。
				if !req.canDistributeStorage() && (!t.last || req.StoragePlanetID != 0) && storage.MissingStations >= max(2, required/8) {
					return true
				}
			}
		}
	}
	if t.last {
		return false
	}
	var source *SourcePlacementError
	if errors.As(cause, &source) {
		return t.retuneForSource(ctx, book, id, source, cause)
	}
	var fleet *LocalFleetError
	if errors.As(cause, &fleet) && fleet.ItemID > 0 && fleet.Capacity > 0 && fleet.Required > fleet.Capacity {
		// 机组或配船变化会改写塔号及货率末位，同一货物的超额仍可按机位比对。只下探能减轻此货需求的订单。
		if primary := t.primaryPlan(ctx); primary != nil && significant(byproductMaterialDemand(t.plan, fleet.ItemID)-byproductMaterialDemand(*primary, fleet.ItemID)) {
			if t.fleetMisses == nil {
				t.fleetMisses = map[resourceSite]byproductSiteMiss{}
			}
			key := resourceSite{id, fleet.ItemID}
			miss := t.fleetMisses[key].observe(float64(fleet.Required-fleet.Capacity) / float64(fleet.Capacity))
			t.fleetMisses[key] = miss
			return miss.seen >= 2
		}
	}
	// 不限依次调查不同矿口或继续修复还在变化的欠电回执。只对已反复撞回的相同退件缩量。
	if t.repeats == nil {
		t.repeats = make(map[string]int)
	}
	reason, _, _ := strings.Cut(cause.Error(), "\n")
	key := fmt.Sprintf("%d/%s", id, reason)
	t.repeats[key]++
	return t.repeats[key] >= 3
}

// retuneForSource 职责：在可选加工显著增加已缺原料时提前降低负荷；使用：独立矿口和同批预检反馈；
// 边界：同一物料只汇合同轮不同矿口，跨轮只看同矿种的缺口是否继续缩小。
func (t *byproductTrial) retuneForSource(ctx context.Context, book Result, id int64, first *SourcePlacementError, cause error) bool {
	if t.primaryPlan(ctx) == nil {
		return false
	}
	var batch *siteFeedbackBatch
	errors.As(cause, &batch)
	short := sourceShortfalls(book, id, first, batch)
	if t.sourceMisses == nil {
		t.sourceMisses = map[resourceSite]byproductSiteMiss{}
	}
	sum, stalled := map[int]float64{}, map[int]float64{}
	seen := map[int]int{}
	for key, deficit := range short {
		miss := t.sourceMisses[key].observe(deficit)
		t.sourceMisses[key] = miss
		if miss.seen >= 2 {
			stalled[key.itemID] = max(stalled[key.itemID], deficit)
		}
		sum[key.itemID] += deficit
		seen[key.itemID]++
	}
	var dominantItem int
	var dominantScale, dominantGap, dominantCapacity float64
	for _, input := range t.plan.RawInputs {
		primary := recipeItemRate(t.primary.RawInputs, input.ItemID)
		extra := input.RatePerMinute - primary
		// 仅缩减能影响总采集量的可选工序。不要用和小档选项无关的硬缺口截断正常修复。
		if !significant(extra) || extra < 0.01*input.RatePerMinute {
			continue
		}
		gap := stalled[input.ItemID]
		if seen[input.ItemID] >= 2 && sum[input.ItemID] >= 0.5*extra {
			gap = max(gap, sum[input.ItemID])
		}
		if gap >= 0.125*extra {
			t.sourceItem, t.sourceGap, t.sourceCapacity = input.ItemID, gap, max(primary, input.RatePerMinute-gap)
			return true
		}
		// 加工线比主线大数倍时，按新增总量衡量会忽略分散在许多星球的缺口。
		// 同批多矿区实接的总缺额已够供应整个主单，下一档先试一份主单规模的新增用料。
		// 这只是下一档的搜索步幅，仓储和后选产品仍按原物料账及实测可供量核算。
		if seen[input.ItemID] >= 2 && significant(primary) && extra > primary && sum[input.ItemID] >= primary {
			scale := primary / extra
			if dominantItem == 0 || scale < dominantScale {
				dominantItem, dominantScale = input.ItemID, scale
				dominantGap, dominantCapacity = sum[input.ItemID], max(primary, input.RatePerMinute-sum[input.ItemID])
			}
		}
	}
	if dominantItem != 0 {
		t.sourceItem, t.sourceGap, t.sourceCapacity = dominantItem, dominantGap, dominantCapacity
		t.incrementScale = dominantScale
		return true
	}
	return false
}

// primaryPlan 职责：取得同一配方和必需目标关闭加工的用量；使用：辨别可选工序是否增加了受限货物；边界：量化失败不产生缩量依据。
func (t *byproductTrial) primaryPlan(ctx context.Context) *quant.Result {
	if t.primary == nil {
		primary, err := quant.SolveForIndustry(ctx, t.quant.WithByproductProducts(nil, false))
		if err != nil {
			return nil
		}
		t.primary = &primary
	}
	return t.primary
}

// byproductMaterialDemand 职责：求同一物品的制造消耗和净交付；使用：比较机位退件在开关加工时的需货量；边界：不把塔间转运当成额外消费。
func byproductMaterialDemand(plan quant.Result, item int) float64 {
	var total float64
	for _, row := range plan.Productions {
		total += recipeItemRate(row.Inputs, item)
	}
	for _, target := range plan.Targets {
		if target.ItemID == item {
			total += target.RatePerMinute
		}
	}
	return total
}

// byproductPriorityQuote 保留优先成品的增量报价和原低档，供施工结算时复查和回退。
type byproductPriorityQuote struct {
	limits, fallback map[int]float64
	lower            quant.Result
	firstItem        int
}

// improves 核对实际保住的低档净交付与首个恢复项的增量，包括发电自用等配套已经并入的量化。
func (q byproductPriorityQuote) improves(plan quant.Result) bool {
	low, actual := byproductTargetRate(q.lower, q.firstItem), byproductTargetRate(plan, q.firstItem)
	return actual-low > quant.FlowTolerance(actual, low) && retainsByproductOutput(q.lower, plan)
}

// restorePriorityWithinSupply 职责：当已查明的矿量不足时，在低档组合上试着保住排在前面的成品；
// 使用：同一份退件量化有多个实际加工品时；边界：矿量只是上界，报价还须独立经过矿口、物流、供电和施工复核。
func (t byproductTrial) restorePriorityWithinSupply(ctx context.Context, book Result, limits map[int]float64, primary []quant.Target) *byproductPriorityQuote {
	targets := t.plan.ByproductTargets
	gaps := book.ResourceGaps
	if len(gaps) == 0 || len(targets) < 2 || !slices.Equal(t.quant.Targets, primary) || !slices.Equal(t.plan.Targets, book.Plan.Targets) {
		return nil
	}
	for _, gap := range gaps {
		// 缺透镜、燃料等额外工序时，退件所用的原料账可能与本次加工量化不同。
		demand := recipeItemRate(t.plan.RawInputs, gap.ItemID)
		if gap.PendingPlanets != 0 || gap.UnknownPlanets != 0 || !significant(gap.ShortfallPerMinute) ||
			math.Abs(demand-gap.RequiredPerMinute) > quant.FlowTolerance(demand, gap.RequiredPerMinute) {
			return nil
		}
	}
	quoted, err := quant.SolveForIndustry(ctx, t.quant.WithByproductOutputLimits(limits))
	if err != nil {
		return nil
	}
	quote := byproductPriorityQuote{fallback: limits, limits: maps.Clone(limits), lower: quant.Result{ByproductTargets: quoted.ByproductTargets}}
	for _, p := range targets[:len(targets)-1] {
		previous := quote.limits[p.ItemID]
		quote.limits[p.ItemID] = p.RatePerMinute
		next, err := quant.SolveForIndustry(ctx, t.quant.WithByproductOutputLimits(quote.limits))
		if err != nil || !significant(byproductTargetRate(next, p.ItemID)-byproductTargetRate(quoted, p.ItemID)) ||
			!retainsByproductOutput(quoted, next) || slices.ContainsFunc(gaps, func(gap ResourceGap) bool {
			need := recipeItemRate(next.RawInputs, gap.ItemID)
			return need-gap.AvailablePerMinute > quant.FlowTolerance(need, gap.AvailablePerMinute)
		}) {
			quote.limits[p.ItemID] = previous
			continue
		}
		if quote.firstItem == 0 {
			quote.firstItem = p.ItemID
		}
		quoted = next
	}
	if quote.firstItem == 0 {
		return nil
	}
	return &quote
}

// lowerLimits 职责：优先下探已投产的可选工序并用剩余空间试算后续候选；使用：第一次或第二次缩量；
// 边界：快速量化只定产量上限，最后仍须通过物流、供电和原版几何复核。
func (t byproductTrial) lowerLimits(ctx context.Context, ids []int, attempt int) (map[int]float64, map[int]byproductLimitReason) {
	scale := 0.5
	if t.storage != nil {
		incoming := recipeItemRate(t.plan.Leftovers, t.storage.ItemID)
		if incoming > 0 {
			// 缩量后通常还有其他种类余料占仓，不能把空出的全部塔位给一种新增余料。
			scale = min(0.25, max(0.03125, 0.5*t.storageCapacity/incoming))
		}
	}
	if t.sourceItem != 0 {
		base := recipeItemRate(t.primary.RawInputs, t.sourceItem)
		extra := recipeItemRate(t.plan.RawInputs, t.sourceItem) - base
		scale = min(scale, max(0.03125, (t.sourceCapacity-base)/(2*extra)))
		if t.incrementScale > 0 {
			scale = min(scale, t.incrementScale)
		}
	}
	if attempt > 0 {
		scale = min(0.125, scale)
	}
	limits := make(map[int]float64, len(ids))
	active := make(map[int]bool, len(t.plan.ByproductTargets))
	for _, id := range ids {
		limits[id] = 0
	}
	for _, p := range t.plan.ByproductTargets {
		limits[p.ItemID], active[p.ItemID] = p.RatePerMinute*scale, true
	}
	if len(active) == len(limits) {
		return limits, nil
	}
	excluded := make(map[int]byproductLimitReason)
	for _, id := range ids {
		if active[id] || ctx.Err() != nil {
			continue
		}
		active[id] = true
		before, err := quant.SolveForIndustry(ctx, t.quant.WithByproductOutputLimits(limits))
		if err != nil {
			break
		}
		delete(limits, id)
		after, err := quant.SolveForIndustry(ctx, t.quant.WithByproductOutputLimits(limits))
		limits[id] = 0
		if err != nil {
			continue
		}
		rate := byproductTargetRate(after, id)
		if rate <= 0 {
			continue
		}
		if t.storage == nil && t.sourceItem == 0 {
			limits[id] = rate * scale
			continue
		}
		fraction, reason := t.laterFraction(before, after)
		limits[id] = rate * fraction
		if fraction == 0 {
			excluded[id] = reason
		}
	}
	return limits, excluded
}

// byproductLimitReason 职责：记录把后选产品限为零的物料约束；使用：获选档的说明；边界：不推断所有布局都无法做该成品。
type byproductLimitReason struct {
	itemID  int  // 实测受限的物料。
	storage bool // 真为仓位，假为采集接驳。
}

// laterFraction 职责：给后选产品预留当前试排可用的同物料余量；使用：按优先顺序回算；
// 边界：单品实测仓容不作为多品种的合计上限，其余仓位与运输仍由本档实铺确认。
func (t byproductTrial) laterFraction(before, after quant.Result) (float64, byproductLimitReason) {
	fraction := 1.0
	var reason byproductLimitReason
	within := func(before, after []quant.ItemRate, capacity float64, limit byproductLimitReason) {
		base := recipeItemRate(before, limit.itemID)
		if extra := recipeItemRate(after, limit.itemID) - base; extra > 0 {
			if fit := max(0, capacity-base) / extra; fit < fraction {
				fraction, reason = fit, limit
			}
		}
	}
	if t.storage != nil {
		within(before.Leftovers, after.Leftovers, t.storageCapacity, byproductLimitReason{itemID: t.storage.ItemID, storage: true})
	}
	if t.sourceItem != 0 {
		within(before.RawInputs, after.RawInputs, t.sourceCapacity, byproductLimitReason{itemID: t.sourceItem})
	}
	return fraction, reason
}

// byproductTargetRate 职责：读取实际可选交付；使用：限额快速试算；边界：不包括原订单的同种物品。
func byproductTargetRate(plan quant.Result, id int) float64 {
	for _, target := range plan.ByproductTargets {
		if target.ItemID == id {
			return target.RatePerMinute
		}
	}
	return 0
}

// failureReason 职责：把实际退件归纳成缩量原因；使用：进度与获选工包；边界：不将候选退件描述为所有布局的全局上限。
func (t byproductTrial) failureReason(book Result, name func(int) string) string {
	var power *PowerLoadError
	var source *SourcePlacementError
	var fleet *LocalFleetError
	var storage *StorageSiteError
	switch {
	case t.sourceItem != 0:
		return fmt.Sprintf("试排中实接的%s供应缺 %g 件/分钟", name(t.sourceItem), t.sourceGap)
	case errors.As(t.other, &storage):
		if storage.MissingStations > 0 {
			return fmt.Sprintf("%s仓储缺少 %d 座物流塔落点", name(storage.ItemID), storage.MissingStations)
		}
		return name(storage.ItemID) + "仓储未找到可用的物流塔落点"
	case errors.As(t.other, &power):
		return "实际布局未满足供电需求"
	case errors.As(t.other, &source):
		return name(source.ItemID) + "的采集接驳未通过复核"
	case len(book.ResourceGaps) > 0:
		gap := book.ResourceGaps[0]
		return fmt.Sprintf("当前已确认的%s供应仍缺 %g 件/分钟", name(gap.ItemID), gap.ShortfallPerMinute)
	case errors.As(t.other, &fleet):
		return fmt.Sprintf("%s的本地运输需要 %d 个无人机位，此布局可用 %d 个", name(fleet.ItemID), fleet.Required, fleet.Capacity)
	default:
		return "本次规划或施工复核未完成"
	}
}

// retainsByproductOutput 确保充分开发缩减工地后，原已核定的加工产量仍能交付。
func retainsByproductOutput(before, after quant.Result) bool {
	for _, wanted := range before.ByproductTargets {
		if !slices.ContainsFunc(after.ByproductTargets, func(p quant.Target) bool {
			return p.ItemID == wanted.ItemID && wanted.RatePerMinute-p.RatePerMinute <= quant.FlowTolerance(wanted.RatePerMinute, p.RatePerMinute)
		}) {
			return false
		}
	}
	return true
}
