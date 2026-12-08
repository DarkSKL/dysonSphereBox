package planet

import (
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
)

// TestMiningPackingModesRetainIndependentHistory 保持3种后备依次进行后各自仍可读取真实矿机前缀。
func TestMiningPackingModesRetainIndependentHistory(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	input := miningPartialInput(300)
	input.Resources.SHA256 = "同一原版快照"
	input.Plan.Mines[0].FacilityID = 2316
	input.Options.multiBeltMining = true
	req := Request{PlanetID: input.Plan.PlanetID}
	points := []veinPoint{{id: 3, item: 1006}}
	choice := miningChoice{item: 1006, facility: 2316, remaining: 300, speed: 1.5, setting: 1}
	orders := []minePacking{{item: 1006, fineFirst: true}, {item: 1006}, {item: 1006, fineFirst: true, reverseSeeds: true}}
	for i, order := range orders {
		input.Options.minePacking = order
		distinct := float64(i+1) * 90
		write := beginMiningReplay(ctx, &req, input, points)
		write.remember(choice, []Object{{Item: 1006}}, []int{0}, distinct, 1, liquidSiteCursor{})
		write.finish()
	}
	for i, order := range orders {
		input.Options.minePacking = order
		owners := uint8(1)
		if _, _, rate, reused := beginMiningReplay(ctx, &req, input, points).restore(choice, &owners, nil); !reused || rate != float64(i+1)*90 {
			t.Fatalf("第%d种原版扫序没有保留自己的回执：%t %g", i, reused, rate)
		}
	}
	// 相同扫描档位但不是同一矿种，不允许借用旧施工。
	input.Options.minePacking = minePacking{item: 1003, fineFirst: true}
	owners := uint8(1)
	if _, _, _, reused := beginMiningReplay(ctx, &req, input, points).restore(choice, &owners, nil); reused {
		t.Fatal("扫描顺序相同不能覆盖物品身份校验")
	}
}

// TestLiquidMiningHistoryRestoresCursorAndExhaustion 核对同一水泵前缀的岸线游标和终止；液位、矿源前缀或出带改变时不可复用。
func TestLiquidMiningHistoryRestoresCursorAndExhaustion(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	input := miningPartialInput(75)
	liquid, level := int64(1000), 0.01
	input.Resources.SHA256 = "真液面身份样例"
	input.Resources.Terrain = saveanalysis.PlanetTerrain{WaterItemID: &liquid, WaterHeight: &level,
		HeightSource: "generated", HeightPrecision: 200, HeightCentimeters: []uint16{20000, 20001}}
	req := Request{PlanetID: input.Plan.PlanetID,
		wet: func(Position) (bool, bool) { return true, true }, pumpSite: func(Position, float64) bool { return true }}
	choice := miningChoice{item: 1000, facility: 2306, speed: 1.5, setting: 1, exporting: true}
	cursor := liquidSiteCursor{row: 75, col: 24}
	write := beginMiningReplay(ctx, &req, input, nil)
	write.remember(choice, []Object{{Item: 1000}}, nil, 75, 1, cursor)
	write.remember(choice, nil, nil, 0, 1, cursor)
	write.finish()
	owners := uint8(1)
	read := beginMiningReplay(ctx, &req, input, nil)
	var got liquidSiteCursor
	if objects, _, rate, reused := read.restore(choice, &owners, &got); !reused || rate != 75 || len(objects) != 1 || got != cursor {
		t.Fatalf("应连同原岸线游标恢复第一台水泵：%v、%v、%+v", reused, rate, got)
	}
	if objects, _, rate, reused := read.restore(choice, &owners, &got); !reused || rate != 0 || len(objects) != 0 {
		t.Fatalf("同一岸线耗尽证据未复用：%v、%v", reused, rate)
	}
	changed := choice
	changed.exporting = false
	if _, _, _, reused := beginMiningReplay(ctx, &req, input, nil).restore(changed, &owners, &got); reused {
		t.Fatal("供货塔变更后不能复用岸线耗尽证据")
	}
	req.Obstacles = []Obstacle{{Position: Position{}, Radius: 3}}
	if _, _, _, reused := beginMiningReplay(ctx, &req, input, nil).restore(choice, &owners, &got); reused {
		t.Fatal("障碍改变后不能沿用已放水泵")
	}
	req.Obstacles = nil
	level = 0.02
	if _, _, _, reused := beginMiningReplay(ctx, &req, input, nil).restore(choice, &owners, &got); reused {
		t.Fatal("水位改变后不能沿用已放水泵")
	}
}

// TestMiningReuseRechecksContracts 比对同矿区两次真实接驳，改变交付对端后须重建回执；开采条件变化后不能沿用旧矿点。
func TestMiningReuseRechecksContracts(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	input := miningPartialInput(50)
	input.Resources.SHA256 = "固定的矿位样例"
	input.Plan.Ports = []industryplan.Port{{ItemID: 1001, Kind: "export", PeerPlanetID: 102, RatePerMinute: 50}}
	run := func() ([]Object, []MiningCoverage, industryplan.PlanetActual, error) {
		req := Request{PlanetID: input.Plan.PlanetID, TerrainKnown: true}
		var rows []MiningCoverage
		var actual industryplan.PlanetActual
		err := appendMining(ctx, &req, input, &actual, &rows, catalog)
		return req.Objects, rows, actual, err
	}
	objects, coverage, first, err := run()
	if err != nil || len(objects) < 2 || len(coverage) != 1 || len(first.Ports) != 2 {
		t.Fatalf("第一次真实落位失败：%v，设备 %d，矿机 %d，回执 %+v", err, len(objects), len(coverage), first.Ports)
	}
	// 模拟整星后续给已生成的塔写入分组/仓储，缓存副本仍应保持矿区原参数。
	old := objects[1].Building.Parameters[3]
	objects[1].Building.Parameters[3] = 7
	input.Plan.Ports[0].PeerPlanetID = 103
	again, nextCoverage, next, err := run()
	if err != nil || !reflect.DeepEqual(coverage, nextCoverage) || len(again) != len(objects) || again[1].Building.Parameters[3] != old ||
		len(next.Ports) != 2 || next.Ports[1].PeerPlanetID != 103 || next.Ports[1].RatePerMinute != 50 {
		t.Fatalf("矿区复用后连接、覆盖、独立塔参数或实际出口有误：%v，回执 %+v", err, next.Ports)
	}
	input.Resources.Veins[0].MinerEntityIDs = []int64{5}
	if _, _, _, err = run(); err == nil {
		t.Fatal("已经被其他矿机占用的矿点仍在引用旧规划")
	}
}

// TestMiningReuseEndsAtFirstDifference 验证需求变化落在同一选址区间时可以复用，跨过速率门槛则重算整个后缀。
func TestMiningReuseEndsAtFirstDifference(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	input := miningPartialInput(90)
	input.Resources.SHA256 = "同一存档"
	req := Request{PlanetID: input.Plan.PlanetID}
	point := []veinPoint{{id: 3, item: 1001}}
	write := beginMiningReplay(ctx, &req, input, point)
	a := miningChoice{item: 1001, facility: 2301, remaining: 90, speed: 3, setting: 1}
	b := miningChoice{item: 1001, facility: 2301, remaining: 40, speed: 3, setting: 1}
	write.remember(a, []Object{{Item: 1001}}, []int{0}, 50, 1, liquidSiteCursor{})
	write.remember(b, []Object{{Item: 1001}}, []int{1}, 50, industryplan.MaxOrdinaryMinersPerVein, liquidSiteCursor{})
	write.finish()
	owners := uint8(1)
	read := beginMiningReplay(ctx, &req, input, point)
	changed := a
	changed.remaining = 91
	if _, _, _, ok := read.restore(changed, &owners, nil); !ok {
		t.Fatal("两次都需遍历全部候选，未复用已知最大速率的矿机")
	}
	changed = b
	changed.remaining = 45
	if _, _, _, ok := read.restore(changed, &owners, nil); !ok || owners != industryplan.MaxOrdinaryMinersPerVein {
		t.Fatal("提高需求后须复用原首个足量候选并恢复实际搜索阶段")
	}
	read = beginMiningReplay(ctx, &req, input, point)
	changed = a
	changed.remaining = 40
	if _, _, _, ok := read.restore(changed, &owners, nil); ok {
		t.Fatal("降低门槛可能选中更早的矿机")
	}
	if _, _, _, ok := read.restore(b, &owners, nil); ok {
		t.Fatal("首个落位分歧后仍复用了后续矿机")
	}
	req.Obstacles = []Obstacle{{Radius: 3}}
	read = beginMiningReplay(ctx, &req, input, point)
	if _, _, _, ok := read.restore(a, &owners, nil); ok {
		t.Fatal("初始障碍改变后仍沿用旧矿机")
	}
}

// TestMiningTowerDistanceReplay 职责：验证同一星球两套塔距能独立复用；使用：岸边重排回归；边界：同一矿点与合同仅改变接驳策略。
func TestMiningTowerDistanceReplay(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	input := miningPartialInput(50)
	input.Resources.SHA256 = "同一采集快照"
	req := Request{PlanetID: input.Plan.PlanetID}
	points := []veinPoint{{id: 1, item: 1001}}
	choice := miningChoice{item: 1001, facility: 2301, remaining: 50}
	owners := uint8(1)
	for _, near := range []bool{false, true} {
		input.Options.nearMineTowers = near
		replay := beginMiningReplay(ctx, &req, input, points)
		if _, _, _, found := replay.restore(choice, &owners, nil); found {
			t.Fatal("尚未按本塔距施工，已取到另一套矿机")
		}
		distance := 15.
		if near {
			distance = 8
		}
		replay.remember(choice, []Object{{First: Position{Longitude: distance / 200}}}, []int{0}, 50, owners, liquidSiteCursor{})
		replay.finish()
	}
	for _, near := range []bool{true, false} {
		input.Options.nearMineTowers = near
		objects, _, _, ok := beginMiningReplay(ctx, &req, input, points).restore(choice, &owners, nil)
		if !ok || len(objects) != 1 || (objects[0].First.Longitude == 8./200) != near {
			t.Fatalf("塔距回执串用，短带 %t，实物 %+v", near, objects)
		}
	}
}

// TestMiningMultiBeltHistoryIdentity 仅在大型矿机线路会改变时隔离两种带路策略，普通采矿保持原复用。
func TestMiningMultiBeltHistoryIdentity(t *testing.T) {
	for _, facility := range []int{2301, 2316} {
		ctx := WithTemplateCache(t.Context())
		input := miningPartialInput(50)
		input.Resources.SHA256 = "多带身份样例"
		input.Plan.Mines[0].FacilityID = facility
		req := Request{PlanetID: input.Plan.PlanetID}
		points := []veinPoint{{id: 1, item: 1001}}
		choice := miningChoice{item: 1001, facility: facility, remaining: 50}
		write := beginMiningReplay(ctx, &req, input, points)
		write.remember(choice, []Object{{Item: 1001}}, []int{0}, 50, 1, liquidSiteCursor{})
		write.finish()
		input.Options.multiBeltMining = true
		owners := uint8(1)
		_, _, _, ok := beginMiningReplay(ctx, &req, input, points).restore(choice, &owners, nil)
		if ok != (facility == 2301) {
			t.Fatalf("设施 %d 切换多带后的前缀命中=%t", facility, ok)
		}
		input.Options.multiBeltMining = false
		if _, _, _, old := beginMiningReplay(ctx, &req, input, points).restore(choice, &owners, nil); !old {
			t.Fatalf("设施 %d 恢复旧策略后无法读取原前缀", facility)
		}
	}
}

// TestMiningRetryDiscardsPartialExports 职责：检查后续矿种失败后的整段回滚；使用：采集段重排回归；边界：两种塔距均无第二矿种。
func TestMiningRetryDiscardsPartialExports(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	input := miningPartialInput(50)
	input.Resources.SHA256 = "缺少第二矿种"
	input.Plan.Ports = []industryplan.Port{{Kind: "export", ItemID: 1001, PeerPlanetID: 102, RatePerMinute: 50}}
	input.Plan.Mines = append(input.Plan.Mines, industryplan.Mine{ItemID: 1002, FacilityID: 2301, RatePerMinute: 50})
	req := Request{PlanetID: input.Plan.PlanetID, wet: func(Position) (bool, bool) { return false, true }, groundPad: func(Position) bool { return true }}
	for _, near := range []bool{false, true} {
		input.Options.nearMineTowers = near
		trial := req
		var coverage []MiningCoverage
		var actual industryplan.PlanetActual
		failure := appendMining(ctx, &trial, input, &actual, &coverage, catalog)
		issue, ok := failure.(*Error)
		if !ok || issue.Item != 1002 || len(trial.Objects) == 0 || len(trial.exportFeeds) == 0 || len(actual.Ports) != 2 || len(coverage) != 1 {
			t.Fatalf("未复现第一种矿已出货、第二种矿缺失：短带 %t，错误 %v", near, failure)
		}
	}
	input.Options.nearMineTowers = false
	actual, coverage, err := placeMining(ctx, &req, input, catalog)
	if err == nil || len(req.Objects) != 0 || len(req.exportFeeds) != 0 || len(actual.Ports) != 0 || len(coverage) != 0 {
		t.Fatalf("不完整的采集合同留下了实体或出货记录：%v，%d 个建筑，%+v", err, len(req.Objects), actual)
	}
}

// TestMiningReplayRemembersExhaustedSolid 职责：验证同一矿区的确定失败复用；使用：不同需求的分工返工；边界：塔距或初始占用改变后须重查。
func TestMiningReplayRemembersExhaustedSolid(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	input := miningPartialInput(90)
	input.Resources.SHA256 = "被岸缘阻断的矿区"
	checked := 0
	req := Request{PlanetID: input.Plan.PlanetID, groundPad: func(Position) bool {
		checked++
		return false
	}}
	verifyFailure := func() {
		t.Helper()
		trial := req
		var actual industryplan.PlanetActual
		var coverage []MiningCoverage
		failure := appendMining(ctx, &trial, input, &actual, &coverage, catalog)
		issue, ok := failure.(*Error)
		if !ok || issue.Code != "PLANET_MINING_SITE" || issue.AvailableRatePerMinute != 0 || len(trial.Objects) != 0 {
			t.Fatalf("应保留无法接驳的实际结果：%v", failure)
		}
	}
	verifyFailure()
	initialChecks := checked
	if initialChecks == 0 {
		t.Fatal("首次必须核查塔的陆脚")
	}
	input.Plan.Mines[0].RatePerMinute = 180
	verifyFailure()
	if checked != initialChecks {
		t.Fatal("加大需求不应重复检查原来就无可用落点的矿区")
	}
	req.Obstacles = append(req.Obstacles, Obstacle{Position: Position{Longitude: 1}, Radius: 1})
	verifyFailure()
	if checked <= initialChecks {
		t.Fatal("初始占用变化后必须重新核查落点")
	}
}

// TestMiningRetryReportsReachableCapacity 核对岸边重排的失败回报。两种塔距都缺矿时，分工应从实际完成的最远一项补货。
func TestMiningRetryReportsReachableCapacity(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		ironDemand  float64
		missingItem int
		available   float64
	}{
		{"同一矿种保留短带已接通的产量", 150, 1001, 90},
		{"前一矿种已足额后只报告缺少的铜矿", 90, 1002, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := miningPartialInput(tc.ironDemand)
			input.Plan.Mines = append(input.Plan.Mines, industryplan.Mine{ItemID: 1002, FacilityID: 2301, RatePerMinute: 50})
			req := Request{PlanetID: input.Plan.PlanetID, wet: func(Position) (bool, bool) { return false, true }, groundPad: func(p Position) bool {
				// 矿点在负 Z 轴，18 米内的支脚允许一台短带矿机接塔，常规塔距超出岸缘。
				w, err := world(p)
				return err == nil && math.Hypot(float64(w.X), float64(w.Y)) < 18
			}}
			actual, coverage, err := placeMining(t.Context(), &req, input, catalog)
			issue, ok := err.(*Error)
			if !ok || issue.Code != "PLANET_MINING_SITE" || issue.Item != tc.missingItem || issue.AvailableRatePerMinute != tc.available {
				t.Fatalf("期望物品 %d 可接通 %.0f/分，实际 %v", tc.missingItem, tc.available, err)
			}
			if len(req.Objects) != 0 || len(actual.Ports) != 0 || len(coverage) != 0 {
				t.Fatal("未完成的短带尝试留下了实体、端口或矿机回执")
			}
		})
	}
}
