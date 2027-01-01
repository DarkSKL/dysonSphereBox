package industryworkspace

// 文件职责：核对订单私有施工复用、缓存键与严格分图。
// 使用：复用核验回归；边界：跨订单只读取已提交回执。

import (
	"context"
	"slices"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// TestConstructionTaskPendingReuseSharesVerifiedParts 覆盖分图原文、取消、命中来源和提交隔离。
func TestConstructionTaskPendingReuseSharesVerifiedParts(t *testing.T) {
	doc := sheetTestDocument(sheetTestBuilding(0, 2201, 44))
	doc.Reform = &blueprint.ReformData{Rects: []blueprint.ReformRect{{W: 6, H: 1, Data: 224}}}
	code := sheetTestCode(t, doc)
	built := planet.ProductionResult{Result: planet.Result{Blueprint: code, BuildingCount: 1, FoundationCells: 6, ItemCounts: map[int16]int{2201: 1}}}
	built.Actual.LocalFreight = []quant.ItemRate{{ItemID: 1803, RatePerMinute: 17.4}}
	built.Actual.FuelFeedMW = 4.32
	parts, err := splitConstructionBlueprintAt(t.Context(), code, 1, 4, &built.Anchor.Latitude)
	if err != nil || len(parts) != 3 {
		t.Fatalf("分图测试输入未产生预期的三张图：%v", err)
	}
	key := constructionKey{7}
	session := &ConstructionSession{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, task := WithConstructionTask(ctx, session)
	_, other := WithConstructionTask(t.Context(), session)
	task.remember(ctx, key, verifiedConstruction{layout: built, parts: parts})
	entry := task.pending.load(key, false)
	if len(entry.codes) != len(parts) || slices.Contains(entry.codes, code) || entry.bytes != len(entry.encoded)+len(parts[0].Code)+len(parts[1].Code)+len(parts[2].Code) {
		t.Fatal("分图缓存必须只保存交付文本，其体积计入缓存上限")
	}
	if _, ok := other.load(t.Context(), key, false); ok {
		t.Fatal("任务已核验的私有回执提前发布")
	}
	got, ok := task.load(ctx, key, false)
	if !ok || !slices.Equal(got.parts, parts) || task.LocalHits() != 1 || task.Hits() != 0 {
		t.Fatal("未保留本订单原分图，或命中计数记入错误来源")
	}
	if !slices.Equal(got.layout.Actual.LocalFreight, built.Actual.LocalFreight) || got.layout.Actual.FuelFeedMW != built.Actual.FuelFeedMW {
		t.Fatal("本单重放丢失本地配送及燃料辅机的实测用电凭证")
	}
	for _, part := range got.parts {
		sheetTestDecode(t, part)
	}
	got.parts[0].Code = "改写的副本"
	got.layout.ItemCounts[2201] = 100
	got.layout.Actual.LocalFreight[0].RatePerMinute++
	got, ok = task.load(ctx, key, false)
	if !ok || !slices.Equal(got.parts, parts) || got.layout.ItemCounts[2201] != 1 ||
		!slices.Equal(got.layout.Actual.LocalFreight, built.Actual.LocalFreight) {
		t.Fatal("读取方可改写原回执")
	}
	_, cancelled := WithConstructionTask(ctx, session)
	cancelled.remember(ctx, constructionKey{9}, verifiedConstruction{layout: built, parts: parts})
	task.Commit(ctx)
	got, ok = other.load(t.Context(), key, false)
	if !ok || !slices.Equal(got.parts, parts) || other.Hits() != 1 || other.LocalHits() != 0 {
		t.Fatal("另一订单未从共享会话使用同一分图")
	}
	if !slices.Equal(got.layout.Actual.LocalFreight, built.Actual.LocalFreight) || got.layout.Actual.FuelFeedMW != built.Actual.FuelFeedMW {
		t.Fatal("共享会话重放丢失本地配送及燃料辅机的实测用电凭证")
	}
	cancel()
	if _, ok := cancelled.load(ctx, constructionKey{9}, false); ok {
		t.Fatal("取消后仍读取私有回执")
	}
	cancelled.Commit(ctx)
	if _, ok := other.load(t.Context(), constructionKey{9}, false); ok {
		t.Fatal("取消订单的回执被发布")
	}
}

// TestConstructionReaderRequiresMiningWitness 用真实固矿蓝图核验凭证升级、命中归属及跨档发货重放。
func TestConstructionReaderRequiresMiningWitness(t *testing.T) {
	ctx := t.Context()
	dry, depth := int64(0), 0.
	selection := Selection{SnapshotID: "原版矿区", Tick: 123}
	input := planet.ProductionRequest{
		Plan: industryplan.PlanetPlan{PlanetID: 101, Power: &industryplan.PowerPlan{ExternalGridMW: 100},
			Mines: []industryplan.Mine{{ItemID: 1001, FacilityID: 2301, Kind: "solid", SpeedMultiplier: 3, RatePerMinute: 60}}},
		Resources: saveanalysis.PlanetResourceDetail{SHA256: selection.SnapshotID, Tick: selection.Tick,
			Planet: saveanalysis.PlanetResourceSummary{PlanetID: 101}, Terrain: saveanalysis.PlanetTerrain{WaterItemID: &dry, WaterHeight: &depth},
			Veins: []saveanalysis.PlanetVein{{ID: 1, ItemID: 1001, VeinType: 1, Amount: 5000, Position: galaxy.Vector{Z: -200}}}},
		Options: planet.ProductionOptions{MaximizeMiningOutput: true, MiningStationLimit: 4},
	}
	built, err := planet.Generate(planet.WithMiningWitness(ctx, nil), input)
	if err != nil || len(built.Mining) < 2 || built.MiningWitness() == nil {
		t.Fatalf("未得到真实扩采凭证：%v，矿机 %d", err, len(built.Mining))
	}
	key, ok := siteConstructionKey(ctx, selection, input, constructionLimits{})
	if !ok {
		t.Fatal("无法建立冻结矿区键")
	}
	result := verifiedConstruction{layout: built, parts: []ConstructionPart{{Code: built.Blueprint, Kind: "whole", Buildings: built.BuildingCount}}}
	session := &ConstructionSession{}
	_, old := WithConstructionTask(ctx, session)
	old.remember(ctx, key, result)
	old.Commit(ctx)
	weakSize := session.committed.load(key, false).bytes
	_, cold := WithConstructionTask(ctx, session)
	cold.remember(ctx, key, result)
	if _, ok := cold.load(ctx, key, true); ok || cold.Hits() != 0 || cold.LocalHits() != 0 {
		t.Fatal("无凭证的待提交及跨单条目不能计入扩产命中")
	}
	_, ordinary := WithConstructionTask(ctx, session)
	if got, ok := ordinary.load(ctx, key, false); !ok || got.witness != nil || ordinary.Hits() != 1 {
		t.Fatal("普通订单仍可读取无凭证的已验证回执")
	}
	result.witness = built.MiningWitness()
	cold.remember(ctx, key, result)
	if got, ok := cold.load(ctx, key, true); !ok || got.witness != result.witness || cold.LocalHits() != 1 || cold.Hits() != 0 {
		t.Fatal("真实凭证未升级本次订单的缓存")
	}
	if _, ok := ordinary.load(ctx, key, true); ok {
		t.Fatal("私有矿区凭证未提交却能跨单读取")
	}
	cold.Commit(ctx)
	witnessBytes := result.witness.RetainedBytes()
	if witnessBytes <= 0 || session.committed.load(key, true).bytes != weakSize+witnessBytes {
		t.Fatal("跨单升级未将矿区凭证计入缓存配额")
	}
	_, hot := WithConstructionTask(ctx, session)
	// 本单较弱的回执不能屏蔽已提交的完整矿区凭证。
	result.witness = nil
	hot.remember(ctx, key, result)
	got, ok := hot.load(ctx, key, true)
	if !ok || got.witness != built.MiningWitness() || got.layout.Blueprint != built.Blueprint || hot.Hits() != 1 || hot.LocalHits() != 0 {
		t.Fatal("未从已提交回执完整恢复可继续使用的矿区")
	}
	newRate := built.Mining[0].RatePerMinute + 1
	input.Plan.Mines[0].RatePerMinute = newRate
	input.Plan.Ports = []industryplan.Port{{ItemID: 1001, Kind: "export", RatePerMinute: newRate}}
	input.Options.MaximizeMiningOutput = false
	replayed, err := planet.Generate(planet.WithMiningWitness(ctx, got.witness), input)
	if err != nil || len(replayed.Mining) != 2 || replayed.Mining[1].Position != built.Mining[1].Position ||
		!slices.Equal(replayed.Mining[1].VeinIDs, built.Mining[1].VeinIDs) {
		t.Fatalf("读取的凭证未保留可扩产的原版矿路：%v", err)
	}
	firstDoc, err := blueprint.Decode(got.layout.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	afterDoc, err := blueprint.Decode(replayed.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	if firstDoc.Buildings[built.Mining[0].BuildingIndex+1].Parameters[2] != 0 ||
		afterDoc.Buildings[replayed.Mining[0].BuildingIndex+1].Parameters[2] != 1 {
		t.Fatal("新出口参数没有从原本的只读接驳隔离")
	}
}

// TestConstructionKeyLocalContract 验证同一真实施工的键稳定，来源身份、控制策略与科技上限仍严格隔离。
func TestConstructionKeyLocalContract(t *testing.T) {
	ctx := t.Context()
	plan, err := quant.Solve(ctx, quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 30}}})
	if err != nil {
		t.Fatal(err)
	}
	dry := int64(0)
	depth := 0.
	selection := Selection{SnapshotID: "冻结快照", Tick: 23}
	input := planet.ProductionRequest{
		Plan: industryplan.PlanetPlan{PlanetID: 101, Plan: plan, Ports: []industryplan.Port{
			{ItemID: 1001, Kind: "import", RatePerMinute: 30, PeerPlanetID: 102},
			{ItemID: 1101, Kind: "delivery", RatePerMinute: 30},
		}},
		Resources: saveanalysis.PlanetResourceDetail{SHA256: selection.SnapshotID, Tick: selection.Tick,
			Planet:  saveanalysis.PlanetResourceSummary{PlanetID: 101},
			Terrain: saveanalysis.PlanetTerrain{WaterItemID: &dry, WaterHeight: &depth}},
		Options: planet.ProductionOptions{Profile: "low"},
	}
	limits := constructionLimits{Enabled: true, MaxBuildings: 1000}
	original, ok := siteConstructionKey(ctx, selection, input, limits)
	if !ok {
		t.Fatal("原施工合同无法建立缓存键")
	}
	first, err := planet.Generate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Plan.Plan.PlanID += "-重发"
	distinct, ok := siteConstructionKey(ctx, selection, input, limits)
	if !ok || original == distinct {
		t.Fatal("应保留本星量化来源身份")
	}
	second, err := planet.Generate(ctx, input)
	if err != nil || first.Blueprint != second.Blueprint || first.Anchor != second.Anchor ||
		industryplan.CheckSiteWitness(input.Plan, second.Actual) != nil {
		t.Fatalf("来源标签改变了实际出图或合同：%v", err)
	}
	changedLimits := limits
	changedLimits.MaxBuildings--
	input.Plan.Plan.PlanID = plan.PlanID
	if key, _ := siteConstructionKey(ctx, selection, input, changedLimits); key == original {
		t.Fatal("改变技术的分图限制未隔离")
	}
	controlled := search.WithControl(ctx, search.New(time.Minute, nil))
	if key, _ := siteConstructionKey(controlled, selection, input, limits); key == original {
		t.Fatal("主动暂停控制改变工厂搜索策略，必须分开核验")
	}
	input.Plan.Ports[0].RatePerMinute += 1
	if key, _ := siteConstructionKey(ctx, selection, input, limits); key == original {
		t.Fatal("施工物料合同改变时沿用缓存键")
	}
}

// TestConstructionKeyDistinguishesWarehousePacking 职责：保护共塔和分塔的实物边界。
// 使用：同星同货量的施工缓存回归；边界：只切换集中仓是否可把货物分槽共塔。
func TestConstructionKeyDistinguishesWarehousePacking(t *testing.T) {
	ctx := t.Context()
	dry, level := int64(0), 0.
	selection := Selection{SnapshotID: "冻结仓星", Tick: 23}
	input := planet.ProductionRequest{
		Plan: industryplan.PlanetPlan{PlanetID: 101, Ports: []industryplan.Port{
			{ItemID: 1114, Kind: "import", RatePerMinute: 100, PeerPlanetID: 102},
			{ItemID: 1114, Kind: "storage", RatePerMinute: 100, StorageItems: 6000},
			{ItemID: 1122, Kind: "import", RatePerMinute: 50, PeerPlanetID: 103},
			{ItemID: 1122, Kind: "storage", RatePerMinute: 50, StorageItems: 3000},
		}},
		Resources: saveanalysis.PlanetResourceDetail{SHA256: selection.SnapshotID, Tick: selection.Tick,
			Planet:  saveanalysis.PlanetResourceSummary{PlanetID: 101},
			Terrain: saveanalysis.PlanetTerrain{WaterItemID: &dry, WaterHeight: &level}},
	}
	separate, separateOK := siteConstructionKey(ctx, selection, input, constructionLimits{})
	before, err := planet.Generate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Plan.PackStorage = true
	packed, packedOK := siteConstructionKey(ctx, selection, input, constructionLimits{})
	after, err := planet.Generate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if before.StationCount != 2 || after.StationCount != 1 ||
		industryplan.CheckSiteWitness(input.Plan, before.Actual) != nil || industryplan.CheckSiteWitness(input.Plan, after.Actual) != nil {
		t.Fatalf("同一仓储货单应对应不同实物：分塔 %d，共塔 %d", before.StationCount, after.StationCount)
	}
	if !separateOK || !packedOK || separate == packed {
		t.Fatal("共塔和分塔虽均满足吞吐与库存，仍不得复用同一份蓝图")
	}
}
