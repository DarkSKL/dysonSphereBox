package industryworkspace

// 文件职责：将原版蓝图的区域原点换算为玩家点击位置。
// 使用：施工分图发布时统一选择光标，地图、说明和蓝图共用结果。
// 边界：只支持零旋转的原版网格，不移动任何实体或地基。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/geometry"
)

// PlacementGuide 记录从刚打开一张图开始的操作。原几何原点仍保留在 PlanetSheet 上。
type PlacementGuide struct {
	Mode        string  `json:"mode"`        // origin 为零度交点，original 为原位置。
	Longitude   float64 `json:"longitude"`   // 鼠标目标的东西经，单位为度。
	Latitude    float64 `json:"latitude"`    // 鼠标目标的南北纬，单位为度。
	Switches    int     `json:"switches"`    // 从默认锚点开始的切换次数。
	Instruction string  `json:"instruction"` // 蓝图首行和两种施工说明共用的定位指令。
}

// coordinate 将绝对角度按原版四舍六入五成双到整分，零度和对跖线不附东西方向。
func coordinate(v float64, positive, negative string) string {
	minutes := int(math.RoundToEven(math.Abs(v) * 60))
	prefix := positive
	if v < 0 {
		prefix = negative
	}
	if minutes == 0 || minutes == 180*60 {
		prefix = ""
	}
	return fmt.Sprintf("%s%d°%02d′", prefix, minutes/60, minutes%60)
}

// locationText 按游戏先纬后经显示，同时处理跨日界线的矿机位置。
func locationText(lon, lat float64) string {
	return coordinate(lat, "北纬", "南纬") + "　" + coordinate(math.Remainder(lon, 360), "东经", "西经")
}

// mineLocationText 标明矿机中心在半分处的读数差异。原版用单精度弧度投影，
// 区域原点和局部偏移各留一个整圈量级的浮点间隔。此提示不参与鼠标落点和网格计算。
func mineLocationText(lon, lat float64) string {
	const turn = float32(2 * math.Pi)
	margin := float64(math.Nextafter32(turn, math.MaxFloat32)-turn) * 2 * 180 / math.Pi
	read := func(v float64, positive, negative string) string {
		main := coordinate(v, positive, negative)
		for _, other := range []float64{v - margin, v + margin} {
			if alt := coordinate(other, positive, negative); alt != main {
				return main + "（临界读数，也可能显示" + alt + "）"
			}
		}
		return main
	}
	return read(lat, "北纬", "南纬") + "　" + read(math.Remainder(lon, 360), "东经", "西经")
}

// guideFor 生成玩家实际点击的坐标和操作，切换次数只针对刚打开的图。
func guideFor(site *PlanetSheet, origin bool, switches int) PlacementGuide {
	g := PlacementGuide{Mode: "original", Longitude: site.Longitude, Latitude: site.Latitude, Switches: switches}
	where := "原位 · " + locationText(g.Longitude, g.Latitude)
	if origin {
		g.Mode, g.Longitude, g.Latitude = "origin", 0, 0
		where = "赤道 × 零度经线（0°00′，0°00′）"
	}
	action := "不切换锚点"
	if switches > 0 {
		action = fmt.Sprintf("切换锚点 %d 次", switches)
	}
	g.Instruction = fmt.Sprintf("施工定位｜%s · %s · 不旋转", where, action)
	return g
}

// cursorShift 还原原版 RecalculateCursorPos 的零旋转分支。
// 使用：由实际切换次数逆推光标格数。边界：偶数尺寸中心格有一格修正，单行或单列跳过第一种切换。
func cursorShift(offset, size, switches int, horizontal, multi, line bool) int {
	correction := 0
	if 2*offset == size {
		correction = 1
	}
	if multi {
		if !horizontal {
			return offset - correction
		}
		if switches == 0 {
			return 0
		}
		return switches*offset - correction
	}
	if line && switches > 0 {
		switches++
	}
	switch switches {
	case 1:
		if horizontal {
			return 2*offset - correction
		}
	case 2:
		return offset
	case 3:
		return 2*offset - correction
	}
	return 0
}

// originCursor 在主区域内查找与原几何原点同格的偏移。
// 逻辑流：先核对原点与主纬带，求出交点所在格，再按实际切换顺序反算两轴。区域外的交点沿用旧图。
func originCursor(site *PlanetSheet, doc *blueprint.Document) (blueprint.PointInt, int, bool) {
	none := blueprint.PointInt{}
	i := int(doc.PrimaryAreaIndex)
	if site.Direction != 0 || i < 0 || i >= len(doc.Areas) || doc.CursorTargetArea != doc.PrimaryAreaIndex || doc.CursorOffset != none {
		return none, 0, false
	}
	a := doc.Areas[i]
	latStep, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	lat := geometry.Radians(site.Latitude * math.Pi / 180)
	lonStep, err := geometry.PasteLongitudeStep32(lat, geometry.Vanilla200)
	if err != nil || a.ParentIndex != -1 || a.AreaSegments != 200 || a.Width <= 0 || a.Height <= 0 {
		return none, 0, false
	}
	// 鼠标位于赤道，原点必须与赤道同属主区域，避免跨带时以错误分段反推经度。
	x := -site.Longitude * math.Pi / 180 / float64(lonStep)
	y := -float64(lat) / float64(latStep)
	if math.Abs(x-math.Round(x)) > 0.001 || math.Abs(y-math.Round(y)) > 0.001 {
		return none, 0, false
	}
	segments, err := geometry.LongitudeSegmentsAtGrid(int(math.Round(y)), geometry.Vanilla200)
	if err != nil || segments != int(a.AreaSegments) {
		return none, 0, false
	}
	period := segments * 5
	gx, gy := (int(math.Round(x))%period+period)%period, int(math.Round(y))
	width, height := int(a.Width), int(a.Height)
	if gx >= width || gy < 0 || gy >= height {
		return none, 0, false
	}
	multi, line := len(doc.Areas) > 1, width == 1 || height == 1
	for n := 0; n <= 2; n++ {
		solve := func(size, goal int, horizontal bool) int32 {
			for pos := 0; pos < size; pos++ {
				if cursorShift(pos, size, n, horizontal, multi, line) == goal {
					return int32(pos)
				}
			}
			return -1
		}
		ox, oy := solve(width, gx, true), solve(height, gy, false)
		if ox >= 0 && oy >= 0 {
			return blueprint.PointInt{X: ox, Y: oy}, n, true
		}
	}
	return none, 0, false
}
