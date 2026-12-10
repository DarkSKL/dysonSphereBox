package industryplan

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestDrySeedSupplyUsesOnlyVerifiedMines 当矿区尚未全部通过时，旱星首选只接收有回执的矿，不污染完整分工。
func TestDrySeedSupplyUsesOnlyVerifiedMines(t *testing.T) {
	book := Result{Planets: []PlanetPlan{
		{PlanetID: 1, Mines: []Mine{{ItemID: 1006, RatePerMinute: 600}}},
		{PlanetID: 2, Mines: []Mine{{ItemID: 1006, RatePerMinute: 900}}},
	}}
	batch := &siteFeedbackBatch{first: &SourcePlacementError{ItemID: 1006, Err: errors.New("第二颗矿星未通过")},
		surveyedMining: map[int]map[int64]float64{1006: {1: 600}}}
	if got, ok := drySeedSupply(book, batch, true); !ok || len(got[1006]) != 1 || got[1006][1] != 600 {
		t.Fatalf("未验矿区进入了分配依据：%v", got)
	}
	if _, ok := drySeedSupply(book, batch, false); ok {
		t.Fatal("要求完整预检的分工使用了部分矿区")
	}
	if got, ok := drySeedSupply(book, nil, false); !ok || got[1006][2] != 900 {
		t.Fatal("全批通过后应保留全部已核矿区")
	}
	if _, ok := drySeedSupply(book, context.Canceled, true); ok {
		t.Fatal("取消的调查仍触发了分工")
	}
}

// TestDryConstructionAddsOnlyNearestVacantSibling 验证优先复用干星，只补足最邻近的空旱星。
func TestDryConstructionAddsOnlyNearestVacantSibling(t *testing.T) {

	plan := quant.Result{Dataset: "Vanilla", MachineCount: 2048, FlowGraph: &quant.FlowGraph{}}
	for range 64 {
		plan.Productions = append(plan.Productions, quant.Production{RecipeID: 1, MachineID: 2302, MachineCount: 32})
	}
	seed := evaluated{policy: assignment{center: 1}, result: Result{Plan: plan, CenterPlanetID: 1,
		Planets: []PlanetPlan{{PlanetID: 1, Plan: plan, Mines: []Mine{{ItemID: 1000}}}, {PlanetID: 2}, {PlanetID: 3}}}}
	ref := seed.result
	ref.Planets = []PlanetPlan{{PlanetID: 1, Plan: quant.Result{MachineCount: 1024}}, {PlanetID: 2, Plan: quant.Result{MachineCount: 1024}}, {PlanetID: 3}}
	planets := map[int64]Planet{
		1: {ID: 1, StarID: 1, Buildable: true},
		2: {ID: 2, StarID: 1, Buildable: true, DrySurface: true, Position: [3]float64{20}},
		3: {ID: 3, StarID: 2, Buildable: true},
		4: {ID: 4, StarID: 1, Buildable: true, DrySurface: true, Position: [3]float64{10}},
		5: {ID: 5, StarID: 2, Buildable: true, DrySurface: true, Position: [3]float64{1}},
		6: {ID: 6, StarID: 1, Buildable: true, DrySurface: true, HasFactory: true, Position: [3]float64{1}},
		7: {ID: 7, StarID: 1, Buildable: true, DrySurface: true, Position: [3]float64{30}},
	}
	world := World{FactoryLandShare: func(context.Context, int64) (float64, bool) { return 0, false }}
	req := Request{Preference: "construction", ConstructionBeltLevel: 1, ConstructionInserterLevel: 1}
	sites := []int64{1, 2, 3, 4, 5, 6, 7}
	policy, added, ok := dryConstructionSeed(t.Context(), seed, ref, planets, sites, world, req)
	if !ok || added != 1 || !reflect.DeepEqual(policy.dryFactoryHosts, []int64{2, 4}) || len(policy.moves) != 64 || len(seed.policy.moves) != 0 {
		t.Fatalf("旱星承接分工不符，成功 %v，新增 %d，主机 %v，分工数 %d", ok, added, policy.dryFactoryHosts, len(policy.moves))
	}
	for _, id := range policy.moves {
		if id != 2 && id != 4 {
			t.Fatalf("制造去了不合格的星球 %d", id)
		}
	}
	req.CenterPlanetID = 1
	if _, _, ok := dryConstructionSeed(t.Context(), seed, ref, planets, sites, world, req); ok {
		t.Fatal("显式指定施工中心时仍启动备选")
	}
}

func TestDryConstructionAllowsQualifiedFreightAndRejectsUnfunded(t *testing.T) {

	before := Result{Status: "ready", AchievedTargets: []quant.Target{{ItemID: 6006, RatePerMinute: 2000}}, Planets: []PlanetPlan{{Plan: quant.Result{MachineCount: 1000}}}, Routes: []Route{{VesselLoad: 100, VesselPowerMW: 100, WarperRatePerMinute: 100}}}
	after := before
	after.Routes = []Route{{VesselLoad: 120, VesselPowerMW: 120, WarperRatePerMinute: 120}}
	if !acceptableDryConstruction(before, after, 0) {
		t.Fatal("拒绝原需求下有界的航运调整")
	}
	after.Routes[0].VesselLoad = 127
	if !acceptableDryConstruction(before, after, 0) {
		t.Fatal("施工候选的实际矿源缺口校验不应用运输代价替代")
	}
	after.Routes[0].VesselLoad = 100
	after.External = []External{{ItemID: 1007, Kind: "resource-shortfall", RatePerMinute: 1}}
	if acceptableDryConstruction(before, after, 0) {
		t.Fatal("把新增矿源缺口转嫁给玩家")
	}
}

// TestBalancedDryConstructionSpreadsOneLargeDryFactory 验证已经在旱星上的过载厂也能分担，原始合同保留全部机组。
func TestBalancedDryConstructionSpreadsOneLargeDryFactory(t *testing.T) {
	plan := quant.Result{Dataset: "Vanilla", MachineCount: 2048, FlowGraph: &quant.FlowGraph{}}
	for range 64 {
		plan.Productions = append(plan.Productions, quant.Production{RecipeID: 1, MachineID: 2302, MachineCount: 32})
	}
	ids := []int64{101, 102, 103, 104}
	sites := []PlanetPlan{{PlanetID: ids[0], Plan: plan, BlockIDs: productionBlockIDs(plan.Productions)}}
	planets := map[int64]Planet{}
	for i, id := range ids {
		planets[id] = Planet{ID: id, StarID: 1, DrySurface: true, Buildable: true}
		if i > 0 {
			sites = append(sites, PlanetPlan{PlanetID: id})
		}
	}
	seed := evaluated{policy: assignment{center: ids[0]}, result: Result{CenterPlanetID: ids[0], Plan: plan, Planets: sites}}
	world := World{FactoryLandShare: func(context.Context, int64) (float64, bool) { return 1, true }}
	req := Request{Preference: "construction", ConstructionBeltLevel: 1, ConstructionInserterLevel: 1}
	next, added, ok := dryFactorySeed(t.Context(), seed, seed.result, planets, ids, world, req, balanceDryFactories)
	used := map[int64]int{}
	for _, block := range sites[0].BlockIDs {
		used[next.moves[block]]++
	}
	if !ok || added != 0 || len(used) != len(ids) || used[0] != 0 || len(seed.policy.moves) != 0 {
		t.Fatalf("未将制造分担到已有旱星，新增 %d，分工 %v", added, used)
	}
	for _, blocks := range used {
		if blocks*32 > 2*dryFactoryTargetUnits {
			t.Fatalf("工地仍集中过多设备 %v", used)
		}
	}
	// 同系只有三处现有工地。就近扩展才可使用第四颗空旱星，原分工仍可独立恢复。
	seed.result.Planets = sites[:3]
	fourth := planets[104]
	fourth.StarID = 2
	planets[104] = fourth
	local, added, ok := dryFactorySeed(t.Context(), seed, seed.result, planets, ids, world, req, balanceDryFactories)
	if !ok || added != 0 || len(local.dryFactoryHosts) != 3 {
		t.Fatalf("同系方案错误地纳入邻系工地：%v", local.dryFactoryHosts)
	}
	wide, added, ok := dryFactorySeed(t.Context(), seed, seed.result, planets, ids, world, req, balanceNearbyFactories)
	if !ok || added != 1 || len(wide.dryFactoryHosts) != 4 || len(local.dryFactoryHosts) != 3 {
		t.Fatalf("邻系派工未保留两个独立候选：%v，%v", local.dryFactoryHosts, wide.dryFactoryHosts)
	}
}

// TestBalancedConstructionIncludesNewSource 区分真实新增的配套采集星、额外工厂及未兑现的外供，同时要求最大工地确实缩小。
func TestBalancedConstructionIncludesNewSource(t *testing.T) {
	before := Result{Status: "ready", Planets: []PlanetPlan{{PlanetID: 1, Plan: quant.Result{MachineCount: 1000}}}}
	after := Result{Status: "ready", Planets: []PlanetPlan{
		{PlanetID: 1, Plan: quant.Result{MachineCount: 500}}, {PlanetID: 2, Plan: quant.Result{MachineCount: 500}},
		{PlanetID: 3, Mines: []Mine{{ItemID: 1006, RatePerMinute: 360}}},
	}}
	if !acceptableBalancedConstruction(before, after, 1, []int64{1, 2}, true) || acceptableDryConstruction(before, after, 1) {
		t.Fatal("配套采集星未按实算分工处理")
	}
	after.Planets[2].Plan.Productions = []quant.Production{{MachineCount: 1}}
	if acceptableBalancedConstruction(before, after, 1, []int64{1, 2}, true) {
		t.Fatal("采集星运行了分担合同以外的制造")
	}
	after.Planets[2].Plan.Productions = nil
	after.External = []External{{ItemID: 1006, RatePerMinute: 360, Kind: "resource-shortfall"}}
	if acceptableBalancedConstruction(before, after, 1, []int64{1, 2}, true) {
		t.Fatal("候选增加了无供货方的煤")
	}
}

// TestBalancedConstructionWithDedicatedWarehouse 复现均摊制造后另选单仓星的分工，保留矿区预检及仓储端口要求。
func TestBalancedConstructionWithDedicatedWarehouse(t *testing.T) {
	before := Result{Status: "conditional", Planets: []PlanetPlan{{PlanetID: 1, Plan: quant.Result{MachineCount: 1000}}}}
	after := Result{Status: "conditional", autoWarehouseID: 3, StoragePlanetID: 3, Planets: []PlanetPlan{
		{PlanetID: 1, Plan: quant.Result{MachineCount: 500}}, {PlanetID: 2, Plan: quant.Result{MachineCount: 500}},
		{PlanetID: 3, PackStorage: true, Ports: []Port{{Kind: "storage", ItemID: 1122, StorageItems: 6000, RatePerMinute: 100}}},
	}}
	hosts := []int64{1, 2}
	if !acceptableBalancedConstruction(before, after, 1, hosts, true) || acceptableBalancedConstruction(before, after, 1, hosts, false) {
		t.Fatal("原矿区通过预检后应能尝试带独立集中仓的均摊工地")
	}
	after.Planets[2].Ports = nil
	if acceptableBalancedConstruction(before, after, 1, hosts, true) {
		t.Fatal("没有收货合同的空星被算作仓星")
	}
}
