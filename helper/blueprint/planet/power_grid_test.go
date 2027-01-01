package planet

// 文件职责：核对原版电网覆盖和连接边界；使用：真实存档误拒及高层供电回归；边界：不放宽原版半径或碰撞规则。

import (
	"context"
	"errors"
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
)

// TestLiquidGridFailureUsesPoweredPrefix 只将同货物水泵及其接驳塔均已接电的连续能力交给分工层。
func TestLiquidGridFailureUsesPoweredPrefix(t *testing.T) {
	near, far := Position{}, Position{Longitude: 1}
	pump := func(index int32, p Position) Object {
		return Object{First: p, Item: 1000, Building: blueprint.Building{Index: index, ItemID: 2306}}
	}
	req := Request{Objects: []Object{pump(0, near), {First: near}, pump(2, near), {First: far}, pump(4, far)}}
	for i := 0; i < len(req.Objects); i += 2 {
		req.mineCoverage = append(req.mineCoverage, MiningCoverage{BuildingIndex: i, FacilityID: 2306, ItemID: 1000, Position: req.Objects[i].First, RatePerMinute: 75})
	}
	network := []powerNode{{point: powerGridPoint(near), cover: 10.5}}
	cause := &Error{Code: "PLANET_POWER_GRID", PlanetID: 104, Item: 1000}
	err := liquidGridFailure(&req, req.Objects[4], network, cause)
	var source *industryplan.SourcePlacementError
	if !errors.As(err, &source) || !errors.Is(err, cause) || source.ItemID != 1000 || source.AvailableRatePerMinute != 75 {
		t.Fatalf("取水反馈不符：%+v", source)
	}
	if got := liquidGridFailure(&req, req.Objects[1], network, cause); got != cause {
		t.Fatalf("非水泵错误应保留：%v", got)
	}
}

// TestFindPowerPathCoverageBoundary 职责：接受原版范围内已接通节点并拒绝范围外设备；使用：10.458 米误拒回归；边界：无新增落点可掩盖边界错误。
func TestFindPowerPathCoverageBoundary(t *testing.T) {
	for _, tc := range []struct {
		name     string
		distance float64
		covered  bool
	}{
		{"saved-gap", 10.458130721774818, true},
		{"exact-limit", 10.5, true},
		{"just-outside", float64(math.Nextafter32(10.5, float32(math.Inf(1)))), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			starts := []powerNode{{point: placement.Vector{}, connect: 22.5, cover: 10.5}}
			path, err := findPowerPath(context.Background(), starts, placement.Vector{tc.distance, 0, 0}, 0, 22.5, 10.5,
				func(Position) bool { return false }, powerGridPoint)
			if (err == nil) != tc.covered || len(path) != 0 {
				t.Fatalf("距离 %.12f，覆盖 %t，路径 %d，错误 %v", tc.distance, tc.covered, len(path), err)
			}
		})
	}
	start := Position{Longitude: 5.570044040679932, Latitude: -.10367254912853241}
	target := Position{Longitude: 5.573185443878174, Latitude: -.05152212083339691}
	_, err := findPowerPath(context.Background(), []powerNode{{position: start, point: powerGridPoint(start), connect: 22.5, cover: 10.5}}, powerGridPoint(target), 0, 22.5, 10.5,
		func(Position) bool { t.Fatal("真实存档中的设备已覆盖，不应再寻落点"); return false }, powerGridPoint)
	if err != nil {
		t.Fatal(err)
	}
}

// TestFindPowerPathNodeBoundary 职责：按原版两端较大连接半径核对节点；使用：节点连接回归；边界：等于半径可接，下一单精度值不可接。
func TestFindPowerPathNodeBoundary(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		startReach, targetReach, distance float64
		connected                         bool
	}{
		{"existing-larger", 30, 15, 30, true},
		{"target-larger", 15, 30, 30, true},
		{"inside-old-margin", 22.5, 15, 22.4, true},
		{"just-outside", 15, 30, float64(math.Nextafter32(30, float32(math.Inf(1)))), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := findPowerPath(context.Background(), []powerNode{{connect: tc.startReach}}, placement.Vector{tc.distance, 0, 0}, tc.targetReach, 22.5, 10.5,
				func(Position) bool { return false }, powerGridPoint)
			if (err == nil) != tc.connected {
				t.Fatalf("期望连接 %t，错误 %v", tc.connected, err)
			}
		})
	}
}

// TestFindPowerPathRechecksBlockedPositionOnNextSearch 核验同一格点只在当前不变障碍下复用，下一次可重新通电。
func TestFindPowerPathRechecksBlockedPositionOnNextSearch(t *testing.T) {
	start, target := Position{}, Position{Longitude: .13}
	starts := []powerNode{{position: start, point: powerGridPoint(start), connect: 22.5, cover: 10.5}}
	checks := map[Position]int{}
	_, err := findPowerPathWithRadii(t.Context(), starts, powerGridPoint(target), 0, 22.5, 10.5,
		func(p Position) bool { checks[p]++; return false }, powerGridPoint, []float64{20, 20})
	if err == nil || len(checks) == 0 {
		t.Fatalf("阻挡前缀应无可用路径，查询 %d，错误 %v", len(checks), err)
	}
	for p, times := range checks {
		if times != 1 {
			t.Fatalf("格点 %+v 重复检查了 %d 次", p, times)
		}
	}
	path, err := findPowerPath(t.Context(), starts, powerGridPoint(target), 0, 22.5, 10.5,
		func(Position) bool { return true }, powerGridPoint)
	if err != nil || len(path) == 0 || checks[path[0].position] != 1 {
		t.Fatalf("解除原有障碍应重新经该点通电：%v，%v", path, err)
	}
}

// TestFixedNodesConnectFromFarEnd 核验工区另一端接电的情况；间距刚刚过界的孤立杆不能混入已接通分量。
func TestFixedNodesConnectFromFarEnd(t *testing.T) {
	node := func(x float64) powerNode { return powerNode{point: placement.Vector{x, 0, 0}, connect: 22.5} }
	network := []powerNode{node(0)}
	fixed := []powerNode{node(66), node(115), node(44), node(22)}
	if got := connectedFixedNodes(t.Context(), network, fixed); len(got) != 3 || got[0].point[0] != 66 {
		t.Fatalf("应经两根已有电杆接回工区：%v", got)
	}
	if got := connectedFixedNodes(t.Context(), network, []powerNode{node(67.51), node(45.01), node(22.51)}); len(got) != 0 {
		t.Fatalf("断开 0.01 游戏米的固定分量不应获电：%v", got)
	}
}

// TestPowerCoverageIndex 核对跨体素、负坐标、原版半径边缘和新增电杆的查询与逐节点检查一致。
func TestPowerCoverageIndex(t *testing.T) {
	var index powerCoverageIndex
	nodes := []powerNode{{point: placement.Vector{-16, 3, 0}, cover: 10.5}, {point: placement.Vector{32, -16, 0}, cover: 0}}
	queries := []placement.Vector{{-26.5, 3, 0}, {-26.50001, 3, 0}, {-5.5, 3, 0}, {-7, 12, 0}, {32, -16, 0}, {32.01, -16, 0}, {48, 8, 1}}
	for pass := 0; pass < 2; pass++ {
		for _, p := range queries {
			covered := false
			for _, node := range nodes {
				r := float32(node.cover)
				covered = covered || powerGridDistanceSquared(node.point, p) <= r*r
			}
			if got := index.covers(nodes, p); got != covered {
				t.Fatalf("节点数 %d、坐标 %v，分桶判定 %v，逐节点判定 %v", len(nodes), p, got, covered)
			}
		}
		nodes = append(nodes, powerNode{point: placement.Vector{47, 8, 1}, cover: 4.5})
	}
}

// TestPowerGridSurfaceNormalization 职责：核对原版高层接电点按高度归一的语义；使用：电网距离回归；边界：建筑的真实高度不修改。
func TestPowerGridSurfaceNormalization(t *testing.T) {
	ground := Position{Longitude: .6, Latitude: -.2}
	high := ground
	high.Height = 30
	a, b := powerGridPoint(ground), powerGridPoint(high)
	if powerGridDistanceSquared(a, b) > 1e-6 {
		t.Fatalf("相同经纬的高层接电点未归一: %v / %v", a, b)
	}
	if math.Abs(math.Sqrt(b.Dot(b))-200.2) > 1e-4 || high.Height != 30 {
		t.Fatalf("地表接电点或实体高度错误: %v / %+v", b, high)
	}
	if _, err := findPowerPath(context.Background(), []powerNode{{position: ground, point: a, connect: 22.5, cover: 10.5}}, b, 0, 22.5, 10.5,
		func(Position) bool { return false }, powerGridPoint); err != nil {
		t.Fatal(err)
	}
}

// TestFindPowerPathCancelled 职责：确保已取消父任务不会以已有覆盖提前成功；使用：任务取消回归；边界：不启动新增路径搜索。
func TestFindPowerPathCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := findPowerPath(ctx, []powerNode{{cover: 10.5}}, placement.Vector{}, 0, 22.5, 10.5,
		func(Position) bool { t.Fatal("取消后不应搜索"); return false }, powerGridPoint)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("期望父取消，实际 %v", err)
	}
}

// TestPowerGridCoveredStationBlueprint 职责：证明边界内消费者可保持原装电塔并完成严格编码；使用：原版风机、电塔与星际塔小蓝图；边界：不靠额外电塔遮盖误拒。
func TestPowerGridCoveredStationBlueprint(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	deviceFacts, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	generator, pole := Position{}, Position{Longitude: .09}
	consumer := Position{Longitude: pole.Longitude + 2*math.Asin(10.458130721774818/(2*200.2))}
	req := Request{PlanetID: 101, Objects: []Object{
		{First: generator, Second: generator, Building: blueprint.Building{Index: 0, ItemID: 2203, ModelIndex: 53, InputObjIdx: -1, OutputObjIdx: -1}},
		{First: pole, Second: pole, Building: blueprint.Building{Index: 1, ItemID: 2201, ModelIndex: 44, InputObjIdx: -1, OutputObjIdx: -1}},
		stationObject(2, consumer, 1001, 2, 2, false),
	}}
	if err := connectPowerGrid(context.Background(), &req, catalog, deviceFacts); err != nil {
		t.Fatal(err)
	}
	if len(req.Objects) != 3 {
		t.Fatalf("已覆盖设备被要求增建电塔: %d", len(req.Objects))
	}
	built, err := Build(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	document, err := blueprint.Decode(built.Blueprint, true)
	if err != nil || len(document.Buildings) != 3 {
		t.Fatalf("严格解码失败: %v", err)
	}
}

// TestPowerGridAdvancedMiner 在两个朝向都保留机翼占地，并在原版供电距离内接通矿机旁的电杆。
func TestPowerGridAdvancedMiner(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	deviceFacts, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		yaw          float32
		front, under Position
	}{
		{0, Position{Latitude: .04}, Position{Latitude: -.04}},
		{90, Position{Longitude: .04}, Position{Longitude: -.04}},
	} {
		miner := Object{Building: blueprint.Building{Index: 0, ItemID: 2316, ModelIndex: 256,
			Yaw: tc.yaw, Yaw2: tc.yaw, InputObjIdx: -1, OutputObjIdx: -1}}
		var boxes obstacleBoxes
		if err := addPowerMinerBoxes(&boxes, miner, catalog); err != nil {
			t.Fatal(err)
		}
		for p, blocked := range map[Position]bool{miner.First: true, tc.front: false, tc.under: true} {
			a, _ := world(p)
			p.Height += 5.8 / float64(geometry.LayerPitch)
			b, _ := world(p)
			if boxes.spanConflict(a, b, .45) != blocked {
				t.Fatalf("朝向 %v，杆位 %+v 的占用应为 %t", tc.yaw, p, blocked)
			}
		}
		p := Position{Longitude: .2}
		req := Request{PlanetID: 101, Objects: []Object{miner, {First: p, Second: p,
			Building: blueprint.Building{Index: 1, ItemID: 2203, ModelIndex: 53, InputObjIdx: -1, OutputObjIdx: -1}}}}
		if err := connectPowerGrid(context.Background(), &req, catalog, deviceFacts); err != nil {
			t.Fatal(err)
		}
		last := req.Objects[len(req.Objects)-1]
		if last.Building.ItemID != 2201 || powerGridDistanceSquared(powerGridPoint(last.First), powerGridPoint(miner.First)) > 10.5*10.5 {
			t.Fatalf("朝向 %v 的大矿机没有获得电杆覆盖", tc.yaw)
		}
		if _, err := Build(context.Background(), req); err != nil {
			t.Fatalf("朝向 %v 的矿机和电杆无法施工：%v", tc.yaw, err)
		}
	}
}

// TestPowerShoreHopUsesNativeConnection 验证两岸间20米步幅不够、但合法较长步幅能让水泵进入覆盖。
func TestPowerShoreHopUsesNativeConnection(t *testing.T) {
	start := Position{}
	target := powerGridPoint(Position{Longitude: .15})
	point := powerGridPoint
	origin := point(start)
	shore := snapToGround(origin.Add(placement.Vector{21, 0, 0}))
	fixed := []powerNode{{position: start, point: origin, connect: 22.5, cover: 10.5}}
	available := func(p Position) bool { return p == shore }
	if _, err := findPowerPath(t.Context(), fixed, target, 0, 22.5, 10.5, available, point); err == nil {
		t.Fatal("原20米候选不应飞越测试水面")
	}
	path, err := findPowerPathWithRadii(t.Context(), fixed, target, 0, 22.5, 10.5, available, point, []float64{22.25, 21, 20, 15, 10, 6, 4.5})
	if err != nil || len(path) != 1 || path[0].position != shore || powerGridDistanceSquared(origin, path[0].point) > 22.5*22.5 || powerGridDistanceSquared(target, path[0].point) > 10.5*10.5 {
		t.Fatalf("新岸位未按原版连接/覆盖：%+v %v", path, err)
	}
	if _, err := findPowerPathWithRadii(t.Context(), fixed, target, 0, 20, 10.5, available, point, []float64{22.25, 21}); err != nil {
		t.Fatal("已连接旧杆仍按其原版长度接电", err)
	}
	fixed[0].connect = 20
	if _, err := findPowerPathWithRadii(t.Context(), fixed, target, 0, 20, 10.5, available, point, []float64{22.25, 21}); err == nil {
		t.Fatal("补搜步幅不应放宽旧杆和新杆的连接距离")
	}
}
