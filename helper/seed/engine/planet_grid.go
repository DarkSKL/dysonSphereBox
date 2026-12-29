package engine

// 文件职责：预计算行星球面网格与散列。使用：地形采样共享。边界：首次调用后只读。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"math"
	"sync"
)

// stride 职责：固定网格行宽。使用：按象限展开。边界：对应半径二百。
const stride = 402

// gridSize 职责：网格顶点数。使用：分配高度缓存。边界：包含拼接边。
const gridSize = stride * stride

// planetGrid 职责：数据与初始化锁。使用：所有工作区共享。边界：通过初始化锁发布。
type planetGrid struct {
	once     sync.Once
	vertices [gridSize]vec
	index    [60000]int32
}

// buildGrid 职责：插值八个球面三角形。使用：首次模拟调用。边界：散列冲突保留首点。
func (grid *planetGrid) buildGrid(wasm bool) {
	poles := [6]vec{{1, 0, 0}, {-1, 0, 0}, up, {0, -1, 0}, {0, 0, 1}, {0, 0, -1}}
	faces := [8][4]int{{2, 0, 4, 7}, {3, 4, 0, 5}, {2, 4, 1, 6}, {3, 1, 4, 4}, {2, 1, 5, 2}, {3, 5, 1, 0}, {2, 5, 0, 3}, {3, 0, 5, 1}}
	for i := range grid.index {
		grid.index[i] = -1
	}
	for i := range gridSize {
		x, y := i%stride, i/stride
		face := (x/201 + y/201*2) * 2
		x %= 201
		y %= 201
		a, b := 200-x, y
		if x < y {
			face++
			a, b = x, 200-y
		}
		t, k := float32(b)/200, float32(0)
		if b < 200 {
			k = float32(a) / float32(200-b)
		}
		f := faces[face]
		c := poles[f[2]]
		v := poles[f[0]].slerp(c, t, wasm).slerp(poles[f[1]].slerp(c, t, wasm), k, wasm)
		grid.vertices[i] = v
		idx := positionHash(v, f[3])
		if grid.index[idx] == -1 {
			grid.index[idx] = int32(i)
		}
	}
	for i := 1; i < len(grid.index); i++ {
		if grid.index[i] == -1 {
			grid.index[i] = grid.index[i-1]
		}
	}
}

// trans 职责：映射投影比值。使用：计算五十格索引。边界：限制到合法边界。
func trans(x float32) int {
	return clamp(int((math.Sqrt(float64(x)+.23)-.47958320379257204)/.62947052717208862*50), 0, 49)
}

// positionHash 职责：定位近邻起点。使用：构表和地形查询共用。边界：零向量回退原点。
func positionHash(v vec, c int) int {
	if c == 0 {
		if v.x > 0 {
			c++
		}
		if v.y > 0 {
			c += 2
		}
		if v.z > 0 {
			c += 4
		}
	}
	x, y, z := abs32(v.x), abs32(v.y), abs32(v.z)
	switch {
	case max(x, y, z) < 1e-6:
		return 0
	case x >= y && x >= z:
		return c*7500 + trans(z/x) + 50*trans(y/x)
	case y >= z:
		return c*7500 + 2500 + trans(x/y) + 50*trans(z/y)
	default:
		return c*7500 + 5000 + trans(x/z) + 50*trans(y/z)
	}
}

// sharedGrids 职责：按浮点口径缓存网格。使用：首次采样时初始化。边界：发布后全局只读。
var sharedGrids [2]planetGrid
