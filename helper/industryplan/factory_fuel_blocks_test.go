package industryplan

// 文件职责：验证额定燃料分块试排的适用条件与回退；使用：小范围 Go 回归；边界：不启动施工任务。

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestRatedFuelFactoryBlockScope 核对原比例分块继续处理没有真实多星内制供电条件的请求。
func TestRatedFuelFactoryBlockScope(t *testing.T) {
	req := Request{
		Profile: "low", Preference: "construction", Mining: MiningSettings{MaximizeOutput: true},
		EnablePower: true, EnableFuel: true, Energy: EnergySettings{Default: EnergyChoice{Mode: "auto"}},
	}
	world := World{CheckSourceSites: func(context.Context, PlanetPlan) error { return nil }}
	validate := func(context.Context, PlanetPlan) (PlanetActual, error) { return PlanetActual{}, nil }
	ctx := withBatchSourceSurvey(t.Context(), req, 16384)
	if !canTryRatedFuelFactoryBlocks(ctx, req, world, validate) {
		t.Fatal("实物核验的大单低算力建设被跳过")
	}
	if canTryRatedFuelFactoryBlocks(ctx, req, world, nil) || canTryRatedFuelFactoryBlocks(ctx, req, World{}, validate) ||
		canTryRatedFuelFactoryBlocks(t.Context(), req, world, validate) {
		t.Fatal("报价、无矿源预检或小单误用额定候选")
	}
	for name, change := range map[string]func(*Request){
		"普通算力":  func(req *Request) { req.Profile = "standard" },
		"充分开发":  func(req *Request) { req.retainDevelopmentSeed = true },
		"外部电网":  func(req *Request) { req.Energy.Default.Mode = "grid" },
		"外供燃料":  func(req *Request) { req.EnableFuel = false },
		"副产物加工": func(req *Request) { req.byproductTrial = &byproductTrial{} },
	} {
		t.Run(name, func(t *testing.T) {
			q := req
			change(&q)
			if canTryRatedFuelFactoryBlocks(ctx, q, world, validate) {
				t.Fatal("此请求应沿用原分块")
			}
		})
	}
}

// TestRatedFuelFactoryMultiPlanetWiring 用两星实际量化和模拟施工回执核对首轮额定、闭环燃料及比例后备接线。
func TestRatedFuelFactoryMultiPlanetWiring(t *testing.T) {
	const item, fuel = 1101, 1109
	req := Request{
		Quant:           quant.Request{Targets: []quant.Target{{ItemID: item, RatePerMinute: 2345}}},
		TargetPlanetIDs: []int64{102},
		Profile:         "low", Preference: "construction", Mining: MiningSettings{MaximizeOutput: true},
		EnablePower: true, EnableFuel: true,
		Energy: EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2204, FuelItemID: fuel}},
	}
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true,
			Resources: []Resource{{ItemID: 1001, Kind: "solid", Count: 1000}, {ItemID: 1006, Kind: "solid", Count: 1000}}},
		{ID: 102, StarID: 1, Position: [3]float64{1e5, 0, 0}, Buildable: true, ResourcesKnown: true},
	}, CheckSourceSites: func(context.Context, PlanetPlan) error { return nil }}
	for _, reject := range []bool{false, true} {
		name := "额定成功"
		if reject {
			name = "返回比例后备"
		}
		t.Run(name, func(t *testing.T) {
			// 复用已有批预检上下文，让小型合成世界也能覆盖真实大单接线。
			ctx := withBatchSourceSurvey(t.Context(), req, 16384)
			var triedRated, triedOriginal, backedOff bool
			result, err := Plan(ctx, req, world, func(_ context.Context, s PlanetPlan) (PlanetActual, error) {
				for _, row := range s.Plan.Productions {
					if row.MainItemID == item && row.MachineCount == 32 {
						if row.Capacity != nil && row.Capacity.Utilization == 1 {
							triedRated = true
							if reject {
								return PlanetActual{}, errors.New("模拟原验收器拒绝额定制造块")
							}
						} else {
							triedOriginal = true
						}
					}
				}
				return PlanetActual{Ports: s.Ports, Power: s.Power}, nil
			}, func(p Progress) {
				if p.Trace != nil && p.Trace.Kind == "factory-rated-fuel-fallback" {
					backedOff = true
				}
			})
			if err != nil || !result.Verified || !hasManufacturedPowerFuel(result) || len(result.Planets) != 2 ||
				!slices.Equal(result.AchievedTargets, req.Quant.Targets) || !triedRated || triedOriginal != reject || backedOff != reject {
				t.Fatalf("厂块试排不符：%v status=%s warnings=%v verified=%v rated=%v original=%v fallback=%v", err, result.Status, result.Warnings, result.Verified, triedRated, triedOriginal, backedOff)
			}
		})
	}
}

// TestRatedFuelFactoryBlockFallback 核对只有真实核验的多星内制燃料候选可以替换原比例分块，并保留取消语义。
func TestRatedFuelFactoryBlockFallback(t *testing.T) {
	fuel := quant.ItemRate{ItemID: 1803, RatePerMinute: .6}
	qualified := func() Result {
		return Result{Verified: true, Status: "ready", EnergyNeeds: []quant.ItemRate{fuel},
			Plan: quant.Result{Productions: []quant.Production{{Outputs: []quant.ItemRate{fuel}}}},
			Planets: []PlanetPlan{{PlanetID: 101, Power: &PowerPlan{
				Sources: []PowerSource{{FuelItemID: fuel.ItemID, FuelRatePerMinute: fuel.RatePerMinute}},
			}}, {PlanetID: 201}}}
	}
	failure := errors.New("额定候选未完成")
	for _, c := range []struct {
		name     string
		edit     func(*Result)
		started  bool
		trialErr error
		cancel   bool
		fallback bool
	}{
		{name: "已实装", started: true},
		{name: "未切换", trialErr: failure},
		{name: "未实装", started: true, edit: func(r *Result) { r.Verified = false }, fallback: true},
		{name: "额定试排失败", started: true, trialErr: failure, fallback: true},
		{name: "改成单星", started: true, edit: func(r *Result) { r.Planets = r.Planets[:1] }, fallback: true},
		{name: "直接采矿", started: true, edit: func(r *Result) { r.Plan.Productions[0].Outputs = nil }, fallback: true},
		{name: "仅光子透镜", started: true, edit: func(r *Result) { r.Planets[0].Power.Sources = nil }, fallback: true},
		{name: "声明外供", started: true, edit: func(r *Result) { r.Plan.ExternalInputItemIDs = []int{fuel.ItemID} }, fallback: true},
		{name: "父任务取消", started: true, cancel: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			calls, backoffs := 0, 0
			out, err := withRatedFuelFactoryFallback(ctx, func(p Progress) {
				if p.Trace.Kind == "factory-rated-fuel-fallback" {
					backoffs++
				}
			}, func(attempted *bool) (Result, error) {
				calls++
				if attempted == nil {
					return Result{Verified: true, Status: "conditional"}, nil
				}
				*attempted = c.started
				book := qualified()
				if c.edit != nil {
					c.edit(&book)
				}
				if c.cancel {
					stop()
				}
				return book, c.trialErr
			})
			switch {
			case c.cancel:
				if calls != 1 || backoffs != 0 || err != context.Canceled || out.Verified {
					t.Fatal("取消时不可返回候选或继续测试比例分块")
				}
			case c.fallback:
				if calls != 2 || backoffs != 1 || err != nil || !out.Verified || out.Status != "conditional" {
					t.Fatal("没有无条件恢复原比例后备")
				}
			default:
				if calls != 1 || backoffs != 0 || err != c.trialErr || out.Status != "ready" {
					t.Fatal("成功或未启用的候选不应重跑")
				}
			}
		})
	}
}
