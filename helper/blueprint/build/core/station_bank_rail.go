package build

// 文件职责：为闭合塔组确定机器、分拣器和三条平行带共用的列坐标。
// 使用：普通、叠层和周期模块仍按整格，密铺多塔按半格布列。边界：不改运输份额、槽号含义或分拣器档位。

import "math"

// stationBankRail 职责：描述一侧机排与真实抓取点的几何关系。使用：从近塔端向远端排布。边界：两排共用同一组列坐标。
type stationBankRail struct {
	// pitch 是包括用户附加间距在内的实际中心距。
	pitch float64
	// inset 是机器到中线的内收量，外侧供料带相应地内收两倍。
	inset float64
	// powerGap 在相邻的紧凑机群间保留地面供电位。
	powerGap bool
	// halfGrid 决定真实带锚点的采样单位。
	halfGrid bool
}

// stationRailGeometry 职责：把已有机型节距与传送带采样格统一。使用：建带前只计算一次。边界：仅收紧已核对的相向熔炉，普通机距和用户附加间距保持不变。
func (b *builder) stationRailGeometry(kind int, conf geometry, compact bool) (stationBankRail, error) {
	extra := b.setting.extraSpace(kind)
	if !compact || kind != 1 {
		return stationBankRail{pitch: machineSpacing(kind, conf, extra)}, nil
	}
	// 以双排相向机列的近端净距为限，按四分之一格内收，抓取点仍落在半格上。
	inset := math.Max(0, math.Floor((1+conf.Lack-.92)*4)/4)
	if b.policy.density == densityStandard {
		return stationBankRail{pitch: machineSpacing(kind, conf, extra), inset: inset}, nil
	}
	pitch, err := distributorRailPitch(kind, extra)
	if err != nil {
		return stationBankRail{}, err
	}
	power := b.setting.NeedPower == nil || *b.setting.NeedPower
	return stationBankRail{pitch: pitch, inset: inset, powerGap: power && extra == 0, halfGrid: true}, nil
}

// column 职责：计算机列相对起点的横坐标。使用：机器与所有抓取点共用。边界：一格电塔空位按四列周期插入，靠塔首组三列。
func (s stationBankRail) column(i int) float64 {
	x := float64(i) * s.pitch
	if s.powerGap {
		x += float64((i + 1) / 4)
	}
	return x
}

// track 职责：以实际抓取点为锚，按安全跨度插入必要的带节。使用：返回物理路径和按排、列索引的抓取点。边界：保留两端切向，空隙内不设虚拟抓取点。
// 逻辑流：1. 求每排末端与采样精度 => 2. 标记真实分拣器槽 => 3. 在相邻锚点间均布带节并回填引用。
func (s stationBankRail) track(b *builder, start int, x, y, step float64, slots, counts []int) ([]*placed, [][]*placed) {
	scale := 1
	if s.halfGrid {
		scale = 2
	}
	index := func(i, slot int) int { return int(s.column(i)*float64(scale)) + (start+slot)*scale }
	end := scale
	for side, count := range counts {
		end = max(end, index(count-1, slots[side]))
	}
	anchors := make([]bool, end+1)
	for side, count := range counts {
		for i := 0; i < count; i++ {
			anchors[index(i, slots[side])] = true
		}
	}
	path, lookup := b.groundTrackNodes(anchors, y, step, scale)
	shift(path, x, 0, 0)
	rows := make([][]*placed, len(counts))
	for side, count := range counts {
		rows[side] = make([]*placed, count)
		for i := 0; i < count; i++ {
			rows[side][i] = lookup[index(i, slots[side])]
		}
	}
	return path, rows
}

// lead 职责：把原料塔口与同列直带等距接通。使用：内收后的供料带使用实际步长。边界：塔口与轨道不共列时保留正交折线，首尾不重复造带。
func (s stationBankRail) lead(from, to vector, step float64) []vector {
	if s.inset == 0 || from.x != to.x || from.y == to.y {
		return manhattan(from, to, false)
	}
	segments := int(math.Ceil(math.Abs(to.y-from.y) / step))
	points := make([]vector, segments+1)
	for i := range points {
		points[i] = vector{x: from.x, y: from.y + (to.y-from.y)*float64(i)/float64(segments)}
	}
	return points
}
