package planet

// 职责：回归同任务制造落位复用；使用：真实制造和严格编解码路径；边界：复用实体仍使用本次实际端口合同。

import (
	"reflect"
	"strings"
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
	objects := make([]Object, 25)
	label := strings.Repeat("工", (1<<20)/3+1)
	for i := range objects {
		objects[i].Module = label
	}
	first, second := manufacturingPlacementKey{planetID: 101}, manufacturingPlacementKey{planetID: 201}
	cache.remember(first, objects, nil, "", 0, 0, false)
	cache.remember(second, objects, nil, "", 0, 0, false)
	if _, found := cache.lookup(second); found || cache.peakBytes() > manufacturingPlacementLimit || cache.peakBytes() < 25<<20 {
		t.Fatalf("缓存预算未在任务内累计：%d 字节", cache.peakBytes())
	}
	cache.forget(first)
	cache.remember(second, objects, nil, "", 0, 0, false)
	if _, found := cache.lookup(second); !found {
		t.Fatal("归还总量后仍无法保存另一颗星")
	}
}
