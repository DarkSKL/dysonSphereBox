package industryplan

// 文件职责：验证自动仓排序、电力和仓星修复；使用：可控世界的规划回归；边界：模拟施工回执不代替原版真档验收。

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestWarehouseRepairUsesLightMiningFeedback 验证同一工批把矿星实测欠电带到仓星退件，
// 供补电与迁仓共同报价。等量或更重的矿星、光子接收器和制造工地仍等待仓位结果。
func TestWarehouseRepairUsesLightMiningFeedback(t *testing.T) {
	const mineID, warehouseID, retryID = 11, 12, 13
	power := &PowerPlan{Count: 4, PowerMW: 288, RequiredMW: 280}
	mine := PlanetPlan{PlanetID: mineID, Mines: []Mine{{Count: 2}}, Power: power}
	busyMine := mine
	busyMine.PlanetID, busyMine.Mines = 14, []Mine{{Count: 100}}
	receiver := mine
	receiver.PlanetID, receiver.Photons = 15, &PhotonPlan{Count: 1}
	warehouse := PlanetPlan{PlanetID: warehouseID, Plan: quant.Result{MachineCount: 80}}
	factory := mine
	factory.PlanetID, factory.Plan = 16, quant.Result{MachineCount: 1, Productions: []quant.Production{{MachineCount: 1}}}
	book := Result{autoWarehouseID: warehouseID, StoragePlanetID: warehouseID,
		Planets: []PlanetPlan{factory, busyMine, warehouse, receiver, mine, {PlanetID: retryID}}}
	ctx := context.WithValue(t.Context(), batchSourceSurveyKey{}, true)
	policy := assignment{verifyFirst: retryID, powerMultipliers: map[int64]float64{retryID: 1.1}}
	var calls []int64
	id, err := verifyCandidate(ctx, &book, Result{}, policy, World{LayoutWorkers: 1},
		func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
			calls = append(calls, site.PlanetID)
			switch site.PlanetID {
			case mineID:
				return PlanetActual{}, &PowerLoadError{RequiredMW: 299, MeasuredLayout: true, Err: errors.New("矿星实装欠电")}
			case warehouseID:
				return PlanetActual{}, &PowerSiteError{FacilityID: 2210, Placed: 12, Err: errors.New("仓星机组放不下")}
			}
			return PlanetActual{}, nil
		}, func(Progress) {})
	var batch *siteFeedbackBatch
	if id != warehouseID || !errors.As(err, &batch) || len(batch.others) != 1 || batch.others[0].planetID != mineID ||
		!slices.Equal(calls, []int64{retryID, mineID, warehouseID}) {
		t.Fatalf("实查顺序 %v，主退件 %d，同批缺口 %v", calls, id, err)
	}
}

// TestSerialPowerRepairChecksUnbuiltAutomaticWarehouse 在同一批实物补电施工中复查退件星和大宗仓。
// 已验证仓、显式仓及普通初排仍按原优先级核验，仓位未通过时不派下游工地。
func TestSerialPowerRepairChecksUnbuiltAutomaticWarehouse(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		automatic, previousWarehouse int64
		powerRepair                  bool
		order                        []int64
	}{
		{"未建自动仓", 303, 0, true, []int64{101, 303}},
		{"已建自动仓", 303, 303, true, []int64{101, 202, 303}},
		{"指定仓", 0, 0, true, []int64{101, 202, 303}},
		{"没有实测补电", 303, 0, false, []int64{101, 202, 303}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			warehouse := PlanetPlan{PlanetID: 303, Plan: quant.Result{MachineCount: 80}}
			order := Result{autoWarehouseID: tc.automatic, StoragePlanetID: 303, Planets: []PlanetPlan{{PlanetID: 202}, warehouse, {PlanetID: 101}}}
			ctx := context.WithValue(t.Context(), batchSourceSurveyKey{}, true)
			if tc.previousWarehouse != 0 {
				// 旧仓数量已经改变，故仍须重摆；此前已有过通过的工地，不重复抢占首个工位。
				ctx = context.WithValue(ctx, verifiedLayoutsKey{}, map[int64]verifiedLayout{tc.previousWarehouse: {site: PlanetPlan{PlanetID: tc.previousWarehouse}}})
			}
			policy := assignment{verifyFirst: 101}
			if tc.powerRepair {
				policy.powerMultipliers = map[int64]float64{101: 1.1}
			}
			var calls []int64
			placed, err := verifyCandidate(ctx, &order, Result{}, policy, World{}, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
				calls = append(calls, site.PlanetID)
				if site.PlanetID == 303 {
					return PlanetActual{}, errors.New("仓星机组无法落位")
				}
				return PlanetActual{Artifact: site.PlanetID}, nil
			}, func(Progress) {})
			if err == nil || placed != 303 || !slices.Equal(calls, tc.order) {
				t.Fatalf("工位 %v，退件星 %d，错误 %v", calls, placed, err)
			}
		})
	}
}

// TestAutomaticWarehouseSelectsReceivableSlots 职责：同等可建陆面按真实收货槽选仓；使用：两种大宗余料；边界：保留完整库存与单仓。
func TestAutomaticWarehouseSelectsReceivableSlots(t *testing.T) {
	req, profile, err := normalize(Request{StorageMinutes: 60})
	if err != nil {
		t.Fatal(err)
	}
	const origin, empty = 101, 102
	book := quant.Result{
		Leftovers:        []quant.ItemRate{{ItemID: 1114, RatePerMinute: 10000}, {ItemID: 1122, RatePerMinute: 20000}},
		ByproductTargets: []quant.Target{{ItemID: 1803, RatePerMinute: 1}},
	}
	c := candidate{req: req, center: origin, profile: profile, world: map[int64]*location{
		origin: {planet: Planet{ID: origin, StarID: 1, DrySurface: true}, balance: map[int]float64{1122: 20000}},
		empty:  {planet: Planet{ID: empty, StarID: 1, DrySurface: true, Position: [3]float64{4000}}},
	}}
	c.selectWarehouse(book, []int64{origin, empty}, assignment{})
	if c.storage != empty {
		t.Fatalf("同等施工条件下，集中进口只需120座塔，产地混合收货需180座，实际选中 %d", c.storage)
	}
}

// TestAutomaticWarehousePreservesNonautomaticContracts 职责：核对重仓优先选有地、可送货、有电的星球；
// 使用：普通与加工订单、明确指定及禁运对照；边界：仓星选择服从玩家的仓储设置与实际仓容需求。
func TestAutomaticWarehousePreservesNonautomaticContracts(t *testing.T) {
	const item = 1122
	world := map[int64]*location{
		101: {planet: Planet{ID: 101, StarID: 1, DrySurface: true}, balance: map[int]float64{item: 20000},
			plan: PlanetPlan{Plan: quant.Result{MachineCount: 800}}},
		102: {planet: Planet{ID: 102, StarID: 1, Position: [3]float64{2000}}},
		103: {planet: Planet{ID: 103, StarID: 1, DrySurface: true, Position: [3]float64{4000}}},
		104: {planet: Planet{ID: 104, StarID: 1, DrySurface: true, Position: [3]float64{6000}}},
		105: {planet: Planet{ID: 105, StarID: 1, DrySurface: true, Position: [3]float64{8000}}},
	}
	off := false
	for _, tc := range []struct {
		name        string
		byproduct   bool
		distribute  bool
		noLogistics bool
		light       bool
		rejected    bool
		fixed       int64
		want        int64
		auto        bool
	}{
		{name: "许建设旱星并供电", byproduct: true, want: 105, auto: true},
		{name: "原单大宗余料先验产地", want: 101},
		{name: "原单实摆退件后换仓", rejected: true, want: 105, auto: true},
		{name: "原单少量余料", light: true, want: 101},
		{name: "原定仓", byproduct: true, fixed: 102, want: 102},
		{name: "分仓", byproduct: true, distribute: true, want: 101},
		{name: "禁物流", byproduct: true, noLogistics: true, want: 101},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := Request{EnablePower: true, StoragePlanetID: tc.fixed, AllowDistributedStorage: tc.distribute,
				Energy: EnergySettings{Overrides: []EnergyOverride{{PlanetID: 103, Choice: EnergyChoice{Mode: "grid", GridCapacityMW: 1}}}}}
			if tc.noLogistics {
				request.EnableLogistics = &off
			}
			req, profile, err := normalize(request)
			if err != nil {
				t.Fatal(err)
			}
			book := quant.Result{Leftovers: []quant.ItemRate{{ItemID: item, RatePerMinute: 20000}}}
			if tc.light {
				book.Leftovers[0].RatePerMinute = 1000
			}
			if tc.byproduct {
				book.ByproductTargets = []quant.Target{{ItemID: 1803, RatePerMinute: 1}}
			}
			c := candidate{req: req, center: 101, world: world, profile: profile, remoteRules: func(from, to, cargo int64) (bool, bool) {
				return false, from == 101 && to == 104 && cargo == item
			}}
			var policy assignment
			if tc.rejected {
				policy.warehouseAvoid = map[int64]bool{101: true}
			}
			c.selectWarehouse(book, []int64{101, 102, 103, 104, 105}, policy)
			if c.storage != tc.want || (c.storageDemand(tc.want) > 0) != tc.auto || c.req.StoragePlanetID != tc.fixed {
				t.Fatalf("仓星 %d，待机功率 %.3f，显式仓 %d", c.storage, c.storageDemand(tc.want), c.req.StoragePlanetID)
			}
		})
	}
}

// TestBulkWarehousePowerPlacementFallback 核对普通重仓的电厂占地退件可换仓，但单纯缺电或玩家指定仓仍按原合同处理。
func TestBulkWarehousePowerPlacementFallback(t *testing.T) {
	const id = 103
	book := Result{autoWarehouseID: id, StoragePlanetID: id}
	full := &PowerSiteError{FacilityID: 2210, Placed: 4, Err: errors.New("电厂与燃料带无空地")}
	if next, ok := reviseAutomaticWarehouse(Request{}, assignment{}, book, id, full); !ok || !next.warehouseAvoid[id] {
		t.Fatal("普通集中仓挤占电厂用地后应能尝试保量换仓")
	}
	if _, ok := reviseAutomaticWarehouse(Request{StoragePlanetID: id}, assignment{}, book, id, full); ok {
		t.Fatal("玩家指定的仓星不能更换")
	}
	if _, ok := reviseAutomaticWarehouse(Request{}, assignment{}, book, id, &PowerLoadError{RequiredMW: 320}); ok {
		t.Fatal("仅需增加供电时应先保留原仓")
	}
}

// TestAutomaticWarehouseRequoteCarriesCollectedPower 职责：验证单槽在仓星退件前收齐的实耗可随迁仓重报。
// 使用：万白退件顺序的定向回归；边界：未报价充足或制造变动时保留不带补电的迁仓。
func TestAutomaticWarehouseRequoteCarriesCollectedPower(t *testing.T) {
	const oldWarehouse, newWarehouse = 1302, 401
	loads := map[int64]float64{3603: 873.560, 3204: 1095.840, 1902: 937.198}
	powers := map[int64]float64{3603: 864, 3204: 1080, 1902: 936}
	book := Result{autoWarehouseID: oldWarehouse, StoragePlanetID: oldWarehouse}
	order := []int64{3603, 3204, 1902, oldWarehouse, newWarehouse}
	for _, id := range order {
		site := PlanetPlan{PlanetID: id}
		if p := powers[id]; p > 0 {
			site.Power = &PowerPlan{RequiredMW: p, PowerMW: p}
		}
		if id == 3204 {
			site.BlockIDs = []string{"同星电厂工地"}
			site.Plan.Productions = []quant.Production{{MachineCount: 32}}
		}
		book.Planets = append(book.Planets, site)
	}
	ctx := context.WithValue(t.Context(), batchSourceSurveyKey{}, true)
	firstRepair := assignment{powerMultipliers: map[int64]float64{701: 1.01}}
	space := &PowerSiteError{FacilityID: 2210, Placed: 39, Err: errors.New("没有第 40 台机组及输入带的空地")}
	available := 2808.
	var visited []int64
	id, failure := verifyCandidate(ctx, &book, Result{}, firstRepair, World{LayoutWorkers: 1}, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		visited = append(visited, site.PlanetID)
		if mw := loads[site.PlanetID]; mw > 0 {
			return PlanetActual{}, &PowerLoadError{RequiredMW: mw, MeasuredLayout: true, Err: errors.New("实装负荷超过额定供给")}
		}
		return PlanetActual{}, &PowerLoadError{RequiredMW: 2880, AvailableMW: &available, Err: space}
	}, func(Progress) {})
	if id != oldWarehouse || !errors.Is(failure, space) || !slices.Equal(visited, order[:4]) {
		t.Fatalf("串行工位应在实装欠电后继续，在仓位退件时停止：%v，首退 %d，%v", visited, id, failure)
	}
	plain, ok := reviseAutomaticWarehouse(Request{}, firstRepair, book, id, failure)
	if !ok {
		t.Fatal("自动集中仓的原迁仓候选应保留")
	}
	for _, name := range []string{"保留原工序且容量补足", "容量没补到", "改了实测星的制造"} {
		t.Run(name, func(t *testing.T) {
			next, repaired := preferAutomaticWarehouseWithPower(plain, book, failure, nil, func(policy assignment) Result {
				for site, measured := range loads {
					if policy.powerMultipliers[site] != measured/powers[site] {
						t.Fatalf("实测星 %d 的功率修正未随仓位送入报价：%v", site, policy.powerMultipliers)
					}
				}
				next := book
				next.autoWarehouseID, next.StoragePlanetID, next.Status = newWarehouse, newWarehouse, "conditional"
				next.Planets = slices.Clone(book.Planets)
				for i := range next.Planets {
					site := &next.Planets[i]
					if p := powers[site.PlanetID]; p > 0 {
						site.Power = &PowerPlan{PowerMW: p + 72}
					}
					if site.PlanetID == 3204 {
						switch name {
						case "容量没补到":
							site.Power.PowerMW = 1090
						case "改了实测星的制造":
							site.Plan.Productions = []quant.Production{{MachineCount: 33}}
						}
					}
				}
				return next
			})
			if repaired != (name == "保留原工序且容量补足") || repaired && next.result.StoragePlanetID != newWarehouse {
				t.Fatalf("联合报价接受=%v，仓星=%d", repaired, next.result.StoragePlanetID)
			}
			if len(plain.powerMultipliers) != 1 || len(firstRepair.warehouseAvoid) != 0 ||
				!plain.warehouseAvoid[oldWarehouse] || plain.moves["同星电厂工地"] != 3204 {
				t.Fatal("联合报价改写了不加机组的迁仓后备或原施工合同")
			}
		})
	}
}

// TestAutomaticWarehouseRetargetKeepsProcessingOrder 职责：验证同档仓位不够时改仓而不减产；
// 使用：原订单固定交付、仓星自动选址的跨星分工；边界：实际运送、库存与新仓电力必须同时通过。
func TestAutomaticWarehouseRetargetKeepsProcessingOrder(t *testing.T) {
	const hydrogen, graphite = 1120, 1109
	const center, fullWarehouse, newWarehouse, delivery = 101, 102, 103, 104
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
		EnableMining: &off, StorageMinutes: 6000, CenterPlanetID: center, TargetPlanetIDs: []int64{delivery},
		EnablePower: true, AllowByproductSupplement: true, ByproductProductIDs: []int{graphite},
	}
	world := World{Planets: []Planet{
		{ID: center, StarID: 1, Buildable: true, ResourcesKnown: true, HasFactory: true, DrySurface: true},
		{ID: fullWarehouse, StarID: 1, Buildable: true, ResourcesKnown: true, DrySurface: true, Position: [3]float64{6000}},
		{ID: newWarehouse, StarID: 1, Buildable: true, ResourcesKnown: true, DrySurface: true, Position: [3]float64{8000}},
		{ID: delivery, StarID: 1, Buildable: true, ResourcesKnown: true, HasFactory: true, DrySurface: true, Position: [3]float64{10000}},
	}}
	var seen, attempted int64
	result, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		for _, p := range site.Ports {
			if p.Kind == "storage" && p.ItemID == hydrogen {
				if site.PlanetID == fullWarehouse {
					seen++
					return PlanetActual{}, &StorageSiteError{ItemID: hydrogen, MissingStations: 100, Err: errors.New("当前仓星容不下")}
				}
				if site.PlanetID == newWarehouse {
					attempted++
					if site.Power == nil || site.Power.PowerMW <= 0 {
						t.Fatal("纯收货仓不能省略所选供电")
					}
				}
			}
		}
		return PlanetActual{Ports: site.Ports, Power: site.Power}, nil
	}, nil)
	if err != nil || !result.Verified || seen != 1 || attempted != 1 ||
		!slices.Equal(result.AchievedTargets, req.Quant.Targets) ||
		!slices.Equal(result.ByproductProducts, []quant.Target{{ItemID: graphite, RatePerMinute: 600}}) || result.StoragePlanetID != newWarehouse {
		t.Fatalf("应保留原主订单与同档加工并换到可通仓星：首仓退件 %d，新仓复核 %d，仓星 %d，加工 %v，状态 %s，说明 %v，错误 %v",
			seen, attempted, result.StoragePlanetID, result.ByproductProducts, result.Status, result.Warnings, err)
	}
	var in, stored float64
	for _, port := range result.Actuals[newWarehouse].Ports {
		if port.ItemID != hydrogen {
			continue
		}
		switch port.Kind {
		case "import":
			in += port.RatePerMinute
		case "storage":
			stored += float64(port.StorageItems)
		}
	}
	if in != 600 || stored != 600*req.StorageMinutes {
		t.Fatalf("换仓后应按全部原量从生产星重算运输与库存，实际入仓 %g/min 库存 %g", in, stored)
	}
}

// TestWarehouseTowerBudgetCountsDifferentCargoSlots 职责：确保自动仓按独立货槽推算待机；
// 使用：出货与纯进口仓的对照；边界：同一物品的多槽必须占用不同塔。
func TestWarehouseTowerBudgetCountsDifferentCargoSlots(t *testing.T) {
	const oil, antimatter = 1114, 1122
	left := []quant.ItemRate{{ItemID: oil, RatePerMinute: 17670.158267}, {ItemID: antimatter, RatePerMinute: 47536.244770}}
	site := &location{}
	if got := warehouseTowerBudget(site, left, 60, 10000, 4); got != 286 {
		t.Fatalf("约107油槽+286反物质槽，纯仓按286座塔共同核验待机，得到%d", got)
	}
	site.plan.Ports = []Port{{ItemID: oil, Kind: "export", RatePerMinute: 10}}
	if got := warehouseTowerBudget(site, left, 60, 10000, 4); got != 393 {
		t.Fatalf("本星有油的独立合同，不将该品种与反物质共算待机，得到%d", got)
	}
}
