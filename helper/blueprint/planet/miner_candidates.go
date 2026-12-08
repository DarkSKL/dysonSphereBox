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

// minerSeedSites 保存已经枚举的有效位姿和下一原位姿序号。使用：满带或足量后从同一位置续扫；边界：不预先构建剩余候选。
type minerSeedSites struct {
	poses []minerPose
	next  int
}

// minerSearch 绑定同一矿区占地时间线。使用：同物品、机型和朝向的连续放置；边界：换星或回滚占地时另建。
type minerSearch struct {
	reverseSeeds bool
	pass         uint64 // 每次 findMiner 固定本轮矿权、接驳和占地，下一矿机或共采后备另起一轮。
	sites        map[minerSite]*minerCandidate
	seedIndices  []int
	seeds        [2][]minerSeedSites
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
				if site == nil || site.blocked {
					continue
				}
				pose := minerPose{position: position, yaw: direction.yaw, step: longitudeStep, site: site}
				row.poses = append(row.poses, pose)
				if !yield(pose) {
					return
				}
			}
		}
	}
}
