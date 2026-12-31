package engine

// 文件职责：维护星系工作区与坐标随机游走。使用：每个扫描协程独占复用。边界：不生成名称或分配结果。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"math"
	"math/bits"
)

// GalaxyWorkspace 职责：复用恒星槽、行星与地形缓存。使用：传入已编译计划。边界：同一实例不可并发访问。
type GalaxyWorkspace struct {
	// 热区按字段连续存储。种子切换只清掩码，冷区由首次访问者覆盖。
	starSeed                                                   [64]int32
	starKind                                                   [64]StarType
	starSpecial                                                [64]float32
	readyMask, lumMask, dysonMask, hiveMask, systemMask        uint64
	orbitScanMask, orbitFullMask, habMask, themeMask, coefMask uint64
	scaleMask                                                  uint64
	kindMasks                                                  [5]uint64 // 按星型汇聚的索引位图
	desc                                                       GameDesc
	seq                                                        shortRand // 恒星流按需直读，无需预先物化所有星种
	poseSeed                                                   int32
	positioned                                                 bool
	themed, habitable                                          int // 顺序推进到的宜居水位和累计数量
	poses                                                      [256][3]float64
	stars                                                      [64]starSlot
	planetRows                                                 [64][6]planetSlot
	veinsByStar                                                [64][6]planetVeins
	raw                                                        planetRawData
}

// reset 职责：刷新星系骨架。使用：每颗种子调用一次。边界：延迟生成位置和恒星物理参数。
// 逻辑流：抽取坐标种子、分配特殊星型、复位各槽的有效性标志，保留行星缓存。
func (w *GalaxyWorkspace) reset(seed int32, d GameDesc) {
	w.desc = d
	w.readyMask, w.lumMask, w.dysonMask, w.hiveMask, w.systemMask = 0, 0, 0, 0, 0
	w.orbitScanMask, w.orbitFullMask, w.habMask, w.themeMask, w.coefMask, w.scaleMask = 0, 0, 0, 0, 0, 0
	w.themed, w.habitable, w.positioned = 0, 0, false
	w.seq = short(seed)
	w.poseSeed = int32(w.seq.at(0) * math.MaxInt32)
	n := d.StarCount
	// 支持星数下，黑洞和中子星各自的向上取整参数始终在 [0.32,0.94] 内。
	bh, ns := n-1, n-2
	wd := ns - int(math.Ceil(float64(float32(.016*float64(n)+float64(float32(w.seq.at(3)))*.4))))
	group := (wd - 1) / int(math.Ceil(float64(float32(.013*float64(n)+float64(float32(w.seq.at(4)))*1.4))))
	clear(w.starKind[:n])
	clear(w.starSpecial[:n])
	w.starSpecial[3], w.starSpecial[wd-1] = -3, 4.65
	w.starKind[bh], w.starKind[ns] = BlackHole, NeutronStar
	var giants uint64
	for i := group / 2; i < wd; i += group {
		w.starKind[i] = GiantStar
		giants |= 1 << i
	}
	for i := wd; i < ns; i++ {
		w.starKind[i] = WhiteDwarf
	}
	w.kindMasks = [5]uint64{(uint64(1)<<wd - 1) &^ giants, giants, 1<<ns - 1<<wd, 1 << ns, 1 << bh}
}

// dist2 职责：计算欧氏距离平方。使用：碰撞和距离规则共用。边界：保持双精度。
func dist2(a, b [3]float64) float64 {
	x, y, z := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return x*x + y*y + z*z
}

// positions 职责：按需生成全部恒星坐标。使用：几何规则和资源系数调用。边界：只在本种子内复用。
// 逻辑流：创建初始游走点，依次尝试移动并排除碰撞，每四个采样保留一个。
func (w *GalaxyWorkspace) positions() {
	if w.positioned {
		return
	}
	w.positioned = true
	r := newRand(w.poseSeed)
	var heads [8][3]float64
	var near axisIndex
	near.insert(0, 0, 0)
	n, k := 1, 0
	step := func(pt *[3]float64) {
		for range 256 {
			x, y, z, u := r.next()*2-1, (r.next()*2-1)*.18, r.next()*2-1, r.next()
			sq := x*x + y*y + z*z
			if sq > 1 || sq < 1e-8 {
				continue
			}
			f := (u*(3.5-float64(2.3)) + 2) / math.Sqrt(sq)
			v := [3]float64{pt[0] + x*f, pt[1] + y*f, pt[2] + z*f}
			cx, cz := int(v[0]*2), int(v[2]*2)
			if !near.collides(&w.poses, v, cx, cz) {
				near.insert(n, cx, cz)
				w.poses[n] = v
				n++
				*pt = v
				return
			}
		}
	}
	for range int(r.next()*2 + 6) {
		before := n
		step(&heads[k])
		if before != n {
			k++
		}
	}
	target := 4 * w.desc.StarCount
	for range 256 {
		for j := range k {
			if r.next() <= .7 {
				step(&heads[j])
				if n == target {
					return
				}
			}
		}
	}
	// 极端情况下与上游从尾部逐个删除非四倍索引的顺序一致。
	for i := n - 1; i >= 0 && n > w.desc.StarCount; i-- {
		if i%4 != 0 {
			copy(w.poses[i:], w.poses[i+1:n])
			n--
		}
	}
	for i := w.desc.StarCount - 1; i >= 0; i-- {
		w.poses[i*4] = w.poses[i]
	}
}

// position 职责：取得恒星位置。使用：按零基索引访问。边界：跳过被抽稀的中间点。
func (w *GalaxyWorkspace) position(i int) [3]float64 {
	if i == 0 {
		return [3]float64{}
	}
	w.positions()
	return w.poses[i*4]
}

// resource 职责：计算资源系数。使用：气体与矿脉共用。边界：出生星固定为零点六。
func (w *GalaxyWorkspace) resource(s *starSlot) float32 {
	if w.coefMask&(1<<s.index) == 0 {
		w.coefMask |= 1 << s.index
		s.coef = .6
		if s.index != 0 {
			d := float32(math.Sqrt(dist2(w.position(s.index), [3]float64{}))) / 32
			if d > 1 {
				for range 5 {
					d = ln32(d) + 1
				}
			}
			if w.raw.wasm {
				s.coef *= pow32(7, d)
			} else {
				s.coef *= float32(math.Pow(7, float64(d)))
			}
		}
	}
	return s.coef
}

// axisIndex 职责：按半光年格子保存可能相撞的前序点。使用：一次游走独占。边界：坐标按低七位折叠只会增加候选。
type axisIndex struct{ x, z [128][4]uint64 }

// insert 职责：把点写入所属和前后四格的位图。使用：接受坐标后调用。边界：每个点占一个比特，两轴截断后相差不足二光年的点在各轴至多相隔四格。
func (a *axisIndex) insert(n, x, z int) {
	i, bit := n>>6, uint64(1)<<(n&63)
	for d := -4; d <= 4; d++ {
		a.x[(x+d)&127][i] |= bit
		a.z[(z+d)&127][i] |= bit
	}
}

// collides 职责：判定球形最小间距。使用：仅遍历两轴候选交集。边界：按原始加法顺序计算严格小于四的平方距离。
func (a *axisIndex) collides(poses *[256][3]float64, v [3]float64, x, z int) bool {
	xs, zs := &a.x[x&127], &a.z[z&127]
	masks := [4]uint64{xs[0] & zs[0], xs[1] & zs[1], xs[2] & zs[2], xs[3] & zs[3]}
	if masks[0]|masks[1]|masks[2]|masks[3] == 0 {
		return false
	}
	for j := 3; j >= 0; j-- {
		for m := masks[j]; m != 0; m &= m - 1 {
			p := &poses[uint8(64*j+bits.TrailingZeros64(m))]
			dx := p[0] - v[0]
			if math.Abs(dx) >= 2 {
				continue
			}
			dz := p[2] - v[2]
			if math.Abs(dz) >= 2 {
				continue
			}
			dy := p[1] - v[1]
			if dx*dx+dy*dy+dz*dz < 4 {
				return true
			}
		}
	}
	return false
}
