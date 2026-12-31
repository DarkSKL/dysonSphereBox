package engine

// 文件职责：计算圆形陨坑与椭圆扰动。使用：四号和十号地形。边界：复用固定中心数组。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import "math"

// circular 职责：计算圆形陨坑。使用：四号地形。边界：取重叠区域最大高度。
func (a *planetAlgorithm) circular(x, y, z float64) float64 {
	lo := a.n1.fbm(x*.007, y*.007, z*.007, 4, .45, 1.8) * 1.5
	hi := a.n2.fbm(x*.007*5, y*.007*5, z*.007*5, 4, .5, 2) * .2
	h := 0.
	for i := range a.pits {
		c := &a.pits[i]
		dx, dy, dz := c.x-x, c.y-y, c.z-z
		d := dx*dx + dy*dy + dz*dz
		if d > c.r2 {
			continue
		}
		t := max(d/c.r2+hi*1.2, 0)
		sq := t * t
		f := max(-15*(sq*t)+(131./6)*sq-(113./15)*t+.7+hi, 0)
		h = max(h, f*f*c.h)
	}
	return 200 + (h + (lo*.08 + hi*2) + .2) + .1
}

// elliptic 职责：融合椭圆陨坑和湍流。使用：十号地形。边界：返回未叠加裂隙的高度。
func (a *planetAlgorithm) elliptic(x, y, z float64) float64 {
	n := a.n2.fbm(x*.007*5, y*.007*5, z*.007*5, 4, .5, 2)
	h := 0.
	for i := range 10 {
		c := &a.pits[i]
		dx, dy, dz := c.x-x, c.y-y, c.z-z
		d := ((n+1)/2*4.8 + .2) * (c.ecc*dx*dx + dy*dy + dz*dz)
		if d >= c.r2 {
			continue
		}
		t := 1 - (1 - math.Sqrt(d/c.r2))
		h = max(h, c.h*max(0, 1-t*t*t*t+n*.2*2))
	}
	x, y, z = warp(x, y, z, 2)
	x *= .007
	y *= .007
	z *= .007
	f := math.Pow((a.n1.fbm(x*.6, y*.6, z*.6, 4, .5, 1.8)+1)*.5, 1.3)
	noise := (a.n2.fbm(x*6, y*6, z*6, 5, .5, 2)+1)/2*.25 - .1
	t := min(level(level(f, 1, 4), 1, 1), 1)
	if t <= .8 {
		if t > .4 {
			u := a.n2.noise(x*5*3, y*5, z*5) * .5 * .3
			t += a.n2.fbm(x*5*3+u, y*5+u, z*5+u, 5, .5, 2) * .1
		} else {
			t += noise
		}
	}
	return max(t*2.5-t*h, noise*2)
}
