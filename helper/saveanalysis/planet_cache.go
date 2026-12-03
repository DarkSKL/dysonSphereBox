package saveanalysis

// 文件职责：在一个已解析存档内按需准备单星的基础高度和施工详情。
// 使用：资源精算、工区采样和实体生成共享只读数据；边界：新快照有独立缓存，取消的计算可重试。

import (
	"context"
	"sync"

	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// planetCache 按真实星球 ID 保存只读成果；不同星球可并行准备。
type planetCache[T any] struct {
	entries sync.Map
}

// planetCacheEntry 用可取消的单星锁保护首次计算及发布；只有完整结果才设置 ready。
type planetCacheEntry[T any] struct {
	gate  chan struct{}
	value T
	ready bool
}

// load 合并同星并发冷查询；计算者取消后等待者可用自己的上下文重新计算。
func (c *planetCache[T]) load(ctx context.Context, id int64, build func() (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	found, ok := c.entries.Load(id)
	if !ok {
		found, _ = c.entries.LoadOrStore(id, &planetCacheEntry[T]{gate: make(chan struct{}, 1)})
	}
	entry := found.(*planetCacheEntry[T])
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case entry.gate <- struct{}{}:
		defer func() { <-entry.gate }()
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if !entry.ready {
		value, err := build()
		if err != nil {
			return zero, err
		}
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		entry.value, entry.ready = value, true
	}
	return entry.value, nil
}

// planetHeights 返回快照不可变的原始高程；后续铺地和矿物占用仍由各施工候选判断。
func (s *Snapshot) planetHeights(ctx context.Context, id int64) (galaxy.HeightGrid, bool, error) {
	grid, err := s.terrainGrids.load(ctx, id, func() (galaxy.HeightGrid, error) {
		grid, _, err := galaxy.TerrainHeightsContext(ctx, s.terrainPlanets[id], s.themes[id])
		return grid, err
	})
	return grid, grid.Precision != 0, err
}

// PlanningPlanetDetail 返回同档共享的只读施工详情；布局与陆面采样只读其切片，独立编辑使用 PlanetResourceDetailContext。
func (s *Snapshot) PlanningPlanetDetail(ctx context.Context, id int64) (PlanetResourceDetail, error) {
	return s.planningDetails.load(ctx, id, func() (PlanetResourceDetail, error) {
		return s.planetResourceDetail(ctx, id)
	})
}
