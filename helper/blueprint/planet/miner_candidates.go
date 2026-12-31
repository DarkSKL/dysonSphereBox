package planet

// 文件职责：复用同一矿种和机型的半格候选。
// 使用：固矿选址重复搜索；边界：保留 seed、纬向、朝向和经向偏移的原顺序，带路和矿点占用每轮重验。

import (
	"context"
	"iter"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint/build/geometry"
)

// minerDirection 保存原先按角度计算的整数方向。使用：同朝向生成半格；边界：旋转碰撞仍用原角度。
type minerDirection struct{ yaw, east, north float64 }

// minerGridOffsets 按原来的粗扫及细扫策略保留位姿枚举顺序。
var (
	minerCoarseLateral = []float64{0, -1, 1, -2, 2, -3, 3, -4, 4}
	minerCoarseRadial  = [15]float64{3, 5, 7, 9, 11, 13, 4, 6, 8, 10, 12, 2, 14, 1, 15}
	minerFineLateral   = []float64{-.5, .5, -1.5, 1.5, -2.5, 2.5, -3.5, 3.5, 0, -1, 1, -2, 2}
	minerFineRadial    = [15]float64{3.5, 5.5, 7.5, 4.5, 6.5, 2.5, 8.5, 9.5, 10.5, 3, 5, 7, 4, 6, 8}
)

// minerLatitudeGrid 缓存原生半格经距。使用：所有星球半格候选；边界：0 表示纬度越界。
var minerLatitudeGrid = func() (grid [1001]float64) {
	step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	for i := range grid {
		at := float64(i-500) * .5 * float64(step)
		longitude, _ := geometry.PasteLongitudeStep32(geometry.Radians(at), geometry.Vanilla200)
		grid[i] = float64(longitude)
	}
	return grid
}()

// minerPose 保留原位姿与实测覆盖引用。使用：从同一 seed 重试；边界：输送测试须用此 pose 自己的经距。
type minerPose struct {
	position  Position
	yaw, step float64
	site      *minerCandidate
}

// connectNearbyPose 在原格内从约一厘米开始寻找覆盖同一组矿点的落点。使用：铺地会改变矿权时的末次重摆。
// 边界：不跨经向网格宽度，不换朝向。测量包含原版扫描与机身碰撞，接带成功后仍需整图投影。
func connectNearbyPose(ctx context.Context, pose minerPose, measure func(Position, float64) *minerCandidate, connect func(Position, *minerCandidate) ([]Object, float64)) ([]Object, float64, error) {
	step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	for fraction := 1. / 128; fraction <= 1./8; fraction *= 2 {
		for _, offset := range [...][2]int{{0, -1}, {0, 1}, {-1, 0}, {1, 0}, {-1, -1}, {-1, 1}, {1, -1}, {1, 1}} {
			if err := ctx.Err(); err != nil {
				return nil, 0, err
			}
			p := pose.position
			p.Latitude += float64(offset[0]) * fraction * float64(step)
			p.Longitude += float64(offset[1]) * fraction * pose.step
			width, err := geometry.PasteLongitudeStep32(geometry.Radians(p.Latitude), geometry.Vanilla200)
			if err != nil || float64(width) != pose.step || !validPosition(p) {
				continue
			}
			alt := measure(p, pose.yaw)
			if alt == nil || !slices.Equal(alt.ids, pose.site.ids) {
				continue
			}
			if layout, capacity := connect(p, alt); len(layout) > 0 && capacity > 0 {
				return layout, capacity, nil
			}
		}
	}
	return nil, 0, ctx.Err()
}

// minerSeedSites 保存已经枚举的有效位姿和下一原位姿序号。使用：满带或足量后从同一位置续扫；边界：不预先构建剩余候选。
type minerSeedSites struct {
	poses []minerPose
	next  int
}

// minerSearch 绑定同一矿区占地时间线。使用：同物品、机型和朝向的连续放置；边界：换星或回滚占地时另建。
type minerSearch struct {
	original     []veinPoint // 同一合同内切换扫序时只读的存档矿权，实际可用性仍查本轮占地。
	reverseSeeds bool
	pass         uint64 // 每次 findMiner 固定本轮矿权、接驳和占地，下一矿机或共采后备另起一轮。
	sites        map[minerSite]*minerCandidate
	seedIndices  []int
	seeds        [2][]minerSeedSites
}

// packingGeometry 在一次采集合同内保留首个缺额矿种的位姿和静态矿点索引。
// 仅供按原矿序重试的分支轮流使用，不跨工地、矿序或施工调用保留。
type packingGeometry struct {
	points        []veinPoint
	neighborhoods veinNeighborhoods
	index         int
	search        minerSearch
}

// remember 只保存同一矿种的搜索表。已占矿、接带、实体开销和速率不由搜索表决定。
func (g *packingGeometry) remember(index int, search minerSearch) {
	if search.sites != nil {
		g.index, g.search = index, search
	}
}

// begin 取回原矿位姿，清除上轮占地或带路失败造成的阻挡。
// 每轮沿用递增的 pass，旧轮已选过的位姿在本轮第一次访问时仍重查。
func (g *packingGeometry) begin(index int) minerSearch {
	if g.index != index || g.search.sites == nil {
		return minerSearch{original: g.points}
	}
	s := g.search
	g.search = minerSearch{}
	for _, site := range s.sites {
		if site != nil {
			site.blocked = false
		}
	}
	return s
}

// orderSeeds 只在当前矿种实际改变扫描方向时同步反转两套网格，后续其它矿种仍从正向开始。
func (s *minerSearch) orderSeeds(reverse bool) {
	if s.reverseSeeds != reverse {
		slices.Reverse(s.seedIndices)
		for i := range s.seeds {
			slices.Reverse(s.seeds[i])
		}
		s.reverseSeeds = reverse
	}
}

// candidates 先交付已知位姿，再按原顺序续扫新位姿。占用上限变松时，原来被跳过的 seed 仍回到原位置。
func (search *minerSearch) candidates(ctx context.Context, item int, points []veinPoint, owners uint8, fine, reverse bool, measure func(Position, float64) *minerCandidate) iter.Seq[minerPose] {
	return func(yield func(minerPose) bool) {
		mode := 0
		lateral, radial := minerCoarseLateral, minerCoarseRadial
		if fine {
			mode, lateral, radial = 1, minerFineLateral, minerFineRadial
		}
		directions := [4]minerDirection{{90, 1, 0}, {-90, -1, 0}, {0, 0, 1}, {180, 0, -1}}
		if reverse {
			directions = [4]minerDirection{{-90, -1, 0}, {90, 1, 0}, {180, 0, -1}, {0, 0, 1}}
		}
		if search.sites == nil {
			search.sites = make(map[minerSite]*minerCandidate)
			for i := range points {
				if points[i].item == int64(item) && points[i].kind != 7 {
					search.seedIndices = append(search.seedIndices, i)
				}
			}
			if search.reverseSeeds {
				slices.Reverse(search.seedIndices)
			}
		}
		if search.seeds[mode] == nil {
			search.seeds[mode] = make([]minerSeedSites, len(search.seedIndices))
		}
		step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
		const perRow = len(directions) * len(radial)
		limit := len(lateral) * perRow
		for rowIndex, pointIndex := range search.seedIndices {
			if ctx.Err() != nil {
				return
			}
			seed := &points[pointIndex]
			if seed.occupied || seed.newMiners >= owners {
				continue
			}
			row := &search.seeds[mode][rowIndex]
			for _, pose := range row.poses {
				if !pose.site.blocked && !yield(pose) {
					return
				}
			}
			if row.next == limit {
				continue
			}
			seedGrid := math.Round(seed.p.Latitude / float64(step))
			for row.next < limit {
				ordinal := row.next
				row.next++
				dy := lateral[ordinal/perRow]
				baseGrid := seedGrid + dy
				if math.Abs(baseGrid*float64(step)) > 1.52 {
					row.next = (ordinal/perRow + 1) * perRow
					continue
				}
				direction := directions[ordinal/len(radial)%len(directions)]
				dx := radial[ordinal%len(radial)]
				latGrid := baseGrid
				if direction.north != 0 {
					latGrid = seedGrid + direction.north*dx
				}
				latKey := int(2 * latGrid)
				if latKey < -500 || latKey > 500 {
					continue
				}
				longitudeStep := minerLatitudeGrid[latKey+500]
				if longitudeStep == 0 {
					continue
				}
				lonGrid := math.Round(seed.p.Longitude/longitudeStep) + direction.east*dx + math.Abs(direction.north)*dy
				key := minerSite{latKey, int(2 * lonGrid), int(direction.yaw)}
				position := Position{Latitude: latGrid * float64(step), Longitude: lonGrid * longitudeStep}
				site, seen := search.sites[key]
				if !seen {
					site = measure(position, direction.yaw)
					search.sites[key] = site
				}
				if site == nil || site.blocked && search.original == nil {
					continue
				}
				// 已被本轮实体挡住的重复位姿也属于本行，撤销占地后必须在原位置重新出现。
				pose := minerPose{position: position, yaw: direction.yaw, step: longitudeStep, site: site}
				row.poses = append(row.poses, pose)
				if !site.blocked && !yield(pose) {
					return
				}
			}
		}
	}
}
