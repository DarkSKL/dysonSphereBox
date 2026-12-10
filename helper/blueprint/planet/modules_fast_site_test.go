package planet

// 文件职责：复核直连模板快速试排的时窗与回退。使用：生成器局部回归；边界：不依赖存档或整单。

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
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
