package industryplan

// 文件职责：通过可控施工回执检查可选加工及缩量；使用：产业规划回归；边界：不把模拟落位当作原版施工验收。

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// TestByproductRetuneChecksLocalContract 核对邻系仓位退件只消耗一次同档后备，并重新取证其缺口。
func TestByproductRetuneChecksLocalContract(t *testing.T) {
	const center = 101
	local := &evaluated{policy: assignment{center: center}}
	book := quant.Result{ByproductTargets: []quant.Target{{ItemID: 1803, RatePerMinute: 20}}}
	trial := byproductTrial{last: true, plan: book, primary: &quant.Result{}, storage: &StorageSiteError{MissingStations: 10}}
	tried := map[string]bool{}
	if trial.retrySameRate(nil, center, tried) || trial.retrySameRate(local, 202, tried) || trial.storage == nil {
		t.Fatal("无同中心后备时应保留原缺口")
	}
	if !trial.retrySameRate(local, center, tried) || trial.storage != nil || !trial.last ||
		trial.primary == nil || !slices.Equal(trial.plan.ByproductTargets, book.ByproductTargets) {
		t.Fatal("同档候选应保留加工合同，重新实测仓位")
	}
	if trial.retrySameRate(local, center, tried) {
		t.Fatal("不应重复核验同一候选")
	}
}

// TestByproductSingleFuelQuoteKeepsProcessingRate 同星仓位被新增机组占用时，先恢复该星同档加工的原机组报价。
func TestByproductSingleFuelQuoteKeepsProcessingRate(t *testing.T) {
	const hydrogen, graphite = 1120, 1109
	data, err := quant.LoadVanillaDataset("")
	if err != nil {
		t.Fatal(err)
	}
	cracking := slices.Index(data.Choices["高能石墨"], data.RecipeByID[58]) + 1
	off := false
	req := Request{Quant: quant.Request{Targets: []quant.Target{{ItemID: hydrogen, RatePerMinute: 300}},
		Scheme: quant.Scheme{ItemRecipeChoices: map[string]int{"高能石墨": cracking}}},
		EnableMining: &off, EnablePower: true, EnableFuel: true, ConstructionDroneCargo: 25, ConstructionBeltLevel: 3, ConstructionInserterLevel: 3,
		Energy:          EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2204, FuelItemID: 1006}},
		StoragePlanetID: 101, StorageMinutes: 6000, AllowByproductSupplement: true, ByproductProductIDs: []int{graphite}}
	world := World{Planets: []Planet{{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true}}}
	var generators []int
	result, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		for _, p := range site.Ports {
			if p.Kind == "storage" && p.ItemID == hydrogen {
				generators = append(generators, site.Power.Count)
				if len(generators) == 1 {
					return PlanetActual{}, &StorageSiteError{ItemID: hydrogen, MissingStations: 100, Err: errors.New("该报价的电厂占用了仓储用地")}
				}
			}
		}
		return PlanetActual{Ports: site.Ports, Power: site.Power}, nil
	}, nil)
	if err != nil || !result.Verified || len(generators) != 2 || generators[0] <= generators[1] ||
		!slices.Equal(result.AchievedTargets, req.Quant.Targets) || !slices.Equal(result.ByproductProducts, []quant.Target{{ItemID: graphite, RatePerMinute: 600}}) {
		t.Fatalf("工地报价 %v，主单 %v，加工 %v，说明 %v，错误 %v", generators, result.AchievedTargets, result.ByproductProducts, result.Warnings, err)
	}
}

// TestByproductDeliveryAndStorage 核对交付、加工和仓储使用同一份物料余额。
func TestByproductDeliveryAndStorage(t *testing.T) {
	const oil, hydrogen, fuelRod = 1114, 1120, 1801
	off := false
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{10000}},
	}}
	for _, tc := range []struct {
		name          string
		products      []int
		supplement    bool
		rejectOver    float64
		wantRods      float64
		wantFailRates []string
		wantNote      string
	}{
		{name: "关闭"},
		{name: "只有氢余料", products: []int{fuelRod}, wantNote: "副产物加工未能额外交付液氢燃料棒。"},
		{name: "补齐钛块", products: []int{fuelRod}, supplement: true, wantRods: 6},
		{name: "施工失败后按可核验量交付", products: []int{fuelRod}, supplement: true, rejectOver: 4, wantRods: 3, wantFailRates: []string{"6"}, wantNote: "副产物加工已按较低产量通过复核。"},
		{name: "保留两次缩量的证据", products: []int{fuelRod}, supplement: true, rejectOver: 1, wantRods: 0.375, wantFailRates: []string{"6", "3"}},
		{name: "加工工地不可建仍交付原单", products: []int{fuelRod}, supplement: true, rejectOver: 0.001, wantFailRates: []string{"6", "3", "0.375"}, wantNote: "副产物加工各档均未通过复核，本次按主订单交付。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := Request{Quant: quant.Request{Targets: []quant.Target{{ItemID: oil, RatePerMinute: 60}}},
				EnableMining: &off, TargetPlanetIDs: []int64{102}, ByproductProductIDs: tc.products, AllowByproductSupplement: tc.supplement}
			result, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
				for _, p := range site.Ports {
					if tc.rejectOver > 0 && p.Kind == "delivery" && p.ItemID == fuelRod && p.RatePerMinute > tc.rejectOver {
						return PlanetActual{}, errors.New("测试工地容不下燃料棒生产线")
					}
				}
				return PlanetActual{Ports: site.Ports}, nil
			}, nil)
			if err != nil || !result.Verified {
				t.Fatalf("主订单未通过核验：%s %v %v", result.Status, result.Warnings, err)
			}
			var oilDelivered, rodsDelivered, storedHydrogen float64
			for _, site := range result.Planets {
				for _, port := range site.Ports {
					switch {
					case port.Kind == "delivery" && port.ItemID == oil && site.PlanetID == 102:
						oilDelivered += port.RatePerMinute
					case port.Kind == "delivery" && port.ItemID == fuelRod && site.PlanetID == result.CenterPlanetID:
						rodsDelivered += port.RatePerMinute
					case port.Kind == "storage" && port.ItemID == hydrogen:
						storedHydrogen += port.RatePerMinute
					}
				}
			}
			if oilDelivered != 60 || rodsDelivered != tc.wantRods || storedHydrogen != 30-5*tc.wantRods {
				t.Fatalf("精炼油交付 %g，燃料棒交付 %g，余氢入库 %g", oilDelivered, rodsDelivered, storedHydrogen)
			}
			var report []quant.Target
			if tc.wantRods > 0 {
				report = []quant.Target{{ItemID: fuelRod, RatePerMinute: tc.wantRods}}
			}
			if !slices.Equal(result.ByproductProducts, report) || !slices.Equal(result.AchievedTargets, req.Quant.Targets) {
				t.Fatalf("加工交付 %+v，主订单交付 %+v", result.ByproductProducts, result.AchievedTargets)
			}
			if tc.wantNote != "" && !slices.Contains(result.Warnings, tc.wantNote) {
				t.Fatalf("加工结果缺少对应说明 %q，实际为 %v", tc.wantNote, result.Warnings)
			}
			failedStages := slices.DeleteFunc(slices.Clone(result.Warnings), func(note string) bool {
				return !strings.HasPrefix(note, "副产物加工第 ")
			})
			if len(failedStages) != len(tc.wantFailRates) {
				t.Fatalf("施工退件的数量应完整保留：%v", failedStages)
			}
			for i, rate := range tc.wantFailRates {
				if stage := fmt.Sprintf("第 %d 档（液氢燃料棒 %s 件/分钟）", i+1, rate); !strings.Contains(failedStages[i], stage) {
					t.Fatalf("第 %d 档的实际加工量丢失，预期 %s，说明 %v", i+1, stage, failedStages)
				}
			}
		})
	}
}

// TestByproductLastTrialPreservesAutomaticWarehouseSearch 职责：确保最低档在自动仓退件后仍可找另一颗仓星；
// 使用：同单星仓的明确指定对照；边界：不拆仓、不换明确指定的仓星。
func TestByproductLastTrialPreservesAutomaticWarehouseSearch(t *testing.T) {
	const hydrogen, graphite = 1120, 1109
	dataset, err := quant.LoadVanillaDataset("")
	if err != nil {
		t.Fatal(err)
	}
	cracking := slices.Index(dataset.Choices["高能石墨"], dataset.RecipeByID[58]) + 1
	off := false
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{10000}},
	}}
	for _, fixed := range []int64{0, 101} {
		t.Run(fmt.Sprint(fixed), func(t *testing.T) {
			req := Request{
				Quant: quant.Request{
					Targets: []quant.Target{{ItemID: hydrogen, RatePerMinute: 300}},
					Scheme:  quant.Scheme{ItemRecipeChoices: map[string]int{"高能石墨": cracking}},
				},
				EnableMining: &off, StoragePlanetID: fixed, StorageMinutes: 600,
				AllowByproductSupplement: true, ByproductProductIDs: []int{graphite},
			}
			// 满额及第一次缩量因制造失败被拒，最低档在第一颗仓星缺两塔、在第二颗星有足够塔位。
			var firstWarehouse int64
			result, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
				var storage Port
				for _, port := range site.Ports {
					if port.Kind == "storage" && port.ItemID == hydrogen {
						storage = port
					}
				}
				if storage.RatePerMinute > 40 {
					return PlanetActual{}, errors.New("工区放不下这档加工")
				}
				if storage.RatePerMinute > 0 {
					if firstWarehouse == 0 {
						firstWarehouse = site.PlanetID
					}
					if site.PlanetID == firstWarehouse {
						return PlanetActual{}, &StorageSiteError{ItemID: hydrogen, MissingStations: 2, Err: errors.New("此星缺二塔")}
					}
				}
				return PlanetActual{Ports: site.Ports}, nil
			}, nil)
			if err != nil || firstWarehouse == 0 || !result.Verified || !slices.Equal(result.AchievedTargets, req.Quant.Targets) {
				t.Fatalf("未到最低档实摆或主订单未通过：%v，%+v，%v", firstWarehouse, result.Warnings, err)
			}
			if fixed == 0 {
				want := []quant.Target{{ItemID: graphite, RatePerMinute: 37.5}}
				if result.StoragePlanetID == firstWarehouse || !slices.Equal(result.ByproductProducts, want) {
					t.Fatalf("应在不拆仓的前提下换一颗仓星保留加工，首仓 %d、获选仓 %d、候选 %v", firstWarehouse, result.StoragePlanetID, result.ByproductProducts)
				}
			} else if result.StoragePlanetID != fixed || len(result.ByproductProducts) != 0 {
				t.Fatalf("明确指定的仓不能换星：仓星 %d，交付 %v", result.StoragePlanetID, result.ByproductProducts)
			}
		})
	}
}

// TestByproductLaterLimitsFollowMeasuredMaterial 职责：核对首选缩量后的仓容判定与后选清零原因；
// 使用：保留反物质五万余件/分钟时的试算；边界：独立物品不得被单品容量否决。
func TestByproductLaterLimitsFollowMeasuredMaterial(t *testing.T) {
	const hydrogen, antimatter, coal, capsule = 1120, 1122, 1006, 1608
	before := quant.Result{Leftovers: []quant.ItemRate{{ItemID: hydrogen, RatePerMinute: 20}, {ItemID: antimatter, RatePerMinute: 50000}},
		RawInputs: []quant.ItemRate{{ItemID: coal, RatePerMinute: 500}}}
	after := quant.Result{Leftovers: []quant.ItemRate{{ItemID: hydrogen, RatePerMinute: 30}, {ItemID: antimatter, RatePerMinute: 50000}}}
	trial := byproductTrial{storage: &StorageSiteError{ItemID: hydrogen}, storageCapacity: 25}
	if fraction, reason := trial.laterFraction(before, after); fraction != .5 || reason.itemID != hydrogen || !reason.storage {
		t.Fatalf("只能用氢仓的 5 件/分钟余量限制新增的 10 氢，不得把反物质合计进氢仓：%g，%+v", fraction, reason)
	}
	after.Leftovers = []quant.ItemRate{{ItemID: hydrogen, RatePerMinute: 20}, {ItemID: antimatter, RatePerMinute: 50100}}
	if fraction, _ := trial.laterFraction(before, after); fraction != 1 {
		t.Fatalf("另一个物品新增入仓应交最终施工检验：%g", fraction)
	}

	const storageCause, sourceCause = "氢仓缺少塔位", "煤矿的采集接驳缺口"
	names := func(id int) string {
		return map[int]string{hydrogen: "氢", coal: "煤矿", capsule: "反物质胶囊"}[id]
	}
	check := func(source, sought string, fraction float64, reason byproductLimitReason) {
		t.Helper()
		if fraction != 0 {
			t.Fatalf("%s不足应在本档把新增加工限为零，得到 %g", source, fraction)
		}
		book := summarizeByproductProducts(Result{Plan: before}, []int{capsule}, map[int]byproductLimitReason{capsule: reason}, names)
		if len(book.Warnings) != 1 || !strings.Contains(book.Warnings[0], "反物质胶囊") ||
			!strings.Contains(book.Warnings[0], sought) || !strings.Contains(book.Warnings[0], "限制为 0") {
			t.Fatalf("%s清零不应归为没有余料，说明 %v", source, book.Warnings)
		}
	}
	trial.storageCapacity = 20
	after.Leftovers[0].RatePerMinute = 30
	fraction, reason := trial.laterFraction(before, after)
	check("仓位", storageCause, fraction, reason)
	trial = byproductTrial{sourceItem: coal, sourceCapacity: 500}
	after.RawInputs = []quant.ItemRate{{ItemID: coal, RatePerMinute: 525}}
	fraction, reason = trial.laterFraction(before, after)
	check("矿口", sourceCause, fraction, reason)
}

// TestByproductPriorityUnderConfirmedOreCap 核对矿量缺口只能约束用到该矿的优先加工品，低档仍按原顺序保留。
func TestByproductPriorityUnderConfirmedOreCap(t *testing.T) {
	const hydrogen, oil, sulfur, plastic, coal, water, iron = 1120, 1114, 1116, 1115, 1006, 1000, 1001
	req := quant.Request{Targets: []quant.Target{{ItemID: hydrogen, RatePerMinute: 30}, {ItemID: oil, RatePerMinute: 15}, {ItemID: iron, RatePerMinute: 60}},
		Settings: quant.Settings{MineralizeList: map[string]bool{"精炼油": true}}}
	old := map[int]float64{sulfur: 8, plastic: 8}
	low := map[int]float64{sulfur: 1, plastic: 1}
	for _, ids := range [][]int{{sulfur, plastic}, {plastic, sulfur}} {
		q := req.WithByproductProducts(ids, false)
		p, err := quant.Solve(t.Context(), q.WithByproductOutputLimits(old))
		if err != nil || len(p.ByproductTargets) != 2 || recipeItemRate(p.RawInputs, coal) != 16 {
			t.Fatalf("双选原报价应同时交付并消耗 16 煤/分：%v，%v", p.ByproductTargets, err)
		}
		trial := byproductTrial{quant: q, plan: p}
		gap := ResourceGap{ItemID: coal, RequiredPerMinute: 16, AvailablePerMinute: 6, ShortfallPerMinute: 10}
		quote := func(gaps ...ResourceGap) *byproductPriorityQuote {
			return trial.restorePriorityWithinSupply(t.Context(), Result{Plan: p, ResourceGaps: gaps}, low, req.Targets)
		}
		got := quote(gap)
		if ids[0] == plastic {
			if got != nil {
				t.Fatalf("直接缺煤的首选塑料不应恢复到 8：%v", got)
			}
			continue
		}
		if got == nil || !maps.Equal(got.limits, map[int]float64{sulfur: 8, plastic: 1}) || !maps.Equal(got.fallback, map[int]float64{sulfur: 1, plastic: 1}) {
			t.Fatalf("硫酸可保 8，塑料保 1，原低档必须仍可试：%v / %v", got, low)
		}
		actual := quant.Result{ByproductTargets: []quant.Target{{ItemID: sulfur, RatePerMinute: 4}, {ItemID: plastic, RatePerMinute: 1}}}
		if !got.improves(actual) || got.improves(got.lower) {
			t.Fatal("结算后的净交付须比原低档实际多出优先成品")
		}
		actual.ByproductTargets[1].RatePerMinute = 0.5
		if got.improves(actual) {
			t.Fatal("燃料或透镜挤掉低档已报出的后选成品时，应继续原低档")
		}
		waterNeed := recipeItemRate(p.RawInputs, water)
		waterGap := ResourceGap{ItemID: water, RequiredPerMinute: waterNeed, AvailablePerMinute: waterNeed / 2, ShortfallPerMinute: waterNeed / 2}
		if waterNeed <= 0 || quote(gap, waterGap) != nil {
			t.Fatal("另一个已确认的缺水上限应阻止恢复硫酸")
		}
		ironGap := ResourceGap{ItemID: iron, RequiredPerMinute: 60, AvailablePerMinute: 50, ShortfallPerMinute: 10}
		if recipeItemRate(p.RawInputs, iron) != 60 || quote(ironGap) != nil {
			t.Fatal("主单本身的铁矿缺口无法由改配硫酸和塑料解决")
		}
		gap.PendingPlanets = 1
		if quote(gap) != nil {
			t.Fatal("未查完的矿量不构成本次恢复报价的依据")
		}
		gap.PendingPlanets = 0
		gap.RequiredPerMinute++
		if quote(gap) != nil {
			t.Fatal("配套用料与本档不同的缺口不可沿用")
		}
		gap.RequiredPerMinute--
		p.Targets = append(slices.Clone(p.Targets), quant.Target{ItemID: 1209, RatePerMinute: 1})
		if quote(gap) != nil {
			t.Fatal("额外的透镜目标即使未改变该项矿量，其缺口仍须按配套合同另算")
		}
		trial.plan = p
		trial.quant.Targets = append(slices.Clone(req.Targets), quant.Target{ItemID: 1209, RatePerMinute: 1})
		if quote(gap) != nil {
			t.Fatal("更换成包含必需透镜的物料账后不应把它重新当作原主单")
		}
	}
}

// TestByproductMeasuredStorageRetunesAndUsesRemainingSurplus 职责：检查实测仓位反馈缩量后仍处理排在后面的余料；
// 使用：氢主线余油优先裂解、次选硫酸；边界：完整复核获选规模与原单，任何档均不拆仓。
func TestByproductMeasuredStorageRetunesAndUsesRemainingSurplus(t *testing.T) {
	const hydrogen, graphite, sulfur, warehouse = 1120, 1109, 1116, 101
	dataset, err := quant.LoadVanillaDataset("")
	if err != nil {
		t.Fatal(err)
	}
	cracking := slices.Index(dataset.Choices["高能石墨"], dataset.RecipeByID[58]) + 1
	off := false
	req := Request{
		Quant: quant.Request{
			Targets: []quant.Target{{ItemID: hydrogen, RatePerMinute: 300}},
			Scheme:  quant.Scheme{ItemRecipeChoices: map[string]int{"高能石墨": cracking}},
		},
		EnableMining: &off, StoragePlanetID: warehouse, StorageMinutes: 60,
		AllowByproductSupplement: true, ByproductProductIDs: []int{graphite, sulfur},
	}
	world := World{Planets: []Planet{{ID: warehouse, StarID: 1, Buildable: true, ResourcesKnown: true}}}
	capacity, err := transport.StationItemCapacity(2104)
	if err != nil {
		t.Fatal(err)
	}
	var rejected int
	got, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		for _, p := range site.Ports {
			if p.Kind == "storage" && p.ItemID == hydrogen && p.StorageItems > capacity {
				rejected++
				return PlanetActual{}, &StorageSiteError{
					ItemID: hydrogen, MissingStations: (p.StorageItems - 1) / capacity,
					Err: errors.New("联产氢仓只有一个物流塔落点"),
				}
			}
		}
		return PlanetActual{Ports: site.Ports}, nil
	}, nil)
	want := []quant.Target{{ItemID: graphite, RatePerMinute: 75}, {ItemID: sulfur, RatePerMinute: 350}}
	if err != nil || !got.Verified || got.StoragePlanetID != warehouse || rejected != 1 ||
		!slices.Equal(got.AchievedTargets, req.Quant.Targets) || !slices.Equal(got.ByproductProducts, want) {
		t.Fatalf("需通过一轮仓位反馈保留较低的首选加工及次选加工；拒绝次数 %d，结果 %v，主单 %v，仓星 %d，说明 %v，错误 %v",
			rejected, got.ByproductProducts, got.AchievedTargets, got.StoragePlanetID, got.Warnings, err)
	}
	for _, port := range got.Actuals[warehouse].Ports {
		if port.Kind == "storage" && port.ItemID == hydrogen && port.StorageItems != 75*60 {
			t.Fatalf("按获选净余氢规划 60 分钟库存，得到 %+v", port)
		}
	}
	if !slices.ContainsFunc(got.Warnings, func(w string) bool { return strings.Contains(w, "缺少 3 座物流塔落点") }) {
		t.Fatalf("未保留量化回退的实际仓位原因 %v", got.Warnings)
	}
}

// TestByproductRetuneDoesNotCutProgressingRepairs 职责：区分同工地反复退件与持续获取独立反馈；
// 使用：加工档缩量决策；边界：最后一档不因普通重复退件提前离开修复流程。
func TestByproductRetuneDoesNotCutProgressingRepairs(t *testing.T) {
	trial := byproductTrial{}
	for i := 0; i < 16; i++ {
		if trial.shouldRetune(t.Context(), Request{}, Result{}, 101, fmt.Errorf("逐个矿口实测缺口 %d", i)) {
			t.Fatalf("不能因累计修复 %d 次而停止获取不同反馈", i+1)
		}
	}
	cause := errors.New("同星重复实测不满足")
	for i := 0; i < 3; i++ {
		if trial.shouldRetune(t.Context(), Request{}, Result{}, 101, cause) != (i == 2) {
			t.Fatalf("第 %d 次相同退件缩量行为异常", i+1)
		}
	}
	trial.last = true
	if trial.shouldRetune(t.Context(), Request{}, Result{}, 101, cause) {
		t.Fatal("最低档不能因相同的一般退件提前结束修复")
	}
}

// TestByproductRetunesForMeasuredAuxiliaryMinePressure 职责：核对矿口缩量依据；使用：冻结存档多矿区有反复煤量变化时；
// 边界：单轮联批可累加矿口，不跨轮把不同矿口的缺口当作一个真实失败合同。
func TestByproductRetunesForMeasuredAuxiliaryMinePressure(t *testing.T) {
	const coal = 1006
	template := byproductTrial{
		primary: &quant.Result{RawInputs: []quant.ItemRate{{ItemID: coal, RatePerMinute: 100000}}},
		plan:    quant.Result{RawInputs: []quant.ItemRate{{ItemID: coal, RatePerMinute: 150000}}},
	}
	book := Result{Planets: []PlanetPlan{
		{PlanetID: 101, Mines: []Mine{{ItemID: coal, RatePerMinute: 25000}}},
		{PlanetID: 102, Mines: []Mine{{ItemID: coal, RatePerMinute: 20000}}},
	}}
	miss := func(available float64) *SourcePlacementError {
		return &SourcePlacementError{ItemID: coal, AvailableRatePerMinute: available, Err: errors.New("矿口退件")}
	}
	first, second := miss(5000), miss(5000)
	trial := template
	if trial.shouldRetune(t.Context(), Request{}, book, 101, first) ||
		trial.shouldRetune(t.Context(), Request{}, book, 102, second) {
		t.Fatal("不能将不同轮的独立煤矿缺口合并为同轮失败")
	}
	if !trial.shouldRetune(t.Context(), Request{}, book, 101, miss(5500)) || trial.sourceCapacity != 130500 {
		t.Fatalf("同煤矿的重复退件仅小幅变化，应使用实测缺口缩量：%d/%v", trial.sourceItem, trial.sourceCapacity)
	}
	trial = template
	if trial.shouldRetune(t.Context(), Request{}, book, 101, first) ||
		trial.shouldRetune(t.Context(), Request{}, book, 101, miss(9000)) {
		t.Fatal("显著进展的矿口应继续原档修复")
	}
	trial = template
	batch := &siteFeedbackBatch{first: first, others: []siteFailure{{planetID: 102, err: second}}}
	if !trial.shouldRetune(t.Context(), Request{}, book, 101, batch) || trial.sourceCapacity != 115000 {
		t.Fatalf("同一轮超过一半可选增量的矿口缺额可用于缩量：%d/%v", trial.sourceItem, trial.sourceCapacity)
	}
}

// TestByproductRetunesForDispersedAuxiliaryDemand 职责：复现多个矿口各自只少一部分、合计缺额已超过主单的情况；
// 使用：核验下探步幅与实接上限；边界：跨轮缺额和不增加此原料的订单不能触发同一决定。
func TestByproductRetunesForDispersedAuxiliaryDemand(t *testing.T) {
	const input, output = 1007, 1114
	base := byproductTrial{
		primary: &quant.Result{RawInputs: []quant.ItemRate{{ItemID: input, RatePerMinute: 10}}},
		plan: quant.Result{RawInputs: []quant.ItemRate{{ItemID: input, RatePerMinute: 210}},
			ByproductTargets: []quant.Target{{ItemID: output, RatePerMinute: 80}}},
	}
	book := Result{Planets: []PlanetPlan{
		{PlanetID: 101, Mines: []Mine{{ItemID: input, RatePerMinute: 30}}},
		{PlanetID: 202, Mines: []Mine{{ItemID: input, RatePerMinute: 20}}},
	}}
	fail := func(available float64) *SourcePlacementError {
		return &SourcePlacementError{ItemID: input, AvailableRatePerMinute: available, Err: errors.New("矿口退件")}
	}
	first, second := fail(23), fail(15)
	trial := base
	if trial.shouldRetune(t.Context(), Request{}, book, 101, first) || trial.shouldRetune(t.Context(), Request{}, book, 202, second) {
		t.Fatal("不同分工的两个缺口不能相加")
	}
	batch := &siteFeedbackBatch{first: first, others: []siteFailure{{planetID: 202, err: second}}}
	trial = base
	if !trial.shouldRetune(t.Context(), Request{}, book, 101, batch) || trial.sourceCapacity != 198 || trial.sourceGap != 12 {
		t.Fatalf("应记录同批制约加工的实接矿量，得到 %+v", trial)
	}
	limits, _ := trial.lowerLimits(t.Context(), []int{output}, 0)
	if limits[output] != 4 {
		t.Fatalf("下一档新增用料应先试主单用量对应的 4 件/分，得到 %v", limits)
	}
	trial = base
	trial.primary = &quant.Result{RawInputs: base.plan.RawInputs}
	if trial.shouldRetune(t.Context(), Request{}, book, 101, batch) {
		t.Fatal("此加工对受限矿量没有影响，应继续原分工修复")
	}
}

// TestByproductLocalFleetRetuneTracksPhysicalProgress 职责：核对塔号和速率变化后同星同货的机位缺口；使用：加工降档；
// 边界：换星、换货和运力明显改善独立记录，最后一档仍保留完整实摆。
func TestByproductLocalFleetRetuneTracksPhysicalProgress(t *testing.T) {
	const cargo = 1101
	trial := byproductTrial{primary: &quant.Result{},
		plan: quant.Result{Productions: []quant.Production{{Inputs: []quant.ItemRate{
			{ItemID: cargo, RatePerMinute: 80}, {ItemID: cargo + 1, RatePerMinute: 20},
		}}}}}
	test := func(planet int64, item, needed, capacity int, detail string, want bool) {
		t.Helper()
		fleet := &LocalFleetError{ItemID: item, Required: needed, Capacity: capacity, Err: errors.New(detail)}
		if got := trial.shouldRetune(t.Context(), Request{}, Result{}, planet, fleet); got != want {
			t.Fatalf("星 %d 物 %d %d/%d 应缩量 %v，实际 %v", planet, item, needed, capacity, want, got)
		}
	}
	test(101, cargo, 277, 100, "塔 305 需 12214.6", false)
	test(202, cargo, 277, 100, "另一颗星", false)
	test(101, cargo+1, 277, 100, "另一种物料", false)
	test(101, cargo, 142, 100, "新增货槽后缺口已收窄", false)
	test(101, cargo, 143, 100, "塔 17344 需 12214.1", true)
	trial.last = true
	test(101, cargo, 144, 100, "最低档交完整实摆", false)
}

// TestByproductRetryKeepsFuelCoproducts 职责：验证燃料制造首轮引入的余料能进小档；
// 使用：模拟拒绝较高硫酸交付的施工回执；边界：主订单、燃料自用及库存各自核账。
func TestByproductRetryKeepsFuelCoproducts(t *testing.T) {
	const iron, hydrogen, oil, sulfur = 1101, 1120, 1114, 1116
	off := false
	req := Request{
		Quant:       quant.Request{Targets: []quant.Target{{ItemID: iron, RatePerMinute: 60}}},
		EnablePower: true, EnableFuel: true, EnableMining: &off,
		Energy:              EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2204, FuelItemID: hydrogen}},
		ByproductProductIDs: []int{sulfur}, AllowByproductSupplement: true,
	}
	world := World{Planets: []Planet{{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true}}}
	for _, tc := range []struct {
		name              string
		limit, wantSulfur float64
		wantAttempts      []float64
	}{
		{name: "新增发电余油也可加工", limit: 72, wantSulfur: 72, wantAttempts: []float64{72}},
		{name: "第一小档", limit: 40, wantSulfur: 36, wantAttempts: []float64{72, 36}},
		{name: "只保留主单", limit: 1, wantAttempts: []float64{72, 36, 4.5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tried []float64
			got, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
				for _, port := range site.Ports {
					if port.Kind != "delivery" || port.ItemID != sulfur {
						continue
					}
					if !slices.Contains(tried, port.RatePerMinute) {
						tried = append(tried, port.RatePerMinute)
					}
					if port.RatePerMinute > tc.limit {
						return PlanetActual{}, errors.New("测试工地容不下此规模硫酸线")
					}
				}
				return PlanetActual{Ports: site.Ports, Power: site.Power}, nil
			}, nil)
			if err != nil || !got.Verified || !slices.Equal(tried, tc.wantAttempts) || !slices.Equal(got.AchievedTargets, req.Quant.Targets) {
				t.Fatalf("小档或主订单核验不符：实试 %v，主单 %v，说明 %v，错误 %v", tried, got.AchievedTargets, got.Warnings, err)
			}
			rates := map[string]map[int]float64{"delivery": {}, "power-fuel": {}, "storage": {}}
			for _, actual := range got.Actuals {
				for _, port := range actual.Ports {
					if byItem := rates[port.Kind]; byItem != nil {
						byItem[port.ItemID] += port.RatePerMinute
					}
				}
			}
			fuel := recipeItemRate(got.EnergyNeeds, hydrogen)
			var wantProducts []quant.Target
			if tc.wantSulfur > 0 {
				wantProducts = []quant.Target{{ItemID: sulfur, RatePerMinute: tc.wantSulfur}}
			}
			if fuel <= 0 || rates["delivery"][iron] != 60 || rates["delivery"][hydrogen] != 0 ||
				rates["power-fuel"][hydrogen] != fuel || rates["delivery"][sulfur] != tc.wantSulfur ||
				rates["storage"][oil] != 2*fuel-1.5*tc.wantSulfur ||
				!slices.Equal(got.ByproductProducts, wantProducts) {
				t.Fatalf("实际收支不符：端口 %v，燃料需求 %v，额外交付 %v", rates, got.EnergyNeeds, got.ByproductProducts)
			}
		})
	}
}
