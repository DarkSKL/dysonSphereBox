package industryplan

import (
	"errors"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestRepairWarehousePowerSiteRetainsContract(t *testing.T) {
	const warehouse, producer, item = 1401, 1302, 1122
	book := Result{Planets: []PlanetPlan{
		{PlanetID: warehouse, StationCount: 40, BlockIDs: []string{"original"}, Ports: []Port{
			{Kind: "storage", ItemID: item, RatePerMinute: 54504, StorageItems: 3270300},
			{Kind: "import", ItemID: item, RatePerMinute: 50665, PeerPlanetID: producer},
		}},
		{PlanetID: producer, BlockIDs: []string{"producer"}, Plan: quant.Result{Productions: []quant.Production{
			{Outputs: []quant.ItemRate{{ItemID: item, RatePerMinute: 50665}}},
		}}},
	}}
	req := Request{Preference: "construction"}
	original := assignment{sourceLimits: map[resourceSite]float64{{warehouse, 1006}: 9720}}
	available := 0.0
	cause := &PowerLoadError{RequiredMW: 3413, AvailableMW: &available, Err: &PowerSiteError{FacilityID: 2210, Err: errors.New("无燃料机组空地")}}
	if _, changed := repairWarehousePowerSite(req, original, book, warehouse, cause); changed {
		t.Fatal("默认集中仓不能在施工修复时变为分仓")
	}
	req.AllowDistributedStorage = true
	next, changed := repairWarehousePowerSite(req, original, book, warehouse, cause)
	if !changed || next.localSurplusItem != item || next.moves["original"] != warehouse || next.moves["producer"] != producer ||
		next.sourceLimits[resourceSite{warehouse, 1006}] != 9720 || original.localSurplusItem != 0 || len(original.moves) != 0 {
		t.Fatalf("集中仓修复更改了制造合同或没有保留同星矿供：%+v", next)
	}
	if _, changed = repairWarehousePowerSite(req, next, book, warehouse, cause); changed {
		t.Fatal("同一分工不能重复启用余料仓候选")
	}
	if _, changed = repairWarehousePowerSite(req, original, book, producer, cause); changed {
		t.Fatal("失败星不是仓储星，不应移动仓储")
	}
	if _, changed = repairWarehousePowerSite(req, original, book, warehouse, errors.New("其他失败")); changed {
		t.Fatal("没有电厂占位证据不应移动仓储")
	}
	req.StoragePlanetID = warehouse
	if _, changed = repairWarehousePowerSite(req, original, book, warehouse, cause); changed {
		t.Fatal("不得改变玩家指定仓")
	}
}

// TestRepairStorageAlongsideFactoryAndPower 复现同批工地回传仓位、制造和电力三种缺口的顺序。分仓只处理指定余料，所有候选拥有各自工序映射。
func TestRepairStorageAlongsideFactoryAndPower(t *testing.T) {
	const warehouse, factory, generator, host = 301, 2802, 3505, 104
	storage := spillTestSite(warehouse, "仓库工序")
	storage.StationCount = 31
	storage.Ports = []Port{{ItemID: 1122, Kind: "storage", StorageItems: 3277873, RatePerMinute: 54631.21}, {ItemID: 1122, Kind: "import", RatePerMinute: 3456, PeerPlanetID: factory}}
	producer := spillTestSite(factory, "已放下", "待迁移")
	producer.Plan.Productions[0].Outputs = []quant.ItemRate{{ItemID: 1122, RatePerMinute: 3456}}
	powered := spillTestSite(generator, "原地补电")
	powered.Power = &PowerPlan{RequiredMW: 2520, PowerMW: 2520}
	book := Result{Planets: []PlanetPlan{storage, producer, powered, spillTestSite(host)}}
	buildable := []int64{warehouse, factory, generator, host}
	planets := map[int64]Planet{}
	for _, id := range buildable {
		planets[id] = Planet{ID: id, StarID: 1, Buildable: true, DrySurface: true}
	}
	req := Request{Preference: "construction", AllowDistributedStorage: true}
	missing := &StorageSiteError{ItemID: 1122, Err: errors.New("收货塔还需 6 座")}
	jobs := []siteLayoutCheck{{input: storage, err: missing}, {input: producer, err: &FactoryPlacementError{FirstUnplaced: 1, Err: errors.New("空间不足")}},
		{input: powered, err: &PowerLoadError{RequiredMW: 2540.712, MeasuredLayout: true, Err: errors.New("供电不足")}}}
	for range len(jobs) {
		_, cause := layoutBatchFailure(jobs)
		var batch *siteFeedbackBatch
		if !errors.As(collectFactoryTails(cause, jobs), &batch) {
			t.Fatalf("丢失同批仓储反馈，首个错误 %v", cause)
		}
		next, ok := repairWarehouseBatch(req, assignment{}, book, batch, planets, buildable)
		if !ok || next.localSurplusItem != 1122 || next.moves["已放下"] != factory || next.moves["待迁移"] == factory || next.moves["原地补电"] != generator || next.powerMultipliers[generator] <= 1 {
			t.Fatalf("未同时修复仓位、制造与欠电 %+v", next)
		}
		jobs = append(jobs[1:], jobs[0])
	}
	if _, ok := repairWarehousePowerSite(req, assignment{}, book, warehouse, &StorageSiteError{ItemID: 1001, Err: missing.Err}); ok {
		t.Fatal("别的物品缺塔时不应替换本物品的仓储")
	}
	req.StoragePlanetID = warehouse
	if _, ok := repairWarehousePowerSite(req, assignment{}, book, warehouse, missing); ok {
		t.Fatal("不能更改玩家指定的仓储目的地")
	}
}

func TestSeedRepairFuelUsesLastSettledDemand(t *testing.T) {
	previous := Result{EnergyNeeds: []quant.ItemRate{{ItemID: 1803, RatePerMinute: 29.4}}}
	ordinary := assignment{initialFuel: []quant.ItemRate{{ItemID: 1803, RatePerMinute: 27}}}
	cause := &SourcePlacementError{ItemID: 1006, AvailableRatePerMinute: 9720}
	next := seedRepairFuel(ordinary, previous, cause)
	if len(next.initialFuel) != 1 || next.initialFuel[0].RatePerMinute != 29.4 || ordinary.initialFuel[0].RatePerMinute != 27 {
		t.Fatal("矿源修复没有使用上轮全线已结算的燃料目标")
	}
	next.initialFuel[0].RatePerMinute = 30
	if previous.EnergyNeeds[0].RatePerMinute != 29.4 {
		t.Fatal("候选修复改写了上轮燃料记录")
	}
	if kept := seedRepairFuel(ordinary, previous, errors.New("无矿源或供电反馈")); kept.initialFuel[0].RatePerMinute != 27 {
		t.Fatal("无关反馈不改变燃料首选")
	}
	ordinary.retainedWorksites = true
	if kept := seedRepairFuel(ordinary, previous, cause); kept.initialFuel[0].RatePerMinute != 27 {
		t.Fatal("扩建候选原已验燃料首选仍应保留")
	}
}
