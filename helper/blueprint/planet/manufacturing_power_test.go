package planet

import (
	"errors"
	"math"
	"sync"
	"testing"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

func TestManufacturingPowerFloorUsesMandatoryArms(t *testing.T) {
	plan := industryplan.PlanetPlan{Power: &industryplan.PowerPlan{PowerMW: 100},
		Plan: quant.Result{Dataset: "vanilla", Productions: []quant.Production{{RecipeID: 17, MachineCount: 96, PowerMW: 90}}}}
	var source SourceLoad
	if got := source.shortfall(plan, 3); math.Abs(got-103.824) > 1e-6 {
		t.Fatalf("96 台石墨设备的机器加 192 把三级分拣器最低 %.6f MW", got)
	}
	plan.Power.PowerMW = 104
	if got := source.shortfall(plan, 3); got != 0 {
		t.Fatalf("补足供电后仍被提前排除：%.6f", got)
	}
	plan.Power.PowerMW = 100
	if got := source.shortfall(plan, 1); got != 0 {
		t.Fatalf("低档分拣器被按高档用电排除：%.6f", got)
	}
	plan.Plan.Productions[0].MachineType = 6
	if got := source.shortfall(plan, 3); got != 0 {
		t.Fatalf("堆叠设备被逐层重复计臂：%.6f", got)
	}
	plan.Plan.Productions[0].MachineType = 8
	plan.Plan.Productions[0].RecipeID = 115
	if got := source.shortfall(plan, 3); got != 0 {
		t.Fatalf("分馏塔的原生带口被计为分拣器：%.6f", got)
	}
}

// TestSourceLoadRechecksCurrentContract 使用同一已落位塔，分别改变发船、制造与供电合同，核对缓存命中时的补电量和完整搜索后备。
func TestSourceLoadRechecksCurrentContract(t *testing.T) {
	req := Request{Objects: []Object{stationObject(0, Position{}, 1001, 1, 0, false)}}
	load := measuredSourceLoad(req)
	if math.Abs(load.mw-.06) > 1e-8 {
		t.Fatalf("采集供货塔的实装待机负荷 %.6f MW", load.mw)
	}
	site := industryplan.PlanetPlan{CanRelocate: true, Power: &industryplan.PowerPlan{PowerMW: 104},
		Plan: quant.Result{Dataset: "vanilla", Productions: []quant.Production{{RecipeID: 17, MachineCount: 96, PowerMW: 90}}}}
	if err := load.CheckManufacturingPower(site, 3); err != nil {
		t.Fatal(err)
	}
	site.OutboundVesselMW = 10
	var shortage *industryplan.PowerLoadError
	if err := load.CheckManufacturingPower(site, 3); !errors.As(err, &shortage) || math.Abs(shortage.RequiredMW-113.884) > 1e-6 {
		t.Fatalf("新航线未按本轮合同补电：%v %+v", err, shortage)
	}
	site.Plan.Productions[0].PowerMW -= 4
	site.Power.ExternalGridMW = 6
	if err := load.CheckManufacturingPower(site, 3); err != nil {
		t.Fatalf("分工减载、外电补足后要求重复加电：%v", err)
	}
	site.Power.ExternalGridMW = 0
	site.CanRelocate = false
	if err := load.CheckManufacturingPower(site, 3); err != nil {
		t.Fatalf("完整搜索应保留实放前缀：%v", err)
	}
}

// TestSingleManufacturingPowerNeedsIndependentShortfall 只让不依赖本轮矿路的确定缺额触发补电。
func TestSingleManufacturingPowerNeedsIndependentShortfall(t *testing.T) {
	plant := industryplan.PowerSource{FacilityID: 2211, FuelItemID: 1802, Count: 1, PowerMW: 15, FuelRatePerMinute: 1.5}
	plan := industryplan.PlanetPlan{SinglePlanet: true, Power: &industryplan.PowerPlan{
		PowerMW: 15, Count: 1, FuelRatePerMinute: 1.5, FacilityID: 2211, FuelItemID: 1802, Sources: []industryplan.PowerSource{plant},
	}, Plan: quant.Result{Dataset: "vanilla", Productions: []quant.Production{{PowerMW: 16}}}}
	load := SourceLoad{mw: 5}
	var shortage *industryplan.PowerLoadError
	if err := load.CheckManufacturingPower(plan, 3); !errors.As(err, &shortage) || shortage.AvailableMW != nil ||
		shortage.MeasuredLayout || math.Abs(shortage.RequiredMW-21.132) > 1e-6 {
		t.Fatalf("不依赖矿路已缺电，保留当前采集用电作为补电报价：%v (%+v)", err, shortage)
	}
	plan.Plan.Productions[0].PowerMW = 14.5
	plan.Power.PowerMW = 14 // 仍以原版原型的 15 MW 作上界，不用简化后的报表容量抢先修复。
	if err := load.CheckManufacturingPower(plan, 3); err != nil {
		t.Fatalf("换矿路仍可能满足的整星合同必须保留完整施工：%v", err)
	}
	plan.Plan.Productions[0].PowerMW = 16
	plan.Power.ExternalGridMW = 1
	if err := load.CheckManufacturingPower(plan, 3); err != nil {
		t.Fatalf("外接电网仍走原核验：%v", err)
	}
	plan.Power.ExternalGridMW = 0
	plan.Power.Sources = append(plan.Power.Sources, industryplan.PowerSource{FacilityID: 2203, Count: 5})
	if err := load.CheckManufacturingPower(plan, 3); err != nil {
		t.Fatalf("环境电源与燃料混用仍走原核验：%v", err)
	}
	plan.Power.Sources = []industryplan.PowerSource{{FacilityID: 2203, Count: 5}}
	if err := load.CheckManufacturingPower(plan, 3); err != nil {
		t.Fatalf("纯环境能源应由当前位置的原核验决定：%v", err)
	}
	plan.Power.Sources = nil
	if err := load.CheckManufacturingPower(plan, 3); err != nil {
		t.Fatalf("旧合同仍走原核验：%v", err)
	}
}

// TestMineOnlyPreflightChecksKnownFuelLoad 纯矿星也应在预检发现由已落位负荷和必备燃料设备确定的不足。
func TestMineOnlyPreflightChecksKnownFuelLoad(t *testing.T) {
	site := industryplan.PlanetPlan{CanRelocate: true, Power: &industryplan.PowerPlan{
		FacilityID: 2210, FuelItemID: 1803, Count: 1, FuelRatePerMinute: .6, PowerMW: 72,
	}}
	load := SourceLoad{mw: 72.046}
	var shortage *industryplan.PowerLoadError
	if err := load.CheckManufacturingPower(site, 1); !errors.As(err, &shortage) || math.Abs(shortage.RequiredMW-72.124) > 1e-9 {
		t.Fatalf("纯矿星应先补充已确认的供电缺额：%v", err)
	}
}

// TestManufacturingPowerCountsMandatoryFuelEquipment 职责：对照真实电厂组合与负荷下限；使用：跨星供电回归；边界：允许现场电源和降低设备档位补足合同。
func TestManufacturingPowerCountsMandatoryFuelEquipment(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	prototypes, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	thermal, _ := prototypes.Lookup(2204)
	step, err := geometry.PasteLongitudeStep32(0, geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	prefix := []Object{stationObject(0, Position{}, 1001, 1, 0, false)}
	load := measuredSourceLoad(Request{Objects: prefix})
	plan := industryplan.PlanetPlan{CanRelocate: true, StationCount: 2,
		Power: &industryplan.PowerPlan{FacilityID: 2204, FuelItemID: 1006, Count: 8, PowerMW: 17},
		Plan:  quant.Result{Dataset: "vanilla", Productions: []quant.Production{{PowerMW: 17}}}}
	var shortage *industryplan.PowerLoadError
	if err := load.CheckManufacturingPower(plan, 3); !errors.As(err, &shortage) {
		t.Fatalf("必装燃料分拣器未被提前计入：%v", err)
	}
	// 单台火电使用 60 煤/分，一条一级带至多接六台。
	for _, groups := range [][]int{{6, 2}, {4, 4}, {4, 2, 1, 1}} {
		objects := append([]Object(nil), prefix...)
		for _, count := range groups {
			module, err := fuelBatch(int32(len(objects)), Position{}, float64(step), count, thermal, 1006, 3, 0, false, catalog)
			if err != nil {
				t.Fatal(err)
			}
			objects = append(objects, module...)
		}
		actual := actualElectricalDemand(Request{Objects: objects}, plan, prototypes)
		if shortage.RequiredMW > actual+1e-6 {
			t.Fatalf("功耗下限超出实体实算，分组 %v，下限 %.6f，实算 %.6f", groups, shortage.RequiredMW, actual)
		}
	}
	if err := load.CheckManufacturingPower(plan, 1); err == nil {
		t.Fatal("一级燃料带无法八台共塔，新增第二座塔后仍须补电")
	}
	plan.Power.Sources = []industryplan.PowerSource{{FacilityID: 2204, FuelItemID: 1006, Count: 8}}
	plan.Power.ExternalGridMW = .05
	if err := load.CheckManufacturingPower(plan, 1); err != nil {
		t.Fatalf("实际额定供给和外电足以覆盖两座燃料塔：%v", err)
	}
	plan.Power.ExternalGridMW = 0
	plan.Power.Sources = []industryplan.PowerSource{{FacilityID: 2204, FuelItemID: 1006, Count: 8}, {FacilityID: 2213, Count: 1, PowerMW: 2}}
	plan.Power.PowerMW = 19.28
	if err := load.CheckManufacturingPower(plan, 3); err != nil {
		t.Fatalf("合同的现场地形电源应计入可用供给：%v", err)
	}
	plan.Power = &industryplan.PowerPlan{PowerMW: 17.125, Sources: []industryplan.PowerSource{{FacilityID: 2213, Count: 6}}}
	floor, _ := load.bounds(plan, 3)
	if math.Abs(floor-17.12) > 1e-6 {
		t.Fatalf("已有塔与新增塔合计两座，应计一次各自的待机负荷：%.6f", floor)
	}
	occupied := append(append([]Object(nil), prefix...), stationObject(1, Position{}, 1006, 1, 0, false))
	floor, _ = measuredSourceLoad(Request{Objects: occupied}).bounds(plan, 3)
	if math.Abs(floor-17.12) > 1e-6 {
		t.Fatalf("前序占用变化后不应重复预留已落位的塔：%.6f", floor)
	}
}

// TestPostponedHighLatitudeAfterPowerChange 复现一次低纬试摆、一次欠电完整搜索，再按原星补电后的真实调度次序核对。
func TestPostponedHighLatitudeAfterPowerChange(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	plan := moduleRegionTestPlan(t, ctx, 60)
	plan.Productions = append(plan.Productions, plan.Productions[0])
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: 501, Plan: plan, Power: &industryplan.PowerPlan{PowerMW: .01}}}
	material, err := moduleMaterialPlan(ctx, plan, plan.Productions[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	id, err := independentTemplateIdentity(material, input.Options.Setting, 2)
	if err != nil {
		t.Fatal(err)
	}
	cache := ctx.Value(templateCacheKey{}).(*sync.Map)
	for _, region := range build.DensityLatitudeOptions() {
		if region.Position == "center" && region.Tier <= 4 {
			cache.Store(region.Value+"/"+id, moduleTemplate{err: errors.New("已核验低纬候选没有落点")})
		}
	}
	for _, step := range []struct {
		relocate, powerShortage bool
		supply                  float64
	}{{true, false, .01}, {false, true, .01}, {true, true, .01}, {true, false, 500}} {
		input.Plan.CanRelocate, input.Plan.Power.PowerMW = step.relocate, step.supply
		err := appendManufacturingRows(ctx, &Request{PlanetID: 501}, input, &industryplan.PlanetActual{}, catalog, nil, make([]int, 2))
		var miss *industryplan.FactoryPlacementError
		if !errors.As(err, &miss) || !miss.DeferredRegions || (miss.MinimumPowerMW > 0) != step.powerShortage {
			t.Fatalf("低纬试摆 %t，供电 %.2f，预期因欠电推迟 %t，实际 %+v", step.relocate, step.supply, step.powerShortage, err)
		}
	}
}
