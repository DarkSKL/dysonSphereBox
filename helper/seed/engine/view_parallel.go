package engine

// 文件职责：为星系与适建区域查询复用原生工作区。使用：仅详情路径启用并行。边界：不在扫描工作协程内嵌套并发。

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// viewPool 职责：复用查看请求的大块行星存储。使用：每个请求独占到投影结束。边界：结果切片不引用工作区。
var viewPool = sync.Pool{New: func() any { return new(GalaxyWorkspace) }}

// terrainPool 职责：复用高度缓存和噪声排列。使用：每个模拟协程独占一份。边界：网格由口径决定，代号隔离新旧星球。
var terrainPool = sync.Pool{New: func() any { return new(planetRawData) }}

// parallelView 职责：按核数动态分配独立星体或顶点段。使用：调用协程参与计算。边界：本批最多使用当前可用核数，全部结束后才返回。
func parallelView(tasks int, fn func(int, int)) {
	n := min(tasks, runtime.GOMAXPROCS(0), 64)
	if n <= 1 {
		for i := range tasks {
			fn(0, i)
		}
		return
	}
	var cursor atomic.Int32
	run := func(worker int) {
		for {
			idx := int(cursor.Add(1)) - 1
			if idx >= tasks {
				return
			}
			fn(worker, idx)
		}
	}
	var wg sync.WaitGroup
	for worker := 1; worker < n; worker++ {
		wg.Go(func() { run(worker) })
	}
	run(0)
	wg.Wait()
}

// simulateView 职责：并行填充每颗恒星的附加字段。使用：所有依赖宜居配额的准备完成后调用。边界：单颗恒星仅由一个工作协程写入。
// 逻辑流：按需借用私有地形缓存，分派恒星，逐行星模拟并立即复用岩层高度，等待所有写入后归还缓存。
func (w *GalaxyWorkspace) simulateView(g *GalaxyView, actual, land bool) {
	var data [64]*planetRawData
	parallelView(len(g.Stars), func(worker, i int) {
		d := data[worker]
		if d == nil {
			d = terrainPool.Get().(*planetRawData)
			d.wasm = w.raw.wasm
			data[worker] = d
		}
		s := &w.stars[i]
		stars := &g.Stars[i]
		for j := range s.count {
			p := &s.planets[j]
			q := &stars.Planets[j]
			if actual && !p.gas {
				d.simulatePrepared(s, p, VeinNone)
				q.ActualVeins = p.actualView(len(q.Veins))
			}
			if land {
				percent := d.landPercent(p)
				q.LandPercent = &percent
			}
		}
	})
	for _, d := range data {
		if d != nil {
			terrainPool.Put(d)
		}
	}
}

// actualView 职责：复制有效矿物到独立结果。使用：完整模拟成功后调用。边界：按编号有序输出，不泄漏可复用缓存。
func (p *planetSlot) actualView(capacity int) []ActualVeinView {
	out := make([]ActualVeinView, 0, capacity)
	for k := VeinIron; k <= VeinMag; k++ {
		if p.actual[k].Amount > 0 {
			out = append(out, p.actual[k])
		}
	}
	return out
}

// landForStar 职责：并行统计单恒星的适建顶点。使用：均匀切分有海洋的固态行星。边界：不需要计算的星球直接返回，整数合并后仅做一次除法。
// 逻辑流：每颗有海行星初始化一次算法，拆成不相交的顶点段，独立计数，原序合并并释放缓存。
func (w *GalaxyWorkspace) landForStar(s *starSlot) []float64 {
	out := make([]float64, s.count)
	var work [6]*planetRawData
	var ids [6]int
	count := 0
	for i := range s.count {
		p := &s.planets[i]
		if p.gas {
			continue
		}
		if p.algo == 7 || p.theme.WaterItemID == 0 {
			out[i] = 100
			continue
		}
		d := terrainPool.Get().(*planetRawData)
		d.wasm = w.raw.wasm
		d.prepare(p)
		work[count] = d
		ids[count] = i
		count++
	}
	if count == 0 {
		return out
	}
	const chunk = 2048
	const chunks = (gridSize + chunk - 1) / chunk
	var totals [6]atomic.Int32
	parallelView(count*chunks, func(_, job int) {
		i := job % count
		start := job / count * chunk
		d := work[i]
		var n int32
		for v := start; v < min(start+chunk, gridSize); v++ {
			if d.height(v) >= 20000 {
				n++
			}
		}
		totals[i].Add(n)
	})
	for i := range count {
		out[ids[i]] = float64(totals[i].Load()) * 100 / gridSize
		terrainPool.Put(work[i])
	}
	return out
}
