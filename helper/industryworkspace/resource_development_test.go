package industryworkspace

// 文件职责：核对交付候选、科技可用性和逐星资源记录，避免仓储增量混入订单。

import (
	"slices"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

// TestDeliverySources 使用原版数据区分虚拟来源、地表原料、真实配方和存档未解锁配方。
func TestDeliverySources(t *testing.T) {
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	items, locked := deliveryItems(data, func(id int) bool { return id == 115 })
	for _, id := range []int{0, 1, 1099} {
		req := Request{}
		req.Planning.Quant.Targets = []quant.Target{{ItemID: id}}
		if slices.Contains(items, id) || req.Validate() == nil {
			t.Errorf("不应作为交付目标：%d", id)
		}
	}
	for _, id := range []int{1001, 1007, 1000, 1116, 1121, 1208} {
		if !slices.Contains(items, id) || slices.Contains(locked, id) {
			t.Errorf("应有采集方式或可用配方：%d", id)
		}
	}
	if !slices.Contains(items, 1502) || !slices.Contains(locked, 1502) {
		t.Error("未解锁的戴森球组件应保留在候选中并标记锁定")
	}
	if ok, locked := deliverySource(data, 1502, nil); !ok || locked {
		t.Error("模拟科技应可选真实产物")
	}
}

// TestResourceDevelopmentSelection 只为获选工地补矿，缺少原订单端口或库存时保留原版蓝图。
func TestResourceDevelopmentSelection(t *testing.T) {
	input := planet.ProductionRequest{}
	input.Resources.Veins = []saveanalysis.PlanetVein{{ID: 1, ItemID: 1001, Amount: 100}}
	input.Resources.Veins[0].Position.Z = -200
	base := planet.ProductionResult{Mining: []planet.MiningCoverage{{ItemID: 1001, FacilityID: 2301, VeinIDs: []int64{1}}}}
	base.StationCount = 1
	if needsResourceDevelopment(input, base) {
		t.Fatal("没有新矿点，不应重做工厂")
	}
	input.Options.MaximizeMiningOutput = true
	if !needsResourceDevelopment(input, base) {
		t.Fatal("最大化时还有共采机会")
	}
	input.Options.MiningStationLimit = 1
	if needsResourceDevelopment(input, base) {
		t.Fatal("没有仓储塔位，不应重做工厂")
	}
	site := industryplan.PlanetPlan{Ports: []industryplan.Port{{Kind: "delivery", ItemID: 1001, RatePerMinute: 60}}}
	prior := industryplan.PlanetActual{Ports: site.Ports, Artifact: &verifiedConstruction{layout: base}}
	extra := &verifiedConstruction{layout: planet.ProductionResult{Mining: []planet.MiningCoverage{{ItemID: 1001, ReserveStorage: 10000}}}}
	next := industryplan.PlanetActual{Artifact: extra}
	if got := verifiedResourceDevelopment(site, prior, next, nil); got.Artifact != prior.Artifact {
		t.Fatal("缺少订单端口的方案替换了原工地")
	}
	next.Ports = site.Ports
	if got := verifiedResourceDevelopment(site, prior, next, nil); got.Artifact != extra {
		t.Fatal("漏掉已验额外矿路")
	}
}

// TestResourceDevelopmentReport 同一点被多台矿机覆盖只计一次，已有和埋藏矿点不参与分母。
func TestResourceDevelopmentReport(t *testing.T) {
	water := int64(1000)
	detail := saveanalysis.PlanetResourceDetail{Veins: []saveanalysis.PlanetVein{
		{ID: 1, ItemID: 1001, Amount: 100}, {ID: 2, ItemID: 1001, Amount: 50},
		{ID: 3, ItemID: 1001, Amount: 100, MinerEntityIDs: []int64{1}}, {ID: 4, ItemID: 1001, Amount: 100, PredictedBurial: true},
		{ID: 5, ItemID: 1002, Amount: 300},
		{ID: 5, ItemID: 1002, Amount: 300}, {ID: 6, ItemID: 1002, Amount: 300},
	}}
	for i := range detail.Veins {
		detail.Veins[i].Position.Z = -200
	}
	// 最后一条缺失球面方向，另有一个重复编号和一条不匹配矿种的覆盖记录。
	detail.Veins[len(detail.Veins)-1].Position.Z = 0
	detail.Terrain.WaterItemID = &water
	rows := resourceDevelopment(detail, []planet.MiningCoverage{
		{ItemID: 1001, VeinIDs: []int64{1, 5}, RatePerMinute: 60},
		{ItemID: 1001, VeinIDs: []int64{1}, RatePerMinute: 90, ReserveStorage: 10000},
	})
	if len(rows) != 3 || !rows[0].Liquid || rows[1] != (ResourceDevelopment{ItemID: 1001, Available: 2, Covered: 1, Facilities: 2, ExtraStations: 1, Storage: 10000, ExtraRate: 90}) || rows[2].Available != 1 || rows[2].Covered != 0 {
		t.Fatalf("逐星统计错误：%+v", rows)
	}
	b := Bundle{Report: Report{Exportable: true, Planets: []PlanetSheet{{ID: 101, Name: "采集星", Resources: rows,
		MinePlacements: []MinePlacement{{ItemID: 1001, FacilityID: 2301, ReserveStorage: 10000}},
	}}}}
	page, err := b.PlacementMap(t.Context(), 101)
	if err != nil || !strings.Contains(page, `"reserveStorage":10000`) {
		t.Fatalf("定位图缺少入仓信息：%v", err)
	}
	text := b.instructions()
	for _, s := range []string{"全星资源开发", "已覆盖 1/2", "已覆盖 0/1", "另接 1 座仓储塔", "额定 90.000", "满仓后停采"} {
		if !strings.Contains(text, s) {
			t.Errorf("说明缺少 %q", s)
		}
	}
}
