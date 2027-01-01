package planet

// 职责：回归同任务制造落位复用；使用：真实制造和严格编解码路径；边界：复用实体仍使用本次实际端口合同。

import (
	"math"
	"reflect"
	"sync"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
)

// TestManufacturingPlacementReplaysCurrentContract 职责：核对重复制造合同与外运变化；使用：同星复用回归；边界：占地、搜索档和电力分支变化须失效，实体变更不得写回缓存。
func TestManufacturingPlacementReplaysCurrentContract(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	plan := moduleRegionTestPlan(t, ctx, 60)
	needPower := true
	input := ProductionRequest{
		Plan:      industryplan.PlanetPlan{PlanetID: 101, Plan: plan},
		Resources: saveanalysis.PlanetResourceDetail{SHA256: "snapshot"},
		Options:   ProductionOptions{Setting: build.Setting{NeedPower: &needPower, BeltLv: 2, InserterLv: 3}},
	}
	for _, raw := range plan.RawInputs {
		input.Plan.Ports = append(input.Plan.Ports, industryplan.Port{ItemID: raw.ItemID, Kind: "external", RatePerMinute: raw.RatePerMinute})
	}
	for _, target := range plan.Targets {
		input.Plan.Ports = append(input.Plan.Ports, industryplan.Port{ItemID: target.ItemID, Kind: "export", PeerPlanetID: 102, RatePerMinute: target.RatePerMinute})
	}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	assemble := func(in ProductionRequest) (Request, industryplan.PlanetActual) {
		t.Helper()
		in.Options.subdivision = &moduleSubdivision{}
		req := Request{PlanetID: in.Plan.PlanetID, Name: "制造落位核验"}
		actual := industryplan.PlanetActual{}
		if err := appendManufacturing(ctx, &req, in, &actual, catalog); err != nil {
			t.Fatal(err)
		}
		return req, actual
	}
	first, _ := assemble(input)
	input.Plan.Ports[len(input.Plan.Ports)-1].PeerPlanetID = 103
	second, actual := assemble(input)
	if !reflect.DeepEqual(first.Objects, second.Objects) {
		t.Fatal("仅修改远程对端时，物理工区被改写")
	}
	if got := TemplateCacheMetrics(ctx); got.PlacementHits != 1 || got.PlacementMisses != 1 || got.PlacementBlocksReused != 1 || got.PlacementObjectsReused != int64(len(first.Objects)) {
		t.Fatalf("制造工区复用计数不符：%+v", got)
	}
	for _, actual := range actual.Ports {
		if actual.Kind == "export" && actual.PeerPlanetID != 103 {
			t.Fatalf("外运端口沿用了旧合同：%+v", actual)
		}
	}
	for i := range second.Objects {
		if len(second.Objects[i].Building.Parameters) > 0 {
			second.Objects[i].Building.Parameters[0] ^= 15
			break
		}
	}
	third, _ := assemble(input)
	if !reflect.DeepEqual(first.Objects, third.Objects) {
		t.Fatal("修改复用实体污染后续缓存")
	}
	built, err := Build(ctx, third)
	if err != nil {
		t.Fatal(err)
	}
	if doc, err := blueprint.Decode(built.Blueprint, true); err != nil || doc.Summary.ItemCounts[2302] != 1 {
		t.Fatalf("复用装配不能通过严格解码：%v", err)
	}

	established := Request{PlanetID: input.Plan.PlanetID}
	key := manufacturingPlacementInput(ctx, &established, input, nil, 2, 2, 2, false)
	if blocked := manufacturingPlacementInput(ctx, &established, input, nil, 2, 2, 2, true); blocked == key {
		t.Fatal("限电分支命中正常选区")
	}
	quick := input
	quick.Plan.CanRelocate = true
	if quick := manufacturingPlacementInput(ctx, &established, quick, nil, 2, 2, 2, false); quick == key {
		t.Fatal("初筛命中完整搜索")
	}
	established.Obstacles = []Obstacle{{Position: Position{Longitude: 1}, Radius: 2}}
	if occupied := manufacturingPlacementInput(ctx, &established, input, nil, 2, 2, 2, false); occupied == key {
		t.Fatal("改变实体占地后仍命中")
	}
	bounded, _ := WithCandidateBudget(ctx, 2)
	if key := manufacturingPlacementInput(bounded, &established, input, nil, 2, 2, 2, false); key.planetID != 0 {
		t.Fatal("固定候选预算不应绕过本轮实际试摆")
	}
}

// TestManufacturingPlacementFallback 职责：核对回放后的独立搜索条件；使用：区分新占地和单纯额定功率不足；边界：只有可能受制造位置影响时才增加一次搜索。
func TestManufacturingPlacementFallback(t *testing.T) {
	geometry := &Error{Code: "PLANET_POWER_SITE"}
	draw := &industryplan.PowerLoadError{RequiredMW: 5, Err: &Error{Code: "PLANET_POWER"}}
	if !shouldRetryManufacturingPlacement(geometry) || shouldRetryManufacturingPlacement(draw) {
		t.Fatal("实装空间失败和测量用电缺口被同等处理")
	}
	available := 4.
	draw.AvailableMW = &available
	if !shouldRetryManufacturingPlacement(draw) {
		t.Fatal("实装上限随占地变化时应重验原制造落位")
	}
}

// TestManufacturingPlacementCacheTotalLimit 职责：证明预算由所有星球共享；使用：核对淘汰前后记账；边界：每一份单独可缓存，两份超额时只收首份。
func TestManufacturingPlacementCacheTotalLimit(t *testing.T) {
	cache := &manufacturingPlacementCache{}
	objects := []Object{{Module: "制造工地"}}
	first, second := manufacturingPlacementKey{planetID: 101}, manufacturingPlacementKey{planetID: 201}
	// 用单条额满回执核对记账，避免专为测试生成几十 MiB 不可压缩的实体数据。
	cache.store(manufacturingPlacement{key: first, bytes: manufacturingPlacementLimit})
	cache.remember(second, objects, nil, "", 0, 0, false)
	if _, found := cache.lookup(second); found || cache.peakBytes() != manufacturingPlacementLimit || cache.capacityRejects() != 1 {
		t.Fatalf("缓存预算未在任务内累计：%d 字节", cache.peakBytes())
	}
	cache.forget(first)
	cache.remember(second, objects, nil, "", 0, 0, false)
	if _, found := cache.lookup(second); !found {
		t.Fatal("归还总量后仍无法保存另一颗星")
	}
}

func TestManufacturingPlacementCompactReplayOwnsExactEntities(t *testing.T) {
	var cache manufacturingPlacementCache
	key := manufacturingPlacementKey{planetID: 101}
	objects := []Object{{
		Building: blueprint.Building{Index: 17, AreaIndex: -7, Yaw: math.Float32frombits(0x80000000),
			Parameters: []int32{17, -42}, RawTail: []byte{0, 249}, Content: "分流",
			InputObjIdx: -1, OutputObjIdx: 24, RecipeID: 104},
		First:  Position{Latitude: math.Nextafter(1, 0), Height: math.Copysign(0, -1)},
		Second: Position{Longitude: math.Nextafter(-math.Pi, 0)},
		Module: "制造模板",
	}}
	for i := 1; i <= 512; i++ {
		objects = append(objects, Object{Building: blueprint.Building{Index: int32(17 + i)}, Item: i})
	}
	cache.remember(key, objects, nil, "", 0, 0, false)
	var concurrent sync.WaitGroup
	for range 4 {
		concurrent.Add(1)
		go func() {
			defer concurrent.Done()
			got, ok := cache.lookup(key)
			if !ok || !reflect.DeepEqual(got.objects, objects) ||
				math.Float64bits(got.objects[0].First.Height) != math.Float64bits(objects[0].First.Height) ||
				math.Float32bits(got.objects[0].Building.Yaw) != math.Float32bits(objects[0].Building.Yaw) {
				t.Errorf("压缩回放不等价：%+v", got.objects)
				return
			}
			got.objects[0].Building.Parameters[0] = -3
			got.objects[0].Building.RawTail[0] = 77
		}()
	}
	concurrent.Wait()
	got, ok := cache.lookup(key)
	if !ok || !reflect.DeepEqual(got.objects, objects) {
		t.Fatal("更改独立回放后的数据污染缓存")
	}
}

// TestFastManufacturingPlacementWaitsForVerifiedSite 隔离快慢搜索，并保证失败尝试释放暂存而不发布。
func TestFastManufacturingPlacementWaitsForVerifiedSite(t *testing.T) {
	req := Request{PlanetID: 101}
	in := ProductionRequest{
		Plan:      industryplan.PlanetPlan{PlanetID: 101, CanRelocate: true, DeferFactoryFallback: true},
		Resources: saveanalysis.PlanetResourceDetail{SHA256: "snapshot"},
		Options:   ProductionOptions{subdivision: &moduleSubdivision{}},
	}
	in.Plan.Plan.MachineCount = fastSiteMinMachines
	fast := manufacturingPlacementInput(t.Context(), &req, in, nil, 2, 2, 2, false)
	in.Options.subdivision.retryFastSite = true
	slow := manufacturingPlacementInput(t.Context(), &req, in, nil, 2, 2, 2, false)
	if fast.planetID == 0 || slow.planetID == 0 || fast == slow {
		t.Fatalf("快慢搜索须使用各自的物理回执：%+v %+v", fast, slow)
	}
	var cache manufacturingPlacementCache
	objects := []Object{{Building: blueprint.Building{Parameters: []int32{17}}}}
	failed := cache.prepareFast(fast, objects, nil, "", 0, 0, false, true)
	if failed == nil {
		t.Fatal("小型工地应能准备暂存")
	}
	if _, ok := cache.lookup(fast); ok {
		t.Fatal("终检之前就读到了快试回执")
	}
	cache.finishFast(failed, false)
	if _, ok := cache.lookup(fast); ok || cache.pending != 0 || cache.bytes != 0 {
		t.Fatal("失败的终检留下回执或暂存额度")
	}
	passed := cache.prepareFast(fast, objects, nil, "", 0, 0, false, true)
	objects[0].Building.Parameters[0] = 42
	cache.finishFast(passed, true)
	saved, allowed := cache.lookup(fast)
	if !allowed || !saved.usedFastSite || saved.objects[0].Building.Parameters[0] != 17 || cache.pending != 0 {
		t.Fatal("严格通过的配料前实体没有完整保存")
	}
	if _, ok := cache.lookup(slow); ok {
		t.Fatal("慢搜索读到了不完整候选回执")
	}
	reverse := fast
	reverse.reverse = true
	reverse.seal[0] ^= 1
	other := cache.prepareFast(reverse, objects, nil, "", 0, 0, false, true)
	cache.finishFast(other, true)
	if _, ok := cache.lookup(fast); !ok {
		t.Fatal("通过反向扩矿布局不能覆盖正向回执")
	}
	cache.forget(fast)
	if _, ok := cache.lookup(reverse); !ok {
		t.Fatal("清除正向失效回执不能丢弃反向布局")
	}
}

// TestManufacturingPlacementKeepsCurrentStationRole verifies that a logistics-only
// role does not invalidate geometry and is not overwritten by key generation.
func TestManufacturingPlacementKeepsCurrentStationRole(t *testing.T) {
	req := Request{PlanetID: 4905, Objects: []Object{{
		Building: blueprint.Building{ItemID: 2104, ModelIndex: 50, Index: 513, Parameters: make([]int32, 2048)},
		First:    Position{Longitude: .4}, Second: Position{Longitude: .4},
	}}}
	input := ProductionRequest{Resources: saveanalysis.PlanetResourceDetail{SHA256: "frozen"}}
	key := func() manufacturingPlacementKey {
		return manufacturingPlacementInput(t.Context(), &req, input, nil, 1, 1, 2, false)
	}
	original := key()
	params := req.Objects[0].Building.Parameters
	for _, role := range []int32{1, 2} {
		params[2] = role
		if key() != original || params[2] != role {
			t.Fatalf("塔远程角色 %d 改变几何键或被写回", role)
		}
	}
	params[2] = 9
	if key() == original {
		t.Fatal("未知原型角色不能归并")
	}
	params[2], params[192] = 1, 2
	if key() == original {
		t.Fatal("其他塔槽参数不能归并")
	}
	params[192] = 0
	req.Objects[0].First.Longitude += .001
	if key() == original {
		t.Fatal("塔真实几何改变仍命中")
	}
}
