package conveyor

// 文件职责：在已恢复的真实输出图上，区分同高正交或斜穿、同线重叠、不同层跨越与合法共用端点。
// 使用：同一编码区域的局部坐标才作平面比较。用中心格索引排除远离的线段。
// 边界：软指标只度量中心线，不推断游戏的动态货物碰撞或校验场景中其他建筑。

import (
	"context"
	"math"
)

// Track 职责：表示一个带节点及其唯一输出；使用：端点与方向通过同一数组下标关联；边界：没有本区出边时 Next 为负。
type Track struct {
	X, Y, Z float64
	Next    int
	Area    int8
}

// Contacts 职责：按独立实物段对累计同高接触；使用：择优和诊断；边界：不统计共用带头与竖直段。
type Contacts struct {
	// First、Second 记录首组实物段各自的起始节点。有共线重叠时优先记录重叠段。
	First, Second int
	Crossings     int
	// Vertical 职责：统计与原地升降段共用同一空间点的独立带段对。使用：同区诊断；边界：排除共享节点的正常接续，端点碰端点不计。
	Vertical int
	Overlap  float64
}

// contactEpsilon 职责：处理局部格坐标的单精度舍入。使用：接触和插值比较。边界：不替代硬碰撞的精度要求。
const contactEpsilon = 1e-5

// contactBin 职责：定位带段中点；使用：以全图最大单轴跨度为格边长；边界：不同编码区独立索引。
type contactBin struct {
	x, y int
	area int8
}

// throughVertex 职责：判断交点在现有带头时前后方向是否跨过另一条线；使用：将贯穿接触计到出边；边界：端口、分叉、相切以及垂直升降不作为横穿。
func throughVertex(tracks []Track, prev []int, i int, x, y float64) bool {
	k := prev[i] - 1
	if k < 0 {
		return false
	}
	p := &tracks[i]
	a, b := &tracks[k], &tracks[p.Next]
	left := (a.X-p.X)*y - (a.Y-p.Y)*x
	right := (b.X-p.X)*y - (b.Y-p.Y)*x
	return left*right < -contactEpsilon*contactEpsilon
}

// postContact 职责：求竖直段与另一段是否在同一高度相遇。使用：单独检测纯升降导致的退化投影。
// 边界：双竖直段要求重叠具有正长度，其他段优先用变化更大的平面轴插值，端点互接不计。
func postContact(a, b, c, d *Track) bool {
	lo, hi := min(a.Z, b.Z), max(a.Z, b.Z)
	if hi-lo <= contactEpsilon {
		return false
	}
	u, v := d.X-c.X, d.Y-c.Y
	if math.Abs(u)+math.Abs(v) <= contactEpsilon {
		return math.Abs(a.X-c.X) <= contactEpsilon && math.Abs(a.Y-c.Y) <= contactEpsilon && min(hi, max(c.Z, d.Z))-max(lo, min(c.Z, d.Z)) > contactEpsilon
	}
	var t float64
	if math.Abs(u) > math.Abs(v) {
		t = (a.X - c.X) / u
	} else {
		t = (a.Y - c.Y) / v
	}
	if t < -contactEpsilon || t > 1+contactEpsilon || math.Abs(c.X+t*u-a.X) > contactEpsilon || math.Abs(c.Y+t*v-a.Y) > contactEpsilon {
		return false
	}
	h := c.Z + t*(d.Z-c.Z)
	if h < lo-contactEpsilon || h > hi+contactEpsilon {
		return false
	}
	return t > contactEpsilon && t < 1-contactEpsilon || h > lo+contactEpsilon && h < hi-contactEpsilon
}

// contactPair 职责：对有包络交集、无共享实体的两段计算同高交点或重线长度；使用：对斜坡按交点插值；边界：共线重叠需在重叠区的两端均等高。
func contactPair(all []Track, prev []int, i, j int, out *Contacts) {
	a, b := &all[i], &all[all[i].Next]
	c, d := &all[j], &all[all[j].Next]
	if max(a.X, b.X)+contactEpsilon < min(c.X, d.X) || max(c.X, d.X)+contactEpsilon < min(a.X, b.X) ||
		max(a.Y, b.Y)+contactEpsilon < min(c.Y, d.Y) || max(c.Y, d.Y)+contactEpsilon < min(a.Y, b.Y) ||
		max(a.Z, b.Z)+contactEpsilon < min(c.Z, d.Z) || max(c.Z, d.Z)+contactEpsilon < min(a.Z, b.Z) {
		return
	}
	x, y := b.X-a.X, b.Y-a.Y
	u, v := d.X-c.X, d.Y-c.Y
	if math.Abs(x)+math.Abs(y) <= contactEpsilon || math.Abs(u)+math.Abs(v) <= contactEpsilon {
		if math.Abs(x)+math.Abs(y) > contactEpsilon {
			a, b, c, d = c, d, a, b
		}
		if postContact(a, b, c, d) {
			if out.Vertical == 0 && out.Crossings == 0 && out.Overlap == 0 {
				out.First, out.Second = j, i
			}
			out.Vertical++
		}
		return
	}
	ox, oy := c.X-a.X, c.Y-a.Y
	det := x*v - y*u
	if math.Abs(det) > contactEpsilon {
		s, t := (ox*v-oy*u)/det, (ox*y-oy*x)/det
		if s < -contactEpsilon || s >= 1-contactEpsilon || t < -contactEpsilon || t >= 1-contactEpsilon {
			return
		}
		if math.Abs((a.Z+s*(b.Z-a.Z))-(c.Z+t*(d.Z-c.Z))) > contactEpsilon {
			return
		}
		if s <= contactEpsilon && !throughVertex(all, prev, i, u, v) || t <= contactEpsilon && !throughVertex(all, prev, j, x, y) {
			return
		}
		if out.Crossings == 0 && out.Overlap == 0 {
			out.First, out.Second = j, i
		}
		out.Crossings++
		return
	}
	if math.Abs(ox*y-oy*x) > contactEpsilon {
		return
	}
	n := x*x + y*y
	if n <= contactEpsilon*contactEpsilon {
		return
	}
	start := (ox*x + oy*y) / n
	delta := (u*x + v*y) / n
	if math.Abs(delta) < contactEpsilon {
		return
	}
	lo, hi := max(0, min(start, start+delta)), min(1, max(start, start+delta))
	if hi-lo <= contactEpsilon {
		return
	}
	// 共线投影中的相反坡度可能在带段内部交换高度。只有两端高度差均为零才是连续重叠。
	// 按重合区间的端值判断一次，不把线性插值误差或端点接续重复计入。
	heightDelta := func(s float64) float64 {
		t := (s - start) / delta
		return (a.Z + s*(b.Z-a.Z)) - (c.Z + t*(d.Z-c.Z))
	}
	left, right := heightDelta(lo), heightDelta(hi)
	if math.Abs(left) > contactEpsilon || math.Abs(right) > contactEpsilon {
		if min(left, right) < -contactEpsilon && max(left, right) > contactEpsilon {
			if out.Crossings == 0 && out.Overlap == 0 && out.Vertical == 0 {
				out.First, out.Second = j, i
			}
			out.Crossings++
		}
		return
	}
	if out.Overlap == 0 {
		out.First, out.Second = j, i
	}
	out.Overlap += (hi - lo) * math.Sqrt(n)
}

// Inspect 职责：把每条非竖直段登记一次，只与中点附近的已登记带段比较；使用：完整带图；边界：不依赖输入排列顺序，不生成实体，取消时不返回部分统计。
// 逻辑流：1. 建立前驱与最大单轴跨度 => 2. 邻桶筛选实物段对 => 3. 按交点插值，记录首个可定位的证据。
func Inspect(ctx context.Context, all []Track) (Contacts, error) {
	var out Contacts
	work := make([]int, len(all)*2)
	prev, chain := work[:len(all)], work[len(all):]
	width := 1.
	count := 0
	done := ctx.Done()
	for i := range all {
		if i&255 == 0 {
			select {
			case <-done:
				return Contacts{}, ctx.Err()
			default:
			}
		}
		a := &all[i]
		if a.Next < 0 || a.Next >= len(all) || a.Area != all[a.Next].Area || i == a.Next {
			continue
		}
		if prev[a.Next] == 0 {
			prev[a.Next] = i + 1
		} else {
			prev[a.Next] = -1
		}
		b := &all[a.Next]
		width = max(width, math.Abs(a.X-b.X), math.Abs(a.Y-b.Y))
		count++
	}
	if count < 2 {
		return out, nil
	}
	scale := .5 / (width + contactEpsilon)
	heads := make(map[contactBin]int, count/2)
	for i := range all {
		if i&63 == 0 {
			select {
			case <-done:
				return Contacts{}, ctx.Err()
			default:
			}
		}
		a := &all[i]
		if a.Next < 0 || a.Next >= len(all) || a.Area != all[a.Next].Area {
			continue
		}
		b := &all[a.Next]
		if math.Abs(a.X-b.X)+math.Abs(a.Y-b.Y)+math.Abs(a.Z-b.Z) <= contactEpsilon {
			continue
		}
		bx, by := int(math.Floor((a.X+b.X)*scale)), int(math.Floor((a.Y+b.Y)*scale))
		for x := bx - 1; x <= bx+1; x++ {
			for y := by - 1; y <= by+1; y++ {
				for k := heads[contactBin{x, y, a.Area}]; k > 0; k = chain[k-1] {
					j := k - 1
					if a.Next == j || all[j].Next == i || all[j].Next == a.Next {
						continue
					}
					contactPair(all, prev, i, j, &out)
				}
			}
		}
		key := contactBin{bx, by, a.Area}
		chain[i], heads[key] = heads[key], i+1
	}
	return out, nil
}
