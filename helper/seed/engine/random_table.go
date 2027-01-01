package engine

// 文件职责：预计算球面正态向量。使用：陨坑与椭圆地形共用。边界：全局只读并延迟初始化。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"math"
	"sync"
)

// normalTable 职责：保存固定种子查表。使用：按十六位下标读取。边界：仅通过初始化锁写入一次。
var normalTable struct {
	once   sync.Once
	points [65536][3]float64
}

// buildNormals 职责：生成球内正态样本。使用：初始化查表。边界：采用系统随机数的二十一位偏移。
func buildNormals() {
	r := newRand(1001)
	r.j = 21
	for i := range normalTable.points {
		for {
			x, y, z := r.next()*2-1, r.next()*2-1, r.next()*2-1
			n := math.Sqrt(-2*math.Log(1-r.next())) * math.Sin(r.next()*math.Pi*2)
			d := x*x + y*y + z*z
			if math.Abs(n) <= 5 && d >= 1e-6 && d <= 1 {
				k := n / math.Sqrt(d)
				normalTable.points[i] = [3]float64{x * k, y * k, z * k}
				break
			}
		}
	}
}

// crater 职责：保存陨坑形状。使用：地形四和十使用。边界：半径存平方。
type crater struct{ x, y, z, r2, h, ecc float64 }

// craters 职责：生成陨坑中心及形状。使用：消耗剩余地形随机序列。边界：圆形八十个，椭圆十个。
func (a *planetAlgorithm) craters(r *DotNet35Random) {
	normalTable.once.Do(buildNormals)
	seed := uint16(r.seed())
	n := 80
	if a.id == 10 {
		n = 10
	}
	for i := range n {
		seed++
		v := normalTable.points[seed]
		m := math.Sqrt(dist2(v, [3]float64{}))
		c := &a.pits[i]
		c.x, c.y, c.z = v[0]/m*200, v[1]/m*200, v[2]/m*200
		if m <= 1e-5 {
			c.x, c.y, c.z = 0, 0, 0
		}
		width := float32(m*8 + 8)
		if a.id == 10 {
			width = float32(r.next()*10 + 40)
			if r.next() <= .5 {
				c.ecc = r.next()*(float64(1./3)-.2) + .2
			} else {
				c.ecc = r.next()*2 + 3
			}
			c.h = r.next() + 1
		} else {
			c.h = r.next()*.4 + .2
		}
		c.r2 = float64(width * width)
	}
}
