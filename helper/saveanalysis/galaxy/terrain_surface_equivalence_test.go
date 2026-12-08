package galaxy

// 文件职责：以优化前的射线查找顺序作为位级回归基线。
// 使用：逐点比对和成对基准；边界：共用未改动的原版三角形求交。
import (
	"math"
	"testing"
)

func referenceTerrainSurfaceRadius(grid HeightGrid, modData []byte, direction Vector) (float64, bool) {
	const side, stride = 201, 402
	vertices := terrainVertices()
	length := math.Hypot(math.Hypot(direction.X, direction.Y), direction.Z)
	if grid.Precision != 200 || len(grid.Heights) != len(vertices) || length == 0 || math.IsNaN(length) || math.IsInf(length, 0) {
		return 0, false
	}
	p := terrainPoint{float32(direction.X / length), float32(direction.Y / length), float32(direction.Z / length)}
	// 四块方形网格在赤道和两极共用边。先按象限选择网格，再从原版哈希给出的近邻走到最近顶点。
	panel := 0
	if p.x < 0 {
		panel = 1
	}
	if p.z < 0 {
		panel = 3 - panel
	}
	offset := (panel%2 + panel/2*stride) * side
	start := terrainIndex()[terrainPositionHash(p, 0)]
	x, y := start%stride%side, start/stride%side
	index := func(x, y int) int { return offset + x + y*stride }
	for {
		nx, ny := x, y
		best := vertices[index(x, y)].diff(p).square()
		for j := max(0, y-1); j <= min(side-1, y+1); j++ {
			for i := max(0, x-1); i <= min(side-1, x+1); i++ {
				if dist := vertices[index(i, j)].diff(p).square(); dist < best {
					best, nx, ny = dist, i, j
				}
			}
		}
		if nx == x && ny == y {
			break
		}
		x, y = nx, ny
	}
	point := func(i int) terrainPoint {
		return vertices[i].scale(float32(referenceModifiedHeightCM(grid, modData, i)) * .01)
	}
	for j := max(0, y-1); j <= min(side-2, y); j++ {
		for i := max(0, x-1); i <= min(side-2, x); i++ {
			k := index(i, j)
			a, c := point(k), point(k+stride+1)
			// 原版两片共用 (x,y) 到 (x+1,y+1) 的对角线。
			if h, ok := radialTriangle(p, a, point(k+1), c); ok {
				return h, true
			}
			if h, ok := radialTriangle(p, a, c, point(k+stride)); ok {
				return h, true
			}
		}
	}
	return 0, false
}

func terrainSurfaceSamples() []Vector {
	points := []Vector{{}, {X: math.NaN()}, {Y: math.Inf(1)}, {X: math.SmallestNonzeroFloat64}, {Z: -1e300}}
	// 四面面板的接缝、两极、每格的原始顶点与三角形内部。
	vertices := terrainVertices()
	for i := 0; i < len(vertices); i += 7 {
		v := vertices[i]
		points = append(points, v.vector())
		if i%402 != 401 && i/402 < 401 {
			points = append(points, v.scale(.61).add(vertices[i+403].scale(.39)).vector())
		}
	}
	for _, sign := range []float64{-1, 1} {
		for _, delta := range []float64{-1e-7, -1e-10, 0, 1e-10, 1e-7} {
			for i := -25; i <= 25; i++ {
				v := float64(i) / 29
				points = append(points, Vector{X: delta, Y: sign, Z: v}, Vector{X: v, Y: sign, Z: delta})
			}
		}
	}
	for j := range 12000 {
		lat := (float64(j%127)/126 - .5) * math.Pi
		lng := float64(j) * 2.399963229728653
		points = append(points, Vector{X: math.Cos(lat) * math.Cos(lng), Y: math.Sin(lat), Z: math.Cos(lat) * math.Sin(lng)})
	}
	return points
}

// TestTerrainSurfaceExact 比对射线路径的成功标志和交点的完整浮点位；覆盖所有改造级别与截断改造数据。
func TestTerrainSurfaceExact(t *testing.T) {
	points := terrainSurfaceSamples()
	for _, algorithm := range []int{1, 3, 6, 8, 10, 12, 13} {
		grid, ok := TerrainHeights(Planet{GenSeed: 191700001}, SurfaceTheme{ID: 1, Algorithm: algorithm, ModX: .83, ModY: .79})
		if !ok {
			t.Fatalf("算法 %d 未生成地形", algorithm)
		}
		mod := make([]byte, len(grid.Heights)/2)
		for i := range mod {
			mod[i] = byte(i*109 + (i/113)*17)
		}
		for mode, data := range [][]byte{nil, mod, mod[:31453]} {
			for i, p := range points {
				want, wantOK := referenceTerrainSurfaceRadius(grid, data, p)
				got, gotOK := TerrainSurfaceRadius(grid, data, p)
				if gotOK != wantOK || math.Float64bits(got) != math.Float64bits(want) {
					t.Fatalf("算法 %d，改造组 %d，射线 %d %v：原 %016x/%t，新 %016x/%t",
						algorithm, mode, i, p, math.Float64bits(want), wantOK, math.Float64bits(got), gotOK)
				}
			}
		}
	}
}

// BenchmarkTerrainSurfaceExact 以同一原版种子和同一组射线交错测试新旧射线查找。
func BenchmarkTerrainSurfaceExact(b *testing.B) {
	grid, ok := TerrainHeights(Planet{GenSeed: 191700001}, SurfaceTheme{ID: 1, Algorithm: 6})
	if !ok {
		b.Fatal("未生成地形")
	}
	points := terrainSurfaceSamples()
	for _, tc := range []struct {
		name   string
		radius func(HeightGrid, []byte, Vector) (float64, bool)
	}{{"original", referenceTerrainSurfaceRadius}, {"candidate", TerrainSurfaceRadius}} {
		b.Run(tc.name, func(b *testing.B) {
			i := 0
			for b.Loop() {
				tc.radius(grid, nil, points[i])
				i++
				if i == len(points) {
					i = 0
				}
			}
		})
	}
}

func referenceModifiedHeightCM(grid HeightGrid, modData []byte, index int) float64 {
	height := float64(grid.Heights[index])
	if index/2 >= len(modData) {
		return height
	}
	mod := modData[index/2] >> (4 * (index % 2))
	level := mod & 3
	target := float64(20020 + 133*int(mod>>2&3))
	if level == 3 {
		return target
	}
	blend := single(float64(level) * single(.3333333))
	return single(height*(1-blend) + target*blend)
}

// TestTerrainModifiedHeightExact 逐字节覆盖改造层与高度平面，包括两种半字节位置。
func TestTerrainModifiedHeightExact(t *testing.T) {
	grid := HeightGrid{200, []uint16{0, 1, 19997, 65535}}
	for value := range 256 {
		mod := []byte{byte(value), byte(value)}
		for i := range grid.Heights {
			got, want := modifiedHeightCM(grid, mod, i), referenceModifiedHeightCM(grid, mod, i)
			if math.Float64bits(got) != math.Float64bits(want) {
				t.Fatalf("改造字节 %02x，索引 %d：原 %v，新 %v", value, i, want, got)
			}
		}
	}
}
