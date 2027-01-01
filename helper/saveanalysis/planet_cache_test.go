package saveanalysis

// 文件职责：核对同存档星面缓存的读写归属、并发及取消；不依赖外部游戏存档。

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// TestPlanetCacheRetry 验证取消中的计算不会发布半成品，同星后来的一组请求只执行一次成功计算。
func TestPlanetCacheRetry(t *testing.T) {
	var cache planetCache[int]
	ctx, cancel := context.WithCancel(t.Context())
	started, finished := make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := cache.load(ctx, 104, func() (int, error) {
			close(started)
			<-ctx.Done()
			return 12, ctx.Err()
		})
		finished <- err
	}()
	<-started
	waiter, stop := context.WithCancel(t.Context())
	stop()
	if _, err := cache.load(waiter, 104, func() (int, error) { return 0, nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("已取消的等待者返回 %v", err)
	}
	var calls atomic.Int32
	var group sync.WaitGroup
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			got, err := cache.load(t.Context(), 104, func() (int, error) {
				calls.Add(1)
				return 42, nil
			})
			if err != nil || got != 42 {
				t.Errorf("重试结果 %d，错误 %v", got, err)
			}
		}()
	}
	cancel()
	group.Wait()
	if err := <-finished; !errors.Is(err, context.Canceled) || calls.Load() != 1 {
		t.Fatalf("首轮错误 %v，完整计算 %d 次", err, calls.Load())
	}
}

// TestPlanningPlanetHeightsOwnership 核对施工共享原始高程，独立详情允许调用方修改，不会污染快照。
func TestPlanningPlanetHeightsOwnership(t *testing.T) {
	s := &Snapshot{
		worldView: WorldView{Planets: []PlanetLink{{PlanetID: 104, StarID: 1}}},
		themes:    map[int64]galaxy.SurfaceTheme{104: {ID: 1}},
		surfaces:  map[int64]*planetSurface{104: {}},
	}
	first, err := s.PlanningPlanetDetail(t.Context(), 104)
	if err != nil || len(first.Terrain.HeightCentimeters) == 0 {
		t.Fatalf("未取得施工高程：%v", err)
	}
	second, err := s.PlanningPlanetDetail(t.Context(), 104)
	if err != nil || &first.Terrain.HeightCentimeters[0] != &second.Terrain.HeightCentimeters[0] {
		t.Fatalf("同星未复用已准备的网格：%v", err)
	}
	public, err := s.PlanetResourceDetailContext(t.Context(), 104)
	if err != nil {
		t.Fatal(err)
	}
	height := first.Terrain.HeightCentimeters[0]
	public.Terrain.HeightCentimeters[0]++
	if second.Terrain.HeightCentimeters[0] != height {
		t.Fatal("详情调用者写入了共享高程")
	}
}
