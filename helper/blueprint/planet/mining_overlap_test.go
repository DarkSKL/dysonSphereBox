package planet

// 文件职责：核对矿机与矿物、接驳塔的真建造盒；使用：采矿选址回归；边界：不替代真实星球上的全量施工。

import (
	"math"
	"reflect"
	"slices"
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

// TestMinerTransportAvoidsNativeShortTowerCollision 职责：复现 3803 星的同组西向八格碰撞；使用：高纬短带塔位；边界：遇撞继续试长带，不取消赤道合法短距。
func TestMinerTransportAvoidsNativeShortTowerCollision(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	latStep, err := geometry.LatitudeStep32(geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	latitude := float64(float32(230) * float32(latStep))
	lonStep, err := geometry.PasteLongitudeStep32(geometry.Radians(latitude), geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	step := float64(lonStep)
	origin := Position{Latitude: latitude, Longitude: 100 * step}
	miner := Object{First: origin, Second: origin, Item: 1001,
		Building: blueprint.Building{ItemID: 2301, ModelIndex: 57, InputObjIdx: -1, OutputObjIdx: -1, Yaw: 270, Yaw2: 270}}
	tooNear := origin
	tooNear.Longitude -= 8 * step
	tower := stationObject(1, tooNear, miner.Item, 1, 1, false)
	if _, err := Build(t.Context(), Request{PlanetID: 3803, Objects: []Object{miner, tower}}); err == nil || !strings.Contains(err.Error(), "GEN_E_COLLISION") {
		t.Fatalf("该纬带的八格矿塔间距应被独立原版几何终检拒绝：%v", err)
	}
	req := Request{PlanetID: 3803}
	var clear obstacleIndex
	options := ProductionOptions{nearMineTowers: true, Setting: build.Setting{BeltLv: 1}}
	route, rate := req.minerTransport(miner, options, clear, clear, catalog, true, 270, step)
	if len(route) < 3 || rate != 360 || math.Abs((origin.Longitude-route[1].First.Longitude)/step-10) > 1e-6 {
		t.Fatalf("短塔相撞后应沿原出带重试十格塔：%d 个实体、%.0f 件/分钟", len(route), rate)
	}
	req.Objects = route
	if _, err := Build(t.Context(), req); err != nil {
		t.Fatalf("十格接驳的完整矿机、塔与黄带须通过原版几何终检：%v", err)
	}
}

// TestSmallMinerRejectsCoverageThatChangesOnPaste 职责：复现 3802 星矿机35978和矿点69在扇边的实测舍入差；
// 使用：选址及矿路凭证共用的覆盖判断；边界：稳定矿点可用，临界异矿或既有矿点也须否决整个位姿。
func TestSmallMinerRejectsCoverageThatChangesOnPaste(t *testing.T) {
	latStep, err := geometry.LatitudeStep32(geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	lonStep, err := geometry.PasteLongitudeStep32(0, geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	original := Position{Longitude: 372 * float64(lonStep), Latitude: 18 * float64(latStep)}
	anchor := Position{Longitude: 400 * float64(lonStep), Latitude: float64(-80 * float32(latStep))}
	record := blueprint.Building{Index: 35978, ItemID: 2301, ModelIndex: 57, Yaw: -90, Yaw2: -90,
		LocalOffset: blueprint.Point{X: 972, Y: 98}, LocalOffset2: blueprint.Point{X: 972, Y: 98}}
	doc := blueprint.Document{Areas: []blueprint.Area{{Index: 0, ParentIndex: -1, AreaSegments: 200, Width: 997, Height: 161}},
		Buildings: []blueprint.Building{record}}
	placed, err := ProjectDocument(t.Context(), doc, anchor, "")
	if err != nil || len(placed) != 1 {
		t.Fatalf("未得到真实 Area 的粘贴后坐标：%d，%v", len(placed), err)
	}
	pasted := placed[0].First
	vein := veinPoint{id: 69, item: 1002, kind: 2, v: placement.Vector{139.0907440185547, 17.689231872558594, 142.9015655517578}}
	// 本机朝西，以下只核对实测越过的边线，避免把测试点误放在原扇区同一侧。
	coneMargin := func(p Position) float64 {
		w, err := world(p)
		if err != nil {
			t.Fatal(err)
		}
		east := placement.Vector{math.Cos(p.Longitude), 0, math.Sin(p.Longitude)}
		up := placement.Vector{math.Cos(p.Latitude) * math.Sin(p.Longitude), math.Sin(p.Latitude), -math.Cos(p.Latitude) * math.Cos(p.Longitude)}
		delta := vein.v.Sub(placement.Vector{float64(w.X), float64(w.Y), float64(w.Z)}.Add(east.Scale(1.2)))
		height := delta.Dot(up)
		return delta.Dot(east) - .73*math.Sqrt(delta.Dot(delta)-height*height)
	}
	if before, after := coneMargin(original), coneMargin(pasted); !(before > 0 && after < 0) {
		t.Fatalf("实测边界应在投影中越线，原落点 %g 米、粘贴后 %g 米", before, after)
	}
	cover := func(p Position, points ...veinPoint) []int {
		w, err := world(p)
		if err != nil {
			t.Fatal(err)
		}
		return minerCoverageAt(p, w, -90, false, 1002, points, indexVeinNeighborhoods(points, minerScanRadius), 1, smallMinerProjectionGuard)
	}
	if got := cover(original, vein); got != nil {
		t.Fatalf("落盘即会丢失的矿点不能形成可选矿机：%v", got)
	}
	w, err := world(original)
	if err != nil {
		t.Fatal(err)
	}
	east := placement.Vector{math.Cos(original.Longitude), 0, math.Sin(original.Longitude)}
	stable := veinPoint{id: 70, item: vein.item, kind: vein.kind, v: placement.Vector{float64(w.X), float64(w.Y), float64(w.Z)}.Add(east.Scale(5))}
	if len(cover(original, stable)) != 1 || len(cover(pasted, stable)) != 1 {
		t.Fatal("不贴边的铜矿点应继续被采到")
	}
	// 保留原合法候选，只在编解码证据表明偏移已跨扇边时拒绝。
	fixture := []veinPoint{vein}
	neighbors := indexVeinNeighborhoods(fixture, minerScanRadius)
	if got := minerCoverage(original, w, -90, false, 1002, fixture, neighbors, 1); len(got) != 1 {
		t.Fatalf("正常选址不能丢弃确实采中的临界原版候选：%v", got)
	}
	terminal := Request{PlanetID: 3802, smallMineProjection: &smallMineProjection{fixture, neighbors},
		mineCoverage: []MiningCoverage{{ItemID: 1002, FacilityID: 2301, Position: original, VeinIDs: []int64{69}}}}
	encoded, err := blueprint.Encode(doc, 1)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := blueprint.Decode(encoded.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySmallMinerProjection(t.Context(), terminal, decoded, anchor); err == nil || !strings.Contains(err.Error(), "PLANET_MINING_PROJECTION") {
		t.Fatalf("3802 的真实锚点投影应触发本星重排：%v", err)
	}
	// 同一临界点在原有效落点对齐锚点时仍合法。守边只用于发生差异后的局部后备。
	stableDoc := doc
	stableDoc.Buildings = slices.Clone(doc.Buildings)
	stableDoc.Buildings[0].LocalOffset, stableDoc.Buildings[0].LocalOffset2 = blueprint.Point{}, blueprint.Point{}
	if err := verifySmallMinerProjection(t.Context(), terminal, stableDoc, original); err != nil {
		t.Fatalf("最终坐标仍覆盖 69 时不能拒绝临界矿机：%v", err)
	}
	foreign, occupied := vein, vein
	foreign.item, occupied.occupied = 1001, true
	for _, nearEdge := range []veinPoint{vein, foreign, occupied} {
		if got := cover(pasted, stable, nearEdge); got != nil {
			t.Fatalf("原版扇区外侧的临界矿点也不得忽略：%+v，%v", nearEdge, got)
		}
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
