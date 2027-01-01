package planet

// 职责：核对后一档能使用上一档追加矿机，及合同变化仍须重算；使用：矿区回放回归；边界：夹具不运行整单。

import (
	"context"
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
)

// multiBeltWitnessFixture 构造三条可各自连续追踪的带，塔沿用真实参数格式且给另一个编号空间留余量。
func multiBeltWitnessFixture() ([]Object, []veinPoint, MiningCoverage) {
	const item, minerIndex, towerIndex = 1001, 10, 11
	miner := Object{Building: blueprint.Building{Index: minerIndex, ItemID: 2316, ModelIndex: 256, Yaw: 90, Yaw2: 90, InputObjIdx: -1, OutputObjIdx: -1, Parameters: make([]int32, 2048)}, Item: item}
	tower := stationObject(towerIndex, Position{Longitude: .2}, item, 1, 0, false)
	tower.Building.Yaw, tower.Building.Yaw2 = 90, 90
	slots := [...]int{4, 5, 3}
	layout := []Object{miner, tower}
	for source, slot := range slots {
		layout[0].Building.Parameters[192+source*4], layout[0].Building.Parameters[193+source*4] = 1, 1
		i := int32(minerIndex + len(layout))
		start, end := Position{Longitude: .05, Latitude: float64(source) * .01}, Position{Longitude: .07, Latitude: float64(source) * .01}
		layout = append(layout,
			Object{Building: blueprint.Building{Index: i, ItemID: 2001, ModelIndex: 35, InputObjIdx: minerIndex, InputFromSlot: int8(source), OutputObjIdx: i + 1}, First: start, Second: start},
			Object{Building: blueprint.Building{Index: i + 1, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: towerIndex, OutputToSlot: int8(slot)}, First: end, Second: end})
		layout[1].Building.Parameters[192+slot*4] = 2
	}
	points := make([]veinPoint, 12)
	row := MiningCoverage{ItemID: item, FacilityID: 2316, RatePerMinute: 1080}
	for i := range points {
		x, y := -8.0-float64(i%4), -1.0+float64(i/4)
		v := placement.Vector{x, y, -math.Sqrt(200*200 - x*x - y*y)}
		points[i] = veinPoint{id: int64(i + 1), item: item, kind: 1, v: v, colliderCenter: v, colliderRadius: .3}
		row.VeinIDs = append(row.VeinIDs, points[i].id)
	}
	return layout, points, row
}

// TestMiningWitnessCapturesAndReplaysAllBelts 核对完整多带、360×3 速率、塔输入以及改变编号和新合同后旧凭证不变。
func TestMiningWitnessCapturesAndReplaysAllBelts(t *testing.T) {
	input := miningPartialInput(1080)
	input.Resources.SHA256 = "multi-belt-fixture"
	input.Plan.Mines[0].FacilityID = 2316
	input.Plan.Mines[0].SpeedMultiplier = 1.5
	input.Options.Setting.BeltLv = 1
	input.Options.multiBeltMining = true
	layout, points, row := multiBeltWitnessFixture()
	req := Request{PlanetID: input.Plan.PlanetID, TerrainKnown: true}
	req.Objects = append(copyMineObjects(layout), Object{Building: blueprint.Building{Index: 18, ItemID: 2302, InputObjIdx: -1, OutputObjIdx: -1}})
	witness := captureMiningWitness(WithMiningWitness(t.Context(), nil), input, req, []MiningCoverage{row})
	if witness == nil {
		t.Fatal("三条带未构成凭证")
	}
	mine := input.Plan.Mines[0]
	key := miningWitnessKeyFor(mine)
	if route := witness.routes[key][0]; len(route.objects) != len(layout) || route.rate != 1080 {
		t.Fatalf("凭证漏带或误计附属实体：%d，%g", len(route.objects), route.rate)
	}
	ctx := WithMiningWitness(t.Context(), witness)
	trial := Request{PlanetID: req.PlanetID, TerrainKnown: true}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	neighbors := witnessMiningNeighborhoods(points, input.Plan.Mines, catalog)
	surface := newMinerSurface(trial, catalog)
	surface.nextIndex = 50
	replay := startMiningWitness(ctx, input)
	if replay == nil {
		t.Fatal("同合同未接受多带凭证")
	}
	replayLayout, ids, rate, err := replay.take(ctx, &trial, input, mine, points, neighbors, surface, catalog, true)
	if err != nil || len(ids) != 12 || rate != 1080 || len(replayLayout) != len(layout) {
		t.Fatalf("多带回放：%v，矿点 %d，带容量 %g，实体 %d", err, len(ids), rate, len(replayLayout))
	}
	tower := replayLayout[1].Building
	if tower.Index != 51 || tower.Yaw != 90 || tower.Parameters[2] != 1 {
		t.Fatalf("塔的朝向、编号或远端供给错误：%+v", tower)
	}
	for i := range 3 {
		first, last := replayLayout[2+i*2].Building, replayLayout[3+i*2].Building
		if first.InputObjIdx != 50 || first.InputFromSlot != int8(i) || first.OutputObjIdx != last.Index || last.OutputObjIdx != 51 || tower.Parameters[192+int(last.OutputToSlot)*4] != 2 {
			t.Fatalf("带 %d 的矿机槽、输送链或塔入口丢失", i)
		}
	}
	if witness.routes[key][0].objects[1].Building.Parameters[2] != 0 {
		t.Fatal("回放改写了之前的塔供给参数")
	}
	input.Options.multiBeltMining = false
	if startMiningWitness(ctx, input) != nil {
		t.Fatal("关闭大矿机多带后复用了旧凭证")
	}
}

// TestMiningWitnessRejectsIncompleteIndependentBelts 拒绝残带、重复输入输出和伪造高于矿点能力的凭证。
func TestMiningWitnessRejectsIncompleteIndependentBelts(t *testing.T) {
	input := miningPartialInput(1080)
	input.Resources.SHA256 = "invalid-belt-fixture"
	input.Plan.Mines[0].FacilityID = 2316
	input.Plan.Mines[0].SpeedMultiplier = 1.5
	input.Options.multiBeltMining = true
	layout, _, row := multiBeltWitnessFixture()
	broken := []struct {
		name  string
		alter func([]Object, *MiningCoverage) []Object
	}{
		{"重复矿机槽", func(o []Object, _ *MiningCoverage) []Object {
			o[4].Building.InputFromSlot = o[2].Building.InputFromSlot
			return o
		}},
		{"重复塔槽", func(o []Object, _ *MiningCoverage) []Object {
			o[5].Building.OutputToSlot = o[3].Building.OutputToSlot
			return o
		}},
		{"最后一段未接塔", func(o []Object, _ *MiningCoverage) []Object { o[7].Building.OutputObjIdx = -1; return o }},
		{"漏掉塔的输入", func(o []Object, _ *MiningCoverage) []Object { return o[:6] }},
		{"矿口未启用", func(o []Object, _ *MiningCoverage) []Object { o[0].Building.Parameters[192] = 0; return o }},
		{"超出开采能力", func(o []Object, r *MiningCoverage) []Object { r.VeinIDs = r.VeinIDs[:8]; return o }},
	}
	for _, tc := range broken {
		t.Run(tc.name, func(t *testing.T) {
			coverage := row
			req := Request{Objects: tc.alter(copyMineObjects(layout), &coverage)}
			if captureMiningWitness(WithMiningWitness(t.Context(), nil), input, req, []MiningCoverage{coverage}) != nil {
				t.Fatal("错误带路被保存为有效凭证")
			}
		})
	}
}

// TestMiningWitnessCapturesGeneratedSideBelts 对拍真实大矿机侧带生成与凭证读取，不依赖人工排列的短路线。
func TestMiningWitnessCapturesGeneratedSideBelts(t *testing.T) {
	input := miningPartialInput(1080)
	input.Resources.SHA256 = "generated-multi-belt-fixture"
	input.Plan.Mines[0].FacilityID = 2316
	input.Plan.Mines[0].SpeedMultiplier = 1.5
	input.Options.Setting.BeltLv = 1
	input.Options.multiBeltMining = true
	fixture, _, row := multiBeltWitnessFixture()
	miner := fixture[0]
	clear(miner.Building.Parameters)
	miner.Building.Parameters[196], miner.Building.Parameters[197] = 1, 1
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	step, err := geometry.PasteLongitudeStep32(0, geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	var empty obstacleIndex
	req := Request{}
	base, capacity := req.minerTransport(miner, input.Options, empty, empty, catalog, false, 90, float64(step))
	if capacity != 360 {
		t.Fatal("中心黄带未生成")
	}
	req.Objects, _ = req.addMinerSideBelts(base, empty, empty, catalog, row.RatePerMinute, capacity)
	witness := captureMiningWitness(WithMiningWitness(t.Context(), nil), input, req, []MiningCoverage{row})
	if witness == nil || len(witness.routes[miningWitnessKeyFor(input.Plan.Mines[0])][0].objects) != len(req.Objects) {
		t.Fatal("凭证遗漏了真实生成的侧带")
	}
}

// TestMiningWitnessUsesExtraMiner 验证旧本地塔承担新出口，未覆盖需求执行原选址。
func TestMiningWitnessUsesExtraMiner(t *testing.T) {
	input := miningPartialInput(60)
	input.Resources.SHA256 = "fixture"
	input.Resources.Tick = 123
	input.Plan.Power = &industryplan.PowerPlan{ExternalGridMW: 100}
	input.Options.MaximizeMiningOutput = true
	input.Options.MiningStationLimit = 4
	base, err := Generate(WithMiningWitness(t.Context(), nil), input)
	if err != nil || len(base.Mining) < 2 || base.MiningWitness() == nil {
		t.Fatalf("基础单未保留扩采实体：%v，矿机 %d", err, len(base.Mining))
	}
	witness := base.MiningWitness()
	key := miningWitnessKeyFor(input.Plan.Mines[0])
	two := witness.routes[key]
	if len(two) < 2 || two[0].objects[1].Building.Parameters[2] != 0 {
		t.Fatal("基础单缺少原本地供给塔")
	}
	newRate := two[0].rate + 1
	input.Plan.Mines[0].RatePerMinute = newRate
	input.Plan.Ports = []industryplan.Port{{ItemID: key.item, Kind: "export", RatePerMinute: newRate}}
	input.Options.MaximizeMiningOutput = false
	ctx := WithMiningWitness(t.Context(), witness)
	applied := false
	load, err := SurveySourceLoad(context.WithValue(ctx, miningWitnessUsedKey{}, &applied), input)
	if err != nil || !applied || load.towers != 2 {
		t.Fatalf("预检没有使用上一档追加矿机：%v, used=%t, load=%+v", err, applied, load)
	}
	result, err := Generate(ctx, input)
	if err != nil || len(result.Mining) != 2 {
		t.Fatalf("完整施工未复用矿区：%v，矿机=%d", err, len(result.Mining))
	}
	if !reflect.DeepEqual(result.Mining[1].VeinIDs, two[1].veins) || result.Mining[1].Position != two[1].objects[0].First {
		t.Fatal("没有使用上一档实际追加矿机")
	}
	doc, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, mine := range result.Mining {
		tower := doc.Buildings[mine.BuildingIndex+1]
		if tower.ItemID != 2104 || tower.Parameters[2] != 1 {
			t.Fatal("真实蓝图没有按新合同设置远程出口")
		}
	}
	if two[0].objects[1].Building.Parameters[2] != 0 {
		t.Fatal("重放改写了原凭证")
	}
	input.Plan.Mines[0].RatePerMinute = 1e6
	if startMiningWitness(ctx, input) != nil {
		t.Fatal("证明不足仍进入回放")
	}
	_, a := SurveySourceLoad(ctx, input)
	_, b := SurveySourceLoad(t.Context(), input)
	if a == nil || b == nil || a.Error() != b.Error() {
		t.Fatalf("缺矿回退和原合同不同：%v / %v", a, b)
	}
}
