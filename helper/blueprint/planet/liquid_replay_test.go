package planet

// 职责：逐点核对岸线筛选等价性，并使用同一只读存档重放两种查询。
// 边界：只测单星几何、泵和输送带，不运行星区规划。

import (
	"context"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// liquidProbeRow 使用生产查询相同的赤道交替顺序和原版分度。
func liquidProbeRow(row int) (latitude, step float64, width int) {
	grid, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	signed := (row + 1) / 2
	if row%2 != 0 {
		signed = -signed
	}
	latitude = float64(float32(signed) * float32(grid))
	spacing, _ := geometry.PasteLongitudeStep32(geometry.Radians(latitude), geometry.Vanilla200)
	step = float64(spacing)
	return latitude, step, int(math.Round(2 * math.Pi / step))
}

// TestLiquidProjectedProbesMatchVanillaPoints 对所有生产纬行、四朝向和横跨经缝的样本做浮点逐点等值比较。
func TestLiquidProjectedProbesMatchVanillaPoints(t *testing.T) {
	for row := 0; row <= 470; row++ {
		latitude, step, width := liquidProbeRow(row)
		for _, col := range []int{0, 1, width / 5, width / 2, width - 2, width - 1} {
			p := Position{Latitude: latitude, Longitude: float64(col) * step}
			for _, yaw := range liquidShoreYaws {
				probes := projectLiquidShoreProbes(latitude, yaw)
				for start, points := range [2][][2]float64{pumpLandOffsets[:], pumpIntakeOffsets[:]} {
					index := start
					surfacePoints(p, yaw, 0, points, func(want Position) bool {
						got := probes[index]
						got.Longitude = p.Longitude + got.Longitude
						if got != want {
							t.Fatalf("纬行 %d 经列 %d 朝向 %.0f 探针 %d：got %+v，want %+v", row, col, yaw, index, got, want)
						}
						index += 2
						return true
					})
				}
			}
		}
	}
}

// savedLiquidPlanets 按热档候选列表挑选真实含水/硫酸地表，测试不依赖未提供的私有存档。
func savedLiquidPlanets(t testing.TB) []saveanalysis.PlanetResourceDetail {
	t.Helper()
	path := os.Getenv("DSBOX_SHORE_SAVE")
	if path == "" {
		t.Skip("提供 DSBOX_SHORE_SAVE 执行真实地形的岸线重放")
	}
	snapshot, err := saveanalysis.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	view := snapshot.PlanetResourceCatalog()
	t.Logf("只读存档 %s Tick %d", view.SHA256, view.Tick)
	ids := []int64{701, 201, 801, 204, 803, 702, 203, 301, 501, 104, 502, 1201, 302, 303, 703, 503}
	if configured := os.Getenv("DSBOX_SHORE_PLANETS"); configured != "" {
		ids = nil
		for _, raw := range strings.Split(configured, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
	}
	var details []saveanalysis.PlanetResourceDetail
	for _, id := range ids {
		idx := slices.IndexFunc(view.Planets, func(row saveanalysis.PlanetResourceSummary) bool { return row.PlanetID == id })
		if idx < 0 || !slices.ContainsFunc(view.Planets[idx].Resources, func(row saveanalysis.PlanetResource) bool { return row.Kind == "liquid" }) {
			continue
		}
		detail, err := snapshot.PlanningPlanetDetail(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		terrain := detail.Terrain
		if terrain.HeightPrecision != 200 || terrain.HeightSource != "generated" || terrain.WaterHeight == nil || terrain.WaterItemID == nil || *terrain.WaterItemID != 1000 && *terrain.WaterItemID != 1116 {
			continue
		}
		t.Logf("星球 %d 液体 %d 液位 %g", id, *terrain.WaterItemID, *terrain.WaterHeight)
		details = append(details, detail)
		if len(details) == 3 && os.Getenv("DSBOX_SHORE_PLANETS") == "" {
			break
		}
	}
	if len(details) == 0 {
		t.Fatal("候选星球没有可重放的水或硫酸地表，请指定 DSBOX_SHORE_PLANETS")
	}
	return details
}

func savedLiquidRequest(detail saveanalysis.PlanetResourceDetail) Request {
	terrain := detail.Terrain
	return Request{PlanetID: detail.Planet.PlanetID, TerrainKnown: true,
		wet: func(p Position) (bool, bool) {
			point, err := world(p)
			if err != nil {
				return false, false
			}
			height, known := terrain.HeightAt(galaxy.Vector{X: float64(point.X), Y: float64(point.Y), Z: float64(point.Z)})
			delta := height - *terrain.WaterHeight
			return delta < 0, known && math.Abs(delta) > .05
		},
		pumpSite: func(p Position, yaw float64) bool { return pumpSurfaceFits(p, yaw, terrain) },
		groundPad: func(p Position) bool {
			h, known := surfaceRadiusAt(terrain, p)
			return known && h >= 199.70 && h >= 200+*terrain.WaterHeight-.27
		},
	}
}

// legacyLiquidShoreChunk 保留已有冷片段算法，直接用逐朝向的原检查作为对照。
func legacyLiquidShoreChunk(ctx context.Context, shore *liquidShore, request *Request, row, col, width int, latitude, step float64) *liquidShoreChunk {
	mask := new(liquidShoreChunk)
	group := col / liquidShoreChunkSize
	start := group * liquidShoreChunkSize
	for index := start; index < min(width, start+len(mask)); index++ {
		if ctx.Err() != nil {
			return nil
		}
		p := Position{Latitude: latitude, Longitude: float64(index) * step}
		for direction, yaw := range liquidShoreYaws {
			if liquidShoreFits(request, p, yaw) {
				mask[index-start] |= 1 << direction
			}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	value, _ := shore.chunks.LoadOrStore([2]int{row, group}, mask)
	return value.(*liquidShoreChunk)
}

var shoreReplayRows = [...]int{0, 1, 2, 9, 40, 71, 110, 180, 250, 400, 470}

// TestLiquidShoreSavedReplay 核对冷片段的精检候选顺序和真实泵带塔；另以首组实体重复搜索次选。
func TestLiquidShoreSavedReplay(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, detail := range savedLiquidPlanets(t) {
		t.Run(strconv.FormatInt(detail.Planet.PlanetID, 10), func(t *testing.T) {
			ctx := t.Context()
			request := savedLiquidRequest(detail)
			old, actual := request, request
			type fc struct {
				spot Position
				yaw  float64
			}
			var want, got []fc
			old.pumpSite = func(p Position, yaw float64) bool { want = append(want, fc{p, yaw}); return request.pumpSite(p, yaw) }
			actual.pumpSite = func(p Position, yaw float64) bool { got = append(got, fc{p, yaw}); return request.pumpSite(p, yaw) }
			var cells, directions int
			for _, row := range shoreReplayRows {
				latitude, step, width := liquidProbeRow(row)
				for _, col := range []int{0, width / 3, width / 2, width - 1} {
					want, got = want[:0], got[:0]
					before := legacyLiquidShoreChunk(ctx, &liquidShore{}, &old, row, col, width, latitude, step)
					after, err := (new(liquidShore)).chunk(ctx, &actual, row, col, width, latitude, step)
					if err != nil || *before != *after || !slices.Equal(want, got) {
						t.Fatalf("row %d col %d: 精检输入或通过掩码不同 (%d 比 %d): %v", row, col, len(want), len(got), err)
					}
					cells += min(width-col/liquidShoreChunkSize*liquidShoreChunkSize, liquidShoreChunkSize)
					directions += len(got)
				}
			}
			for _, vein := range detail.Veins {
				request.protectVein(vein)
			}
			for _, building := range detail.Buildings {
				p, err := savePosition(building.Position)
				if err != nil {
					t.Fatal(err)
				}
				item := int16(building.ItemID)
				request.Obstacles = append(request.Obstacles, Obstacle{Position: p, Radius: occupancyRadius(catalog, item), stationItem: item})
			}
			input := ProductionRequest{Resources: detail}
			mine := industryplan.Mine{ItemID: int(*detail.Terrain.WaterItemID), FacilityID: 2306, SpeedMultiplier: 1}
			cached := WithTemplateSession(ctx, NewTemplateSession())
			for i := 0; i < 2; i++ {
				original, originalRate, err := findLiquid(ctx, request, input, mine, catalog, true, &liquidSiteCursor{})
				if err != nil {
					t.Fatalf("旧泵带塔第 %d 次搜索错误: %v", i+1, err)
				}
				proposed, rate, err := findLiquid(cached, request, input, mine, catalog, true, &liquidSiteCursor{})
				if err != nil || rate != originalRate || !reflect.DeepEqual(original, proposed) {
					t.Fatalf("第 %d 个泵带塔不同: %v", i+1, err)
				}
				if len(proposed) == 0 {
					t.Logf("第 %d 次搜索，两版均无满足地形、占位和出带条件的泵位", i+1)
					break
				}
				t.Logf("第 %d 个泵点 %+v 朝向 %.0f 泵带塔 %d 件 速率 %g", i+1, proposed[0].First, proposed[0].Building.Yaw, len(proposed), rate)
				request.Objects = append(request.Objects, proposed...)
			}
			t.Logf("%d 格四朝向和 %d 次送入精检的位置/次序一致", cells, directions)
		})
	}
}

func BenchmarkSavedLiquidShoreChunk(b *testing.B) {
	for _, detail := range savedLiquidPlanets(b) {
		request := savedLiquidRequest(detail)
		for _, prepared := range []bool{false, true} {
			b.Run(fmt.Sprintf("planet%d/prepared=%t", detail.Planet.PlanetID, prepared), func(b *testing.B) {
				ctx := context.Background()
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					row := shoreReplayRows[i%len(shoreReplayRows)]
					latitude, step, width := liquidProbeRow(row)
					col := (i / len(shoreReplayRows) % 4) * (width / 4)
					shore := &liquidShore{}
					if prepared {
						if _, err := shore.chunk(ctx, &request, row, col, width, latitude, step); err != nil {
							b.Fatal(err)
						}
					} else {
						legacyLiquidShoreChunk(ctx, shore, &request, row, col, width, latitude, step)
					}
				}
			})
		}
	}
}
