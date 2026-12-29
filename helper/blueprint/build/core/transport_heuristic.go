package build

// 文件职责：在忽略三维障碍的平面图上计算走廊代价下界，避免软代价导致三维搜索泛洪。
// 使用：同一路线的相邻端口候选共用势场；边界：不产生可用路线，不绕过三维占位，预计算格数也受固定预算限制。

import (
	"context"
	"math"
)

// transportCorridorPotential 职责：保存一个占位版本的平面最短距离势场；使用：A* 一致下界；边界：忽略建筑和高度，不作实体连通证据。
type transportCorridorPotential struct {
	version, minX, minY, width, height int
	root                               [2]int
	distances                          []uint32
}

// 预计算最多 transportSearchLimit 个格，单边权重至多5。最高位保存走廊归属，余位足以精确存储四分之一格成本。
const (
	corridorDistanceFlag = uint32(1 << 31)
	corridorDistanceMask = corridorDistanceFlag - 1
)

// prepareTransportHeuristic 职责：以有界整数权重最短路强化走廊下界；使用：每路首个端口候选，邻格复用同一势场；边界：过大平面回退曼哈顿，不增加三维展开上限，取消不发布部分势场。
func (env *transportEnvironment) prepareTransportHeuristic(ctx context.Context, target vector) {
	if !env.preferCorridor || ctx.Err() != nil {
		return
	}
	root := beltColumn(target)
	if target.x != float64(root[0]) || target.y != float64(root[1]) {
		env.corridorPotential = nil
		return
	}
	if old := env.corridorPotential; old != nil && old.version == env.version && math.Abs(float64(old.root[0]-root[0]))+math.Abs(float64(old.root[1]-root[1])) <= 4 {
		return
	}
	env.corridorPotential = nil
	minX, minY := int(math.Floor(env.minimum.x)), int(math.Floor(env.minimum.y))
	width, height := int(math.Ceil(env.maximum.x))-minX+1, int(math.Ceil(env.maximum.y))-minY+1
	if width <= 0 || height <= 0 || width > transportSearchLimit/height || root[0] < minX || root[0] >= minX+width || root[1] < minY || root[1] >= minY+height {
		return
	}
	// 四周各补一格距离为零的哨兵。正边权无法改善这些值，展开时可按原方向直接加偏移。
	// 同一占位版本下的旧势场可能仍被局部走廊持有，只能复用已失效版本的存储。
	stride := width + 2
	size := stride * (height + 2)
	distances := env.retiredDistances
	env.retiredDistances = nil
	if cap(distances) < size {
		distances = make([]uint32, size)
	} else {
		distances = distances[:size]
		clear(distances[:stride])
		clear(distances[size-stride:])
	}
	field := &transportCorridorPotential{version: env.version, minX: minX, minY: minY, width: width, height: height, root: root, distances: distances}
	for y := 1; y <= height; y++ {
		row := distances[y*stride : (y+1)*stride]
		row[0], row[stride-1] = 0, 0
		for x := 1; x <= width; x++ {
			row[x] = corridorDistanceMask
		}
	}
	for column, occupied := range env.beltCorridors {
		x, y := column[0]-minX, column[1]-minY
		if occupied && x >= 0 && x < width && y >= 0 && y < height {
			field.distances[(y+1)*stride+x+1] |= corridorDistanceFlag
		}
	}
	start := (root[1]-minY+1)*stride + root[0] - minX + 1
	field.distances[start] &= corridorDistanceFlag
	// 权重只可能为四分之一格的 4/5，使用六个循环桶，避免为每格分配堆节点。
	var buckets [6][]uint32
	buckets[0] = append(buckets[0], uint32(start))
	pending, expanded := 1, 0
	distance := uint32(0)
	for pending > 0 {
		if expanded%4096 == 0 && ctx.Err() != nil {
			return
		}
		bucket := distance % 6
		if len(buckets[bucket]) == 0 {
			distance++
			continue
		}
		last := len(buckets[bucket]) - 1
		index := int(buckets[bucket][last])
		buckets[bucket] = buckets[bucket][:last]
		pending--
		current := field.distances[index]
		if current&corridorDistanceMask != distance {
			continue
		}
		expanded++
		for _, offset := range [...]int{-1, stride, 1, -stride} {
			next := index + offset
			nextValue := field.distances[next]
			cost := uint32(5)
			if current&nextValue&corridorDistanceFlag != 0 {
				cost = 4
			}
			candidate := distance + cost
			if candidate < nextValue&corridorDistanceMask {
				field.distances[next] = nextValue&corridorDistanceFlag | candidate
				buckets[candidate%6] = append(buckets[candidate%6], uint32(next))
				pending++
			}
		}
	}
	if ctx.Err() == nil {
		env.corridorPotential = field
	}
}

// distanceAt 职责：读取平面最短路势能；使用：相邻目标共享的三角不等式下界；边界：场外坐标必须回退原下界。
func (field *transportCorridorPotential) distanceAt(point vector) (float64, bool) {
	column := beltColumn(point)
	if point.x != float64(column[0]) || point.y != float64(column[1]) {
		return 0, false
	}
	x, y := column[0]-field.minX, column[1]-field.minY
	if x < 0 || x >= field.width || y < 0 || y >= field.height {
		return 0, false
	}
	return float64(field.distances[(y+1)*(field.width+2)+x+1]&corridorDistanceMask) / 4, true
}
