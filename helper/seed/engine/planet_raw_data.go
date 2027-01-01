package engine

// 文件职责：按需缓存顶点高度。使用：模拟矿量与适建面积查询。边界：每个工作区独占可写缓存。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// planetRawData 职责：保留地形算法和量化高度。使用：跨行星复用。边界：用代号隔离不同星球。
type planetRawData struct {
	wasm  bool // 选择旧版浮点网格
	algo  planetAlgorithm
	epoch uint32
	cache []uint32 // 高十六位为行星代号，低十六位为厘米高度
}

// prepare 职责：建立当前行星地形参数。使用：首次访问才分配缓存。边界：代号回绕时清空。
func (d *planetRawData) prepare(p *planetSlot) {
	i := 0
	if d.wasm {
		i = 1
	}
	d.algo.grid = &sharedGrids[i]
	d.algo.grid.once.Do(func() { d.algo.grid.buildGrid(d.wasm) })
	if d.cache == nil {
		d.cache = make([]uint32, gridSize)
	}
	d.epoch++
	if d.epoch == 1<<16 {
		clear(d.cache)
		d.epoch = 1
	}
	d.algo.prepare(p)
}

// height 职责：查询顶点厘米高度。使用：近邻采样及面积统计。边界：先截断再加权。
func (d *planetRawData) height(i int) float32 {
	h := d.cache[i]
	if h>>16 == d.epoch {
		return float32(uint16(h))
	}
	return d.fillHeight(i)
}

// fillHeight 职责：填充一次缓存缺失的量化高度。使用：与缓存命中分离，便于热路径内联。边界：并行任务只写各自的顶点段。
func (d *planetRawData) fillHeight(i int) float32 {
	h := uint16(d.algo.height(i) * 100)
	d.cache[i] = d.epoch<<16 | uint32(h)
	return float32(h)
}

// queryRadiusSq 职责：保留邻域上界。使用：比较单精度平方距离。边界：此常量向上舍入，必须严格小于才能复现原双精度闭区间。
const queryRadiusSq = float32((math.Pi / 400 * 1.2) * (math.Pi / 400 * 1.2))

// heightWeight 职责：以倒数乘法计算近邻权重。使用：先对开方结果保留单精度舍入。边界：分母先转单精度再求双精度倒数，避免直接乘单精度倒数的二次舍入。
func heightWeight(sq float32) float32 {
	const invRadius = 1 / float64(float32(math.Pi/400*1.2))
	return 1 - float32(float64(sqrt32(sq))*invRadius)
}

// query 职责：加权查询地表高度。使用：输入已归一化的方向。边界：无命中使用零号顶点。
func (d *planetRawData) query(v vec) float32 {
	idx := int(d.algo.grid.index[positionHash(v, 0)])
	vertices := &d.algo.grid.vertices
	var weights, total float32
	for y := -1; y <= 3; y++ {
		start := idx + y*stride - 1
		for i := max(0, start); i < min(gridSize, start+5); i++ {
			sq := vertices[i].sub(v).sq()
			if sq < queryRadiusSq {
				w := heightWeight(sq)
				weights += w
				total += d.height(i) * w
			}
		}
	}
	if weights == 0 {
		return d.height(0) * .01
	}
	return total / weights * .01
}

// landPercent 职责：统计达到星球半径的顶点百分比。使用：仅星图主动请求时运行。边界：气态和无海洋按约定短路。
func (d *planetRawData) landPercent(p *planetSlot) float64 {
	if p.gas {
		return 0
	}
	if p.algo == 7 || p.theme.WaterItemID == 0 {
		return 100
	}
	if !p.simAll {
		d.prepare(p)
	}
	n := 0
	for i := range gridSize {
		if d.height(i) >= 20000 {
			n++
		}
	}
	return float64(n) * 100 / gridSize
}
