package build

// 职责：以真实导出制造页核对原版 AST 首、次端点和静态碰撞；使用：局部验收和可重复微基准。
// 边界：只读取已存在的产业规划 ZIP 和对应蓝图，不重新规划或修改文件。

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestManufacturingSurfaceSecondPreservesBits 核对共享首端时的多 Area、异端点及有符号零。
func TestManufacturingSurfaceSecondPreservesBits(t *testing.T) {
	encoding, records := awPublicSnapshotInput()
	records[0].LocalOffset2 = records[0].LocalOffset
	records[1].LocalOffset2.Y = float32(math.Copysign(0, -1))
	separate, err := encoding.surfaceWorldPositionsFor(records, true)
	if err != nil {
		t.Fatal(err)
	}
	restore, err := encoding.beginPositionSnapshot(records)
	if err != nil {
		t.Fatal(err)
	}
	defer restore()
	withFirst, err := encoding.surfaceSecondPositions(records)
	if err != nil || !awPublicSamePositions(separate, withFirst) {
		t.Fatalf("世界坐标逐位不同：%v；want %v；%v", withFirst, separate, err)
	}
	if sameSurfaceOffset(blueprint.Point{}, blueprint.Point{Y: float32(math.Copysign(0, -1))}) {
		t.Fatal("端点不能用浮点相等忽略符号零")
	}
}

// TestManufacturingColliderDescriptionKeepsLastStatic 核对延迟构造的诊断仍与原表按编号覆盖一致。
func TestManufacturingColliderDescriptionKeepsLastStatic(t *testing.T) {
	x := blueprint.Building{Index: 8, ItemID: 2303, ModelIndex: 65, AreaIndex: 1, LocalOffset: blueprint.Point{X: 7, Y: -2, Z: 1}}
	rows := []blueprint.Building{{Index: 8, ItemID: 2302}, x, {Index: 8, ItemID: 2001}, {Index: 8, ItemID: 2013}}
	want := "物品 2303 / 模型 65 / Area 1 / 局部(7.000,-2.000,1.000)"
	if got := staticColliderDescription(rows, 8); got != want {
		t.Fatalf("静态诊断得到 %q；需要 %q", got, want)
	}
}

// TestBeltCrossingBounds 区分跨盒交叉、只接近一端、高架和退化带段，以原段距核对各轴边界。
func TestBeltCrossingBounds(t *testing.T) {
	encoding := surfaceEncoding{planar: true}
	records := []blueprint.Building{
		{Index: 0, ItemID: 2001, OutputObjIdx: 1}, {Index: 1, ItemID: 2001, OutputObjIdx: -1},
		{Index: 2, ItemID: 2001, OutputObjIdx: 3}, {Index: 3, ItemID: 2001, OutputObjIdx: -1},
	}
	limit := 4*ordinaryBeltRadius*ordinaryBeltRadius - 1e-6
	for _, height := range []float64{0, .45, math.Sqrt(limit) - 1e-7, math.Sqrt(limit) + 1e-7, .46, 1.2} {
		for _, points := range [][4]vector{
			{{x: -3}, {x: 3}, {y: height, z: -2}, {y: height, z: 2}},
			{{x: -9}, {x: -8}, {x: -7.9, y: height}, {x: -7.9, y: height, z: 1}},
			{{x: 8}, {x: 8}, {x: 9, y: height}, {x: 7, y: height}},
		} {
			var lines [2]surfaceBeltSpan
			for i, p := range points {
				lines[i/2].ends[i%2] = [3]float64{p.x, p.y + .2, p.z}
			}
			want := surfaceSpanDistanceSquared(lines[0], lines[1]) < limit
			got := encoding.validateBeltCrossingsAtWorld(t.Context(), records, points[:])
			if (got != nil) != want {
				t.Fatalf("带段 %+v 的碰撞应为 %v，实际 %v", points, want, got)
			}
		}
	}
}

// manufacturingGeometryFixture 从报告记录定位制造页与原锚纬，避免按文件名或坐标猜测。
func manufacturingGeometryFixture(t testing.TB) (blueprint.Document, int) {
	t.Helper()
	archive := os.Getenv("DSBOX_GEOMETRY_ZIP")
	if archive == "" {
		t.Skip("提供 DSBOX_GEOMETRY_ZIP 重放真实制造蓝图")
	}
	read, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	var manifest struct {
		Report struct {
			Planets []struct {
				ID       int     `json:"id"`
				Latitude float64 `json:"latitude"`
				Modules  int     `json:"modules"`
				Sheets   []struct {
					File      string `json:"file"`
					Buildings int    `json:"buildings"`
				} `json:"sheets"`
			} `json:"planets"`
		} `json:"report"`
	}
	for _, file := range read.File {
		if strings.HasSuffix(file.Name, ".json") {
			r, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			err = json.NewDecoder(r).Decode(&manifest)
			r.Close()
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	selected, _ := strconv.Atoi(os.Getenv("DSBOX_GEOMETRY_PLANET"))
	var name string
	var latitude, largest, planetID int
	for _, planet := range manifest.Report.Planets {
		if planet.Modules == 0 || selected != 0 && planet.ID != selected {
			continue
		}
		for _, sheet := range planet.Sheets {
			if sheet.Buildings <= largest {
				continue
			}
			largest, name, planetID, latitude = sheet.Buildings, sheet.File, planet.ID, int(math.Round(planet.Latitude/.36))
		}
	}
	for _, file := range read.File {
		if file.Name != name {
			continue
		}
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		doc, err := blueprint.Decode(strings.TrimSpace(string(content)), true)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("星球 %d，锚纬格 %d，Area %d，实体 %d", planetID, latitude, len(doc.Areas), len(doc.Buildings))
		return doc, latitude
	}
	t.Fatalf("未找到指定制造页 %q", name)
	return blueprint.Document{}, 0
}

func manufacturingProjection(doc blueprint.Document, latitude int) *surfaceEncoding {
	return &surfaceEncoding{areas: doc.Areas, plan: &SurfacePlan{GridSegment: 200, AnchorLatitudeGrid: latitude, PrimaryAreaIndex: int(doc.PrimaryAreaIndex)},
		positionSnapshot: &surfacePositionSnapshot{firstRecord: &doc.Buildings[0], count: len(doc.Buildings)}}
}

// TestManufacturingGeometryReplay 给两端世界坐标记录全量逐位摘要，并运行生产用的原版终检。
func TestManufacturingGeometryReplay(t *testing.T) {
	doc, latitude := manufacturingGeometryFixture(t)
	enc := manufacturingProjection(doc, latitude)
	first, err := enc.surfaceWorldPositions(doc.Buildings)
	if err != nil {
		t.Fatal(err)
	}
	second, err := enc.surfaceSecondPositions(doc.Buildings)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	for _, points := range [][]vector{first, second} {
		for _, p := range points {
			var bytes [24]byte
			binary.LittleEndian.PutUint64(bytes[:8], math.Float64bits(p.x))
			binary.LittleEndian.PutUint64(bytes[8:16], math.Float64bits(p.y))
			binary.LittleEndian.PutUint64(bytes[16:], math.Float64bits(p.z))
			hash.Write(bytes[:])
		}
	}
	t.Logf("两端世界坐标逐位 SHA-256 %x", hash.Sum(nil))
	if err := ValidatePlanetGeometry(t.Context(), doc, latitude); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkManufacturingGeometryReplay(b *testing.B) {
	doc, latitude := manufacturingGeometryFixture(b)
	b.Run("static-colliders", func(b *testing.B) {
		encoding := manufacturingProjection(doc, latitude)
		if _, err := encoding.surfaceWorldPositions(doc.Buildings); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := encoding.validateStaticColliders(b.Context(), doc.Buildings); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("belt-crossings", func(b *testing.B) {
		encoding := manufacturingProjection(doc, latitude)
		positions, err := encoding.surfaceWorldPositions(doc.Buildings)
		if err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := encoding.validateBeltCrossingsAtWorld(b.Context(), doc.Buildings, positions); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("project-both", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			p := manufacturingProjection(doc, latitude)
			if _, err := p.surfaceWorldPositions(doc.Buildings); err != nil {
				b.Fatal(err)
			}
			if _, err := p.surfaceSecondPositions(doc.Buildings); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("native", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := ValidatePlanetGeometry(context.Background(), doc, latitude); err != nil {
				b.Fatal(err)
			}
		}
	})
}
