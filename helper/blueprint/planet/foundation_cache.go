package planet

// 文件职责：在一次规划中复用同星的整面地基。使用：只读存档施工请求。
// 边界：地形、纬格、保留障碍和泵口须一致。每次装配都按实物重验支脚。

import (
	"context"
	"slices"
	"sync"

	"DysonSphereBox/helper/blueprint"
)

// reformCells 以原版 500 行、每行最多 1000 格保存实际铺设范围。空切片表示没有铺地。
type reformCells []uint64

func newReformCells() reformCells {
	return make(reformCells, (500*1000+63)/64)
}

func (cells reformCells) add(key [2]int) {
	index := key[1]*1000 + key[0]
	cells[index/64] |= uint64(1) << (index % 64)
}

func (cells reformCells) contains(key [2]int) bool {
	index := key[1]*1000 + key[0]
	return cells[index/64]&(uint64(1)<<(index%64)) != 0
}

// foundationSource 只由已解析的存档提供，外部手工构造的地形回调不能参加复用。
type foundationSource struct {
	digest string
	tick   int64
}

type foundationCacheKey struct{}

// WithFoundationCache 为同一存档规划任务保留每星最近一次完整铺地，避免跨任务持有地形。
func WithFoundationCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, foundationCacheKey{}, &sync.Map{})
}

type foundationProjection struct {
	source    foundationSource
	step      float64
	bands     []band
	areas     []blueprint.Area
	obstacles []Obstacle
	cells     reformCells
	rects     []blueprint.ReformRect
	count     int
}

// matches 仅用于零经度整星投影。保护障碍包含存量、矿点、地热和本轮泵口。
func (p *foundationProjection) matches(source foundationSource, step float64, bands []band, areas []blueprint.Area, obstacles []Obstacle) bool {
	return p.source == source && p.step == step && slices.Equal(p.bands, bands) &&
		slices.Equal(p.areas, areas) && slices.Equal(p.obstacles, obstacles)
}

// result 只读共享掩码。矩形交给本次蓝图独占，防止后续编码和分册污染缓存。
func (p *foundationProjection) result(ctx context.Context, req Request) (*blueprint.ReformData, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if err := checkFinalSupport(ctx, req, p.cells, p.step); err != nil {
		return nil, 0, err
	}
	if p.count == 0 {
		return nil, 0, nil
	}
	return &blueprint.ReformData{Rects: slices.Clone(p.rects)}, p.count, nil
}
