package industryplan

// 文件职责：验证自动仓排序、电力和仓星修复；使用：可控世界的规划回归；边界：模拟施工回执不代替原版真档验收。

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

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
