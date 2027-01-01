package planet

// 文件职责：复核直连模板快速试排的时窗与回退。使用：生成器局部回归；边界：不依赖存档或整单。

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

func TestFastDirectTemplateTimeoutDoesNotBlockFullSearch(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	cache := &sync.Map{}
	calls := 0
	build := func() moduleTemplate {
		calls++
		return moduleTemplate{err: context.DeadlineExceeded}
	}
	const key = "shape"
	quick, cancel := context.WithTimeoutCause(ctx, 25*time.Millisecond, errFastSitePairWindow)
	defer cancel()
	got, _ := buildFastDirectTemplateOnce(quick, cache, key, 2, func() moduleTemplate {
		<-quick.Done()
		return build()
	})
	if !errors.Is(got.err, context.DeadlineExceeded) {
		t.Fatalf("快试应报告时窗耗尽: %v", got.err)
	}
	got, started := buildFastDirectTemplateOnce(ctx, cache, key, 2, build)
	if started || calls != 1 || !errors.Is(got.err, context.DeadlineExceeded) {
		t.Fatalf("同形状快试未复用: started=%v calls=%d error=%v", started, calls, got.err)
	}
	_, started = buildTemplateOnce(ctx, cache, templateBuildKey{key, 2, "direct"}, key, false, func() moduleTemplate {
		return moduleTemplate{}
	})
	if !started {
		t.Fatal("快试耗尽不应阻断完整搜索")
	}
	got, started = buildFastDirectTemplateOnce(ctx, cache, key, 2, build)
	if started || got.err != nil {
		t.Fatalf("快试记忆不应挡住已完成形状: started=%v error=%v", started, got.err)
	}
}

func TestPreferSiblingPairRequiresParallelIdenticalRecipes(t *testing.T) {
	groups := [][]int{{0, 1, 2}, {0, 1}}
	rows := []quant.Production{
		{RecipeID: 1, MachineID: 2315, MachineCount: 32},
		{RecipeID: 104, MachineID: 2304, MachineCount: 32},
		{RecipeID: 104, MachineID: 2304, MachineCount: 32},
	}
	branch := directModules{{1: 480, 2: 480}, {0: 480}, {0: 480}}
	chain := directModules{{1: 480}, {0: 480, 2: 480}, {1: 480}}
	if !preferSiblingPair(branch, groups, rows) || preferSiblingPair(chain, groups, rows) {
		t.Fatal("只应提前验证拥有相同下游工序的并列分叉")
	}
	rows[2].MachineCount = 31
	if preferSiblingPair(branch, groups, rows) {
		t.Fatal("不同配置的支路应保持原组合顺序")
	}
}

func TestFastDirectTemplateDoesNotRememberParentInterruption(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	for _, interruption := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(interruption.Error(), func(t *testing.T) {
			cache := &sync.Map{}
			parent, cancel := context.WithCancelCause(ctx)
			quick, stop := context.WithTimeoutCause(parent, time.Second, errFastSitePairWindow)
			defer stop()
			buildFastDirectTemplateOnce(quick, cache, "shape", 2, func() moduleTemplate {
				cancel(interruption)
				return moduleTemplate{err: interruption}
			})
			_, started := buildFastDirectTemplateOnce(ctx, cache, "shape", 2, func() moduleTemplate {
				return moduleTemplate{}
			})
			if !started {
				t.Fatal("上级中断不应阻断另一处快试")
			}
		})
	}
}

// TestSmallDirectLimitOnlyAppliesToQuickSearch 核对额度跨同星合同保留；使用：标准可迁星试摆；边界：低档、单星、重试与原大工地不继承小工地额度。
func TestSmallDirectLimitOnlyAppliesToQuickSearch(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	input := ProductionRequest{
		Plan:    industryplan.PlanetPlan{PlanetID: 101, CanRelocate: true, DeferFactoryFallback: true, Plan: quant.Result{MachineCount: directModuleMachines}},
		Options: ProductionOptions{subdivision: &moduleSubdivision{}},
	}
	limit := directSiteSearch(ctx, input, pairFirstSitePass(input, 2, false))
	if limit == nil {
		t.Fatal("标准可迁星首轮应记录小工区已失败的陌生形状")
	}
	limit.Store(2)
	input.Plan.Plan.PowerMW++
	if directSiteSearch(ctx, input, pairFirstSitePass(input, 2, false)) != limit {
		t.Fatal("同星新合同没有保留快试额度")
	}
	for _, tc := range []struct {
		name   string
		change func(*ProductionRequest)
	}{
		{"单星", func(p *ProductionRequest) { p.Plan.SinglePlanet = true }},
		{"完整", func(p *ProductionRequest) { p.Plan.CanRelocate = false }},
		{"无完整后备", func(p *ProductionRequest) { p.Plan.DeferFactoryFallback = false }},
		{"中心", func(p *ProductionRequest) { p.Plan.CenterRegionsOnly = true }},
		{"同区模板重试", func(p *ProductionRequest) { p.Plan.RetryFactoryTemplates = true }},
		{"装配重试", func(p *ProductionRequest) { p.Options.subdivision = &moduleSubdivision{retryFastSite: true} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := input
			tc.change(&next)
			if directSiteSearch(ctx, next, pairFirstSitePass(next, 2, false)) != nil {
				t.Fatal("原搜索档不应继承小工地的快试额度")
			}
		})
	}
	if directSiteSearch(ctx, input, pairFirstSitePass(input, 1, false)) != nil {
		t.Fatal("低算力的单槽搜索不应继承小工地的快试额度")
	}
	input.Plan.Plan.MachineCount++
	if large := directSiteSearch(ctx, input, false); large == nil || large == limit || large.Load() != 0 {
		t.Fatal("原大工地的失败额度应独立保留")
	}
}

// TestSmallDirectLimitKeepsVerifiedTemplate 核对连续退件只缓试陌生组合；使用：小工地直连回归；边界：验过的原版直连形状仍能复放。
func TestSmallDirectLimitKeepsVerifiedTemplate(t *testing.T) {
	session := NewTemplateSession()
	ctx := WithTemplateSession(WithTemplateCache(t.Context()), session)
	plan, err := quant.Solve(ctx, quant.Request{Targets: []quant.Target{{ItemID: 1201, RatePerMinute: 30}}})
	if err != nil || len(plan.Productions) != 2 {
		t.Fatalf("需要两步齿轮制造合同：%d 行，%v", len(plan.Productions), err)
	}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	needPower := true
	input := ProductionRequest{
		Plan: industryplan.PlanetPlan{PlanetID: 101, CanRelocate: true, DeferFactoryFallback: true, Plan: plan},
		Options: ProductionOptions{subdivision: &moduleSubdivision{}, firstVerifiedLayout: true,
			Setting: build.Setting{NeedPower: &needPower, BeltLv: 3, InserterLv: 3}},
	}
	limit := directSiteSearch(ctx, input, true)
	limit.Store(2)
	region := build.DensityLatitudeOptions()[0]
	group, templates := []int{0, 1}, &sync.Map{}
	place := func() ([]Object, moduleTemplate, error) {
		return placeDirectModules(ctx, Request{PlanetID: 101}, input, group, 2, region, obstacleIndex{}, catalog, templates, map[string]*moduleSiteCursor{}, limit, false)
	}
	if objects, _, err := place(); err != nil || len(objects) != 0 || !input.Options.subdivision.usedFastSite || TemplateCacheMetrics(ctx).Starts != 0 {
		t.Fatalf("应暂缓未见过的形状，并为整星失败留下原直连后备：%v", err)
	}
	material, key, err := directTemplateInput(ctx, input, group, 2, region)
	if err != nil {
		t.Fatal(err)
	}
	shape := generateDirectTemplate(ctx, input, material, 2, region)
	if shape.err != nil || !shape.hasDirectRoutes(material.FlowGraph) {
		t.Fatalf("原路径未能造出可验证的直接带路：%v", shape.err)
	}
	session.store(templateBuildKey{key, 2, "direct"}, shape)
	input.Options.subdivision.usedFastSite = false
	if objects, _, err := place(); err != nil || len(objects) == 0 || input.Options.subdivision.usedFastSite || limit.Load() != 0 || TemplateCacheMetrics(ctx).Starts != 0 {
		t.Fatalf("不应跳过同合同已核验的选档模板：%v", err)
	}
}

// TestSingleVerifiedDirectRetriesOriginal 职责：回归合规直连实摆后发生的合同缺口；使用：完整单星生成；边界：回到原模板与端口，失败快图不发布。
func TestSingleVerifiedDirectRetriesOriginal(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	plan, err := quant.Solve(ctx, quant.Request{Targets: []quant.Target{{ItemID: 1201, RatePerMinute: 30}}})
	if err != nil || len(plan.Productions) != 2 || len(plan.RawInputs) != 1 {
		t.Fatalf("需要两行齿轮合同和一项外供：%+v，%v", plan.Productions, err)
	}
	needPower := true
	input := ProductionRequest{
		Plan: industryplan.PlanetPlan{PlanetID: 101, SinglePlanet: true, Plan: plan, Ports: []industryplan.Port{
			{ItemID: plan.RawInputs[0].ItemID, Kind: "external", RatePerMinute: plan.RawInputs[0].RatePerMinute},
			{ItemID: 1201, Kind: "delivery", RatePerMinute: 30},
		}},
		Options: ProductionOptions{Setting: build.Setting{NeedPower: &needPower, BeltLv: 3, InserterLv: 3}},
		Resources: saveanalysis.PlanetResourceDetail{SHA256: "snapshot", Terrain: dryTerrain(),
			Planet: saveanalysis.PlanetResourceSummary{PlanetID: 101}},
	}
	quick := input
	quick.Options.firstVerifiedLayout = true
	group, region := []int{0, 1}, build.DensityLatitudeOptions()[0]
	material, quickKey, err := directTemplateInput(ctx, quick, group, 2, region)
	if err != nil {
		t.Fatal(err)
	}
	_, originalKey, err := directTemplateInput(ctx, input, group, 2, region)
	if err != nil || originalKey == quickKey {
		t.Fatalf("原模板和首个通过模板必须分键：%v", err)
	}
	shape := generateDirectTemplate(ctx, quick, material, 2, region)
	if shape.err != nil || !shape.hasDirectRoutes(material.FlowGraph) {
		t.Fatalf("快试须使用真实通过内部直连核验的模板：%v", shape.err)
	}
	// 保留原设备和直连带，制造落位仍能通过，只让快图的一项对外额度无法兑付。
	logistics := *shape.generated.LogisticsSummary
	logistics.ExternalPorts = slices.Clone(logistics.ExternalPorts)
	for i := range logistics.ExternalPorts {
		if logistics.ExternalPorts[i].ItemID == plan.RawInputs[0].ItemID {
			logistics.ExternalPorts[i].RatePerMinute = 0
		}
	}
	shape.generated.LogisticsSummary = &logistics
	cache := ctx.Value(templateCacheKey{}).(*sync.Map)
	cache.Store(quickKey, shape)
	quick = input
	quick.Options.subdivision = &moduleSubdivision{}
	_, err = generate(ctx, quick, nil, nil)
	var port *Error
	if !quick.Options.subdivision.usedFastSite || !errors.As(err, &port) || port.Code != "PLANET_PORT" || port.Item != plan.RawInputs[0].ItemID {
		t.Fatalf("快图应先实际落位，然后缺少外供带口：%v", err)
	}
	jobs := ctx.Value(templateJobsKey{}).(*templateJobs)
	if jobs.placements.pending != 0 || jobs.placements.bytes != 0 {
		t.Fatal("未通过整星物流的快图占用了已验工区缓存")
	}

	got, err := Generate(ctx, input)
	if err != nil {
		t.Fatalf("物流失败后应恢复原工区：%v", err)
	}
	if _, ok := cache.Load(originalKey); !ok || jobs.placements.pending != 0 {
		t.Fatal("整星后备没有重新查原模板，或暂存未释放")
	}
	input.Plan.RetryFactoryTemplates = true
	want, err := Generate(WithTemplateCache(t.Context()), input)
	if err != nil {
		t.Fatal(err)
	}
	actual, e1 := blueprint.Decode(got.Blueprint, true)
	baseline, e2 := blueprint.Decode(want.Blueprint, true)
	if e1 != nil || e2 != nil || !reflect.DeepEqual(actual.Buildings, baseline.Buildings) ||
		!reflect.DeepEqual(got.Actual.Ports, want.Actual.Ports) || !slices.ContainsFunc(got.Actual.Warnings, func(warning string) bool {
		return strings.Contains(warning, "1 组制造工序用传送带直接衔接")
	}) {
		t.Fatalf("后备的实际建筑、工区或物流与原搜索不同：%v，%v", e1, e2)
	}

	// 两图都不满足合同时，应回报原图的缺口，不把快图自己的外供额度当成整个合同的缺口。
	input.Plan.RetryFactoryTemplates = false
	input.Plan.Ports = append(input.Plan.Ports, industryplan.Port{ItemID: 1006, Kind: "external", RatePerMinute: 1})
	ctx = WithTemplateCache(t.Context())
	ctx.Value(templateCacheKey{}).(*sync.Map).Store(quickKey, shape)
	_, err = Generate(ctx, input)
	if !errors.As(err, &port) || port.Code != "PLANET_PORT" || port.Item != 1006 {
		t.Fatalf("两方案都未通过时只应保留原版实测反馈：%v", err)
	}
}

// TestSingleVerifiedPassPreservesOriginalLimits 职责：核验原档与快试入口；使用：低算力、预算和整星重试回归；边界：不启动实际候选。
func TestSingleVerifiedPassPreservesOriginalLimits(t *testing.T) {
	trial := &moduleSubdivision{}
	input := ProductionRequest{Plan: industryplan.PlanetPlan{SinglePlanet: true}, Options: ProductionOptions{subdivision: trial}}
	if !singleVerifiedSitePass(input, 2, false) || singleVerifiedSitePass(input, 1, false) || singleVerifiedSitePass(input, 2, true) {
		t.Fatal("单星快试只适用于未限额的标准首次搜索")
	}
	req := Request{PlanetID: 101}
	input.Resources.SHA256 = "snapshot"
	direct := directModules{{1: 1}, {0: 1}}
	quick := manufacturingPlacementInput(t.Context(), &req, input, direct, 2, 2, 2, false)
	trial.retryFastSite = true
	original := manufacturingPlacementInput(t.Context(), &req, input, direct, 2, 2, 2, false)
	if singleVerifiedSitePass(input, 2, false) || quick == original {
		t.Fatal("完整重试仍在快档，或能读取快档整星装配")
	}
}

// TestSingleVerifiedIndependentKeepsEquator 核验赤道和中纬的限时形状与本纬区原始形状分别缓存、分别实摆。
func TestSingleVerifiedIndependentKeepsEquator(t *testing.T) {
	t.Run("赤道首验", func(t *testing.T) {
		verifyIndependentTrialFallback(t, build.DensityLatitudeOptions()[0].Value, "single-verified/")
	})
	t.Run("中纬选优", func(t *testing.T) {
		verifyIndependentTrialFallback(t, "ring2-south-center", "single-settled/")
	})
}

// verifyIndependentTrialFallback 在同一纬带核对两条制造行，前一条模拟快试退件，后一条照常实摆。
func verifyIndependentTrialFallback(t *testing.T, zone, trialPrefix string) {
	t.Helper()
	ctx := WithTemplateCache(search.WithControl(t.Context(), search.New(time.Hour, nil)))
	plan, err := quant.Solve(ctx, quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 60}, {ItemID: 1102, RatePerMinute: 60}}})
	if err != nil || len(plan.Productions) != 2 {
		t.Fatalf("需要两条独立制造工序：%v", err)
	}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	needPower := true
	trial := &moduleSubdivision{}
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: 101, SinglePlanet: true, Plan: plan, BlockIDs: []string{"iron", "copper"}},
		Options: ProductionOptions{subdivision: trial, Setting: build.Setting{NeedPower: &needPower, BeltLv: 3, InserterLv: 3}}}
	hints := ctx.Value(moduleRegionHintsKey{}).(*sync.Map)
	var keys [2]string
	for i, row := range plan.Productions {
		material, err := moduleMaterialPlan(ctx, plan, row, i)
		if err != nil {
			t.Fatal(err)
		}
		identity, err := independentTemplateIdentity(material, input.Options.Setting, 2)
		if err != nil {
			t.Fatal(err)
		}
		keys[i] = zone + "/" + identity
		hints.Store(moduleRegionHintKey{planetID: input.Plan.PlanetID, blockID: input.Plan.BlockIDs[i], template: identity}, zone)
	}
	cache := ctx.Value(templateCacheKey{}).(*sync.Map)
	cache.Store(trialPrefix+keys[0], moduleTemplate{err: context.DeadlineExceeded})
	req := Request{PlanetID: 101}
	if err := appendManufacturing(ctx, &req, input, &industryplan.PlanetActual{}, catalog); err != nil {
		t.Fatal(err)
	}
	regular, found := cache.Load(keys[0])
	if !found || regular.(moduleTemplate).err != nil {
		t.Fatalf("快试退件后未在 %s 重新生成该行的常规模板", zone)
	}
	quick, saved := cache.Load(trialPrefix + keys[1])
	if _, found := cache.Load(keys[1]); found || !saved || quick.(moduleTemplate).err != nil || !trial.usedFastSite {
		t.Fatal("第二条独立工序应实摆快图，不应额外比较原候选")
	}
	result, err := Build(ctx, req)
	if err != nil || result.ItemCounts[2302] != plan.MachineCount {
		t.Fatalf("独立块快慢混合实摆丢失整数设备：%v，设备 %v", err, result.ItemCounts)
	}
}
