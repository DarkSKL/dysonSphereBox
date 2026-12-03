package planet

// 职责：核对水泵岸线缓存能复用地形并保留动态占地和重试行为；使用：定向回归；边界：不运行整星生成。

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
)

// TestLiquidShoreReuse 核对有无缓存时选择同一套泵带塔，已建泵和取消分别使用当前请求。
func TestLiquidShoreReuse(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	water, level := int64(1116), 0.0
	terrain := saveanalysis.PlanetTerrain{WaterItemID: &water, WaterHeight: &level, HeightSource: "generated", HeightCentimeters: []uint16{20000}}
	input := ProductionRequest{Resources: saveanalysis.PlanetResourceDetail{Terrain: terrain}}
	mine := industryplan.Mine{ItemID: int(water), FacilityID: 2306, SpeedMultiplier: 1}
	checks := 0
	request := Request{PlanetID: 101, TerrainKnown: true,
		wet:      func(p Position) (bool, bool) { return math.Sin(p.Longitude) < 0, true },
		pumpSite: func(_ Position, _ float64) bool { checks++; return true },
	}
	ctx := WithTemplateSession(t.Context(), NewTemplateSession())
	shore := cachedLiquidShore(ctx, request, terrain)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := shore.chunk(cancelled, &request, 470, 1, 10, 0, .01); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消的地形检查未返回取消：%v", err)
	}
	if _, exists := shore.chunks.Load([2]int{470, 0}); exists {
		t.Fatal("取消的地形检查留下了缓存")
	}
	first, rate, err := findLiquid(ctx, request, input, mine, catalog, true, &liquidSiteCursor{})
	if err != nil || len(first) == 0 || rate != 50 {
		t.Fatalf("首次搜索未找到硫酸泵：%d, %f, %v", len(first), rate, err)
	}
	before := checks
	replay, _, err := findLiquid(ctx, request, input, mine, catalog, true, &liquidSiteCursor{})
	if err != nil || !reflect.DeepEqual(first, replay) || checks != before {
		t.Fatalf("未原样复用岸线：重复地形检查 %d，错误 %v", checks-before, err)
	}
	request.Objects = first
	cached, cachedRate, err := findLiquid(ctx, request, input, mine, catalog, true, &liquidSiteCursor{})
	if err != nil || len(cached) == 0 {
		t.Fatalf("已有泵占地后找不到次选：%v", err)
	}
	plain, plainRate, err := findLiquid(t.Context(), request, input, mine, catalog, true, &liquidSiteCursor{})
	if err != nil || len(plain) == 0 || plainRate != cachedRate || !reflect.DeepEqual(plain, cached) {
		t.Fatalf("已有泵占地后选址改变：%v", err)
	}
	waterOnly := int64(1000)
	terrain.WaterItemID = &waterOnly
	if cachedLiquidShore(ctx, request, terrain) == shore {
		t.Fatal("错误复用了不同液种的缓存")
	}
}
