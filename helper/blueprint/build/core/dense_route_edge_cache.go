package build

// 文件职责：用有界紧凑数组缓存密铺整数相邻带边的静态几何结果。
// 使用：路由环境实际边界确定后配置；边界：不缓存动态节点、端口权限、分数节点或长边，不改变任何几何判断。

import "math"

// denseIntegerEdgeCacheBytes 职责：限定单路由环境的紧凑缓存开销；使用：分配前检查；边界：超出时完整回退原稀疏缓存和实算，不裁减搜索空间。
const denseIntegerEdgeCacheBytes = 8 << 20

// denseIntegerEdgeCache 职责：每格以三个两位状态保存正X/Y/Z的无向相邻边；使用：串行候选内复用静态盒结果；边界：0未知、1阻塞、2可通，索引生命周期与不变的静态盒一致。
type denseIntegerEdgeCache struct {
	minimum [3]int
	size    [3]int
	plane   int
	states  []byte
}

// newDenseIntegerEdgeCache 职责：按整数节点实际可达边界创建缓存；使用：环境初始化；边界：非有限、极大坐标和超过8MiB的体积返回nil，绝不扩大原边界。
func newDenseIntegerEdgeCache(minimum, maximum vector) *denseIntegerEdgeCache {
	lower, upper := [3]float64{minimum.x, minimum.y, minimum.z}, [3]float64{maximum.x, maximum.y, maximum.z}
	cache := &denseIntegerEdgeCache{}
	volume := 1
	for axis := range lower {
		lo, hi := math.Ceil(lower[axis]), math.Floor(upper[axis])
		if math.IsNaN(lo) || math.IsNaN(hi) || math.IsInf(lo, 0) || math.IsInf(hi, 0) || lo > hi || math.Abs(lo) > 1<<30 || math.Abs(hi) > 1<<30 {
			return nil
		}
		extent := hi - lo + 1
		if extent > float64(denseIntegerEdgeCacheBytes/volume) {
			return nil
		}
		cache.minimum[axis], cache.size[axis] = int(lo), int(extent)
		volume *= cache.size[axis]
	}
	cache.plane = cache.size[0] * cache.size[1]
	cache.states = make([]byte, volume)
	return cache
}

// slot 职责：为边界内恰好一格的无向正交边返回唯一格与两位偏移；使用：查找和存储共用；边界：浮点整数检查严格相等，不把分数端口四舍五入成整数。
func (cache *denseIntegerEdgeCache) slot(first, second vector) (int, uint) {
	if cache == nil {
		return -1, 0
	}
	ax, ay, az := int(first.x), int(first.y), int(first.z)
	bx, by, bz := int(second.x), int(second.y), int(second.z)
	if float64(ax) != first.x || float64(ay) != first.y || float64(az) != first.z || float64(bx) != second.x || float64(by) != second.y || float64(bz) != second.z {
		return -1, 0
	}
	lx, ly, lz := cache.minimum[0], cache.minimum[1], cache.minimum[2]
	ux, uy, uz := lx+cache.size[0], ly+cache.size[1], lz+cache.size[2]
	if ax < lx || ax >= ux || ay < ly || ay >= uy || az < lz || az >= uz || bx < lx || bx >= ux || by < ly || by >= uy || bz < lz || bz >= uz {
		return -1, 0
	}
	var shift uint
	switch {
	case ay == by && az == bz && (ax-bx == 1 || bx-ax == 1):
		ax = min(ax, bx)
	case ax == bx && az == bz && (ay-by == 1 || by-ay == 1):
		ay, shift = min(ay, by), 2
	case ax == bx && ay == by && (az-bz == 1 || bz-az == 1):
		az, shift = min(az, bz), 4
	default:
		return -1, 0
	}
	return (az-lz)*cache.plane + (ay-ly)*cache.size[0] + ax - lx, shift
}

// integerEdgeDirection 将 slot 已核准的轴和走向映射为 0 到 5，正反查询可保持各自的浮点结果。
func integerEdgeDirection(first, second vector, shift uint) uint32 {
	direction := uint32(shift)
	if first.x > second.x || first.y > second.y || first.z > second.z {
		direction++
	}
	return direction
}

// store 职责：只覆盖目标边的两位静态状态；使用：原几何计算完成之后；边界：调用方保证slot有效且没有原生端口权限。
func (cache *denseIntegerEdgeCache) store(slot int, shift uint, clear bool) {
	state := byte(1)
	if clear {
		state = 2
	}
	cache.states[slot] = cache.states[slot]&^(byte(3)<<shift) | state<<shift
}

// denseFractionalEdges 职责：缓存普通整数邻边表之外的静态净空；使用：半格端口及分数接驳；边界：原生端口权限和动态占位均不可复用。
type denseFractionalEdges struct {
	// half 存储能够逐轴无损表示的半格端点对。
	half map[uint64]bool
	// other 为半格之外的坐标保留原始双精度键。
	other map[[2]vector]bool
}

// denseHalfGridPoint 职责：将半格坐标无损压入一个 32 位字；使用：低层接驳静态缓存；边界：水平各 12 位，高度 8 位，非精确半格直接回退。
func denseHalfGridPoint(p vector) (uint32, bool) {
	x, y, z := int32(p.x*2), int32(p.y*2), int32(p.z*2)
	if float64(x) != p.x*2 || float64(y) != p.y*2 || float64(z) != p.z*2 ||
		x < -2048 || x >= 2048 || y < -2048 || y >= 2048 || z < -128 || z >= 128 {
		return 0, false
	}
	return uint32(x+2048)<<20 | uint32(y+2048)<<8 | uint32(z+128), true
}

// lookup 职责：以规范端点顺序查询静态边并返回回写键；使用：两端相同精度且已排序；边界：出界或带尾数的坐标不会舍入到相邻半格。
func (edges *denseFractionalEdges) lookup(points [2]vector) (packed uint64, halfGrid, clear, known bool) {
	a, okA := denseHalfGridPoint(points[0])
	b, okB := denseHalfGridPoint(points[1])
	if okA && okB {
		key := uint64(a)<<32 | uint64(b)
		clear, known = edges.half[key]
		return key, true, clear, known
	}
	clear, known = edges.other[points]
	return 0, false, clear, known
}

// store 职责：保存已完成的静态检查；使用：只写无权限的边；边界：两表共用原有的总容量上限。
func (edges *denseFractionalEdges) store(points [2]vector, key uint64, half, clear bool) {
	if len(edges.half)+len(edges.other) >= 131072 {
		return
	}
	if half {
		if edges.half == nil {
			// 仅在确有半格接驳时预留首批边，避免多数门户逐级增长；稀疏分数坐标仍按需分配。
			edges.half = make(map[uint64]bool, 256)
		}
		edges.half[key] = clear
		return
	}
	if edges.other == nil {
		edges.other = make(map[[2]vector]bool)
	}
	edges.other[points] = clear
}
