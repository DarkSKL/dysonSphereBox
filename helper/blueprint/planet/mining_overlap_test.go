package planet

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
)

// TestMinerTransportBeltPrefix 职责：区分接驳带的固定中段和偏移末端；使用：采矿接驳回归；边界：远塔还需核对自身地形和接驳端口。
func TestMinerTransportBeltPrefix(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	longitudeStep, err := geometry.PasteLongitudeStep32(0, geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	step := float64(longitudeStep)
	miner := Object{Item: 1001, Building: blueprint.Building{ItemID: 2301, ModelIndex: 57, Yaw: 90}}
	options := ProductionOptions{nearMineTowers: true, Setting: build.Setting{BeltLv: 1}}
	var clear obstacleIndex
	for _, test := range []struct {
		name      string
		wetColumn float64
		tower     int
	}{
		{"未提供液面查询时采用短带", 0, 8},
		{"已知干地采用短带", -1, 8},
		{"末端偏移处有水则加长", 6.1464, 10},
		{"固定中段有水则拒绝", 5, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := Request{}
			if test.wetColumn != 0 {
				req.wet = func(p Position) (bool, bool) {
					return math.Abs(p.Longitude/step-test.wetColumn) < .001, true
				}
			}
			route, rate := req.minerTransport(miner, options, clear, clear, catalog, true, 90, step)
			if test.tower == 0 {
				if len(route) != 0 || rate != 0 {
					t.Fatalf("固定带点不可用，得到 %d 个实体、%.0f 件/分钟", len(route), rate)
				}
				return
			}
			if len(route) < 3 || rate != 360 || route[1].First.Longitude != float64(test.tower)*step {
				t.Fatalf("期望 %d 格塔和黄带，得到 %d 个实体、%.0f 件/分钟", test.tower, len(route), rate)
			}
			tower, last := route[1].Building, route[len(route)-1].Building
			if tower.Parameters[2] != 1 || last.OutputObjIdx != tower.Index || last.OutputToSlot != 4 {
				t.Fatal("重新接驳后末带未连接到实际出口塔槽")
			}
		})
	}
}

// TestMinerBodyAndFeetClearOre 在赤道按原型坐标区分压矿的机身、支脚和可采的空隙。
func TestMinerBodyAndFeetClearOre(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	shapes, err := catalog.Shapes(2301, 57)
	if err != nil {
		t.Fatal(err)
	}
	site := Position{}
	pt, err := world(site)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		right, front float64
		kind         int64
		overlap      bool
	}{
		{"煤矿压住机身", 0, -2, 6, true},
		{"煤矿压住支脚", 2, -3.5, 6, true},
		{"煤矿在扇区内远离支脚", 0, -4, 6, false},
		{"相同位置的大油井碰到机身", 0, -4, 7, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lift, radius := veinCollider(tc.kind)
			base := placement.Vector{float64(pt.X) + tc.right, float64(pt.Y) + tc.front, float64(pt.Z)}
			points := []veinPoint{{kind: tc.kind, v: base, colliderCenter: base.Add(placement.Vector{0, 0, -lift}), colliderRadius: radius}}
			got := minerOverlapsVein(site, pt, 0, shapes, points, indexVeinNeighborhoods(points, minerScanRadius), 8)
			if got != tc.overlap {
				t.Fatalf("矿物与原版建造盒相交=%t，期望%t", got, tc.overlap)
			}
		})
	}
}

// TestMinerOnReformedOre 复现 2401 星的右支脚，核对原地形与铺地后矿石实际高度。
func TestMinerOnReformedOre(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	shapes, err := catalog.Shapes(2301, 57)
	if err != nil {
		t.Fatal(err)
	}
	site := Position{}
	center, err := world(site)
	if err != nil {
		t.Fatal(err)
	}
	local := func(right, up, front float64) placement.Vector {
		return placement.Vector{float64(center.X) + right, float64(center.Y) + front, float64(center.Z) - up}
	}
	saved, paved := local(1.142, 2.564, -3.395), local(1.129, .239, -3.356)
	points := []veinPoint{{kind: 6, v: saved, colliderCenter: saved, colliderRadius: .5}}
	nearby := indexVeinNeighborhoods(points, minerScanRadius)
	hit := func() bool { return minerOverlapsVein(site, center, 0, shapes, points, nearby, 8) }
	if hit() {
		t.Fatal("原始高度的固矿在右支脚上方")
	}
	points[0].pavedCenter = paved
	if !hit() {
		t.Fatal("铺地后的固矿侵入右支脚")
	}
	points[0].pavedCenter = local(0, .239, -4)
	if hit() {
		t.Fatal("两支脚之间的矿石仍有净空")
	}
}

// TestOrdinaryMinerSharedFallback 核对缺口才共享、原有矿机隔离、四个登记槽及任务内回放。
func TestOrdinaryMinerSharedFallback(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	input := miningPartialInput(180)
	input.Resources.SHA256 = "共采回放"
	run := func() (Request, []MiningCoverage, industryplan.PlanetActual, error) {
		req := Request{PlanetID: input.Plan.PlanetID, TerrainKnown: true}
		var mines []MiningCoverage
		var actual industryplan.PlanetActual
		err := appendMining(ctx, &req, input, &actual, &mines, catalog)
		return req, mines, actual, err
	}
	req, rows, actual, err := run()
	if err != nil || len(rows) != 2 || len(actual.Warnings) != 1 || !strings.Contains(actual.Warnings[0], "1 个矿点") {
		t.Fatalf("单矿点需两台新矿机合供180：%v 设施%d %v", err, len(rows), actual.Warnings)
	}
	var unique int64
	for _, m := range rows {
		if !reflect.DeepEqual(m.VeinIDs, []int64{1}) || m.CoveredItems == nil || *m.CoveredItems != 5000 || m.RatePerMinute != 90 {
			t.Fatal("每台须保留自己真实覆盖的矿点和余量", m)
		}
		unique += m.NewCoveredItems
	}
	if unique != 5000 {
		t.Fatal("共享矿点在整星总量重复或遗漏", unique)
	}
	_, warm, next, err := run()
	if err != nil || !reflect.DeepEqual(rows, warm) || !reflect.DeepEqual(actual, next) {
		t.Fatal("重放需恢复原共享覆盖、唯一储量及提示", err)
	}
	point := []veinPoint{{id: 1, item: 1001, kind: 1, v: placement.Vector{0, 0, -200}, newMiners: 3}}
	miner := req.Objects[rows[0].BuildingIndex]
	pt, err := world(miner.First)
	if err != nil {
		t.Fatal(err)
	}
	covers := func(owners uint8) int {
		return len(minerCoverage(miner.First, pt, float64(miner.Building.Yaw), false, 1001, point, indexVeinNeighborhoods(point, minerScanRadius), owners))
	}
	if covers(1) != 0 || covers(industryplan.MaxOrdinaryMinersPerVein) != 1 {
		t.Fatal("只允许共享后备登记第四台")
	}
	point[0].newMiners = 4
	if covers(industryplan.MaxOrdinaryMinersPerVein) != 0 {
		t.Fatal("第五台在原版不能登记")
	}
	input.Plan.Mines[0].RatePerMinute = 90
	_, single, act, err := run()
	if err != nil || len(single) != 1 || len(act.Warnings) != 0 || math.Abs(single[0].RatePerMinute-90) > 1e-8 {
		t.Fatal("独占已满足时不应共采", err, single, act.Warnings)
	}
	input.Resources.Veins[0].MinerEntityIDs = []int64{123}
	_, blocked, _, err := run()
	if err == nil || len(blocked) != 0 {
		t.Fatal("严禁新矿机使用玩家既有矿机的矿点")
	}
}

// TestMiningBeltLimitKeepsFirstSite 职责：验证满带后保留最先可接驳的矿机；使用：不同剩余需求的实际采集回归；边界：单带能力不随剩余需求提升。
func TestMiningBeltLimitKeepsFirstSite(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	input := miningPartialInput(360)
	input.Plan.Mines[0].SpeedMultiplier = 24
	input.Options.Setting.BeltLv = 1
	firstMine := func(rate float64) MiningCoverage {
		t.Helper()
		input.Plan.Mines[0].RatePerMinute = rate
		req := Request{PlanetID: input.Plan.PlanetID, TerrainKnown: true}
		var mines []MiningCoverage
		var actual industryplan.PlanetActual
		if err := appendMining(t.Context(), &req, input, &actual, &mines, catalog); err != nil || len(mines) == 0 {
			t.Fatalf("采集 %.0f 件/分钟没有有效落位：%v", rate, err)
		}
		return mines[0]
	}
	single, shared := firstMine(360), firstMine(720)
	if single.RatePerMinute != 360 || !reflect.DeepEqual(single, shared) {
		t.Fatal("先找到的满带矿机须保持原位与原吞吐", single, shared)
	}
}
