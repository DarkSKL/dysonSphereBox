package build

// 文件职责：构建纬带候选并按偏好选择可用区域。使用：完整布局统一应用游戏的区域上限。边界：装箱结果仅保留实际使用的纬带与块坐标。

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"DysonSphereBox/helper/blueprint"
)

// surfaceLatitudeBands 把经度段数相同的连续纬向细格行合并为纬带。
// 职责：给出可作为单个原生 Area 的恒定段数纬带候选。
// 使用：planSurfaceBlocks。
// 边界：排除南北极点行；结果按南到北排序，南北对称的同段数纬带保持为两段。
func surfaceLatitudeBands(segment int) []surfacePackedBand {
	maxLatitudeGrid := segment * 5 / 4
	var bands []surfacePackedBand
	for row := -maxLatitudeGrid + 1; row <= maxLatitudeGrid-1; row++ {
		segments := longitudeSegmentCount(row, segment)
		if last := len(bands) - 1; last >= 0 && bands[last].segments == segments && bands[last].high == row-1 {
			bands[last].high = row
			continue
		}
		bands = append(bands, surfacePackedBand{low: row, high: row, segments: segments})
	}
	return bands
}

// bandCenter 职责：返回纬带中心行；使用：比较候选纬带；边界：偶数行数取靠近赤道一行，保证南北对称纬带同距。
func bandCenter(band surfacePackedBand) int { return (band.low + band.high) / 2 }

// bandRowGap 职责：返回纬向细格到纬带最近行的距离；使用：扩展顺序同距离裁决；边界：位于纬带内时为 0。
func bandRowGap(band surfacePackedBand, row int) int {
	if row < band.low {
		return band.low - row
	}
	if row > band.high {
		return row - band.high
	}
	return 0
}

// surfaceBandOrder 生成以目标纬带为起点的逐圈扩展顺序。
// 职责：按纬带序号距离由近及远排列，同距离时更靠近参考行、更靠近赤道、更南者优先。
// 使用：explicit 扩展与 auto 候选试装。
// 边界：expand 为 false 时只返回目标纬带。
func surfaceBandOrder(bands []surfacePackedBand, target, reference int, expand bool) []int {
	if !expand {
		return []int{target}
	}
	order := make([]int, len(bands))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(left, right int) int {
		return cmp.Or(
			cmp.Compare(absInt(left-target), absInt(right-target)),
			cmp.Compare(bandRowGap(bands[left], reference), bandRowGap(bands[right], reference)),
			cmp.Compare(absInt(bandCenter(bands[left])), absInt(bandCenter(bands[right]))),
			cmp.Compare(bands[left].low, bands[right].low),
		)
	})
	return order
}

// planSurfaceBlocksChecked 职责：统一行内与跨块几何筛选并传播取消；使用：生产球面块装箱；边界：失败候选不提交，原有无几何回调装箱顺序保持不变。
func planSurfaceBlocksChecked(ctx context.Context, layout *SurfaceLayout, blocks []surfaceBlockSize, gap int, accept func(int, surfacePackedBand, int) bool, acceptPlacement func(surfacePackPlacement, []surfacePackPlacement) bool) (*surfacePacking, error) {
	return planSurfaceBlocksWidthChecked(ctx, layout, blocks, gap, 0, accept, acceptPlacement)
}

// planSurfaceBlocksWidthChecked 职责：在真实纬带容量内限制矩形候选宽度并保留全部几何回调；使用：塔球面回退的有界宽度比较；边界：零宽度等同旧入口，不更改分段、余量或区域上限。
func planSurfaceBlocksWidthChecked(ctx context.Context, layout *SurfaceLayout, blocks []surfaceBlockSize, gap, widthLimit int, accept func(int, surfacePackedBand, int) bool, acceptPlacement func(surfacePackPlacement, []surfacePackPlacement) bool) (*surfacePacking, error) {
	if layout == nil || layout.Mode == "" || layout.Mode == "planar" {
		return nil, &blueprint.Error{Code: "GEN_E_SURFACE", Message: "平面布局不能进入纬带装箱"}
	}
	if layout.Mode != "autoTropic" && layout.Mode != "explicitTropic" {
		return nil, &blueprint.Error{Code: "GEN_E_SURFACE", Message: "未知行星布局模式"}
	}
	segment := layout.GridSegment
	if segment == 0 {
		segment = defaultSurfaceGridSegment
	}
	if segment < 40 || segment > 512 || segment%4 != 0 {
		return nil, &blueprint.Error{Code: "GEN_E_SURFACE", Message: "目标行星主网格分段数必须为 40 到 512 的 4 的倍数"}
	}
	preferred := 0
	if layout.Mode == "explicitTropic" {
		preferred = layout.LatitudeGridIndex
	}
	if maxLatitudeGrid := segment * 5 / 4; preferred < -maxLatitudeGrid || preferred > maxLatitudeGrid {
		return nil, &blueprint.Error{Code: "GEN_E_SURFACE", Message: "纬圈索引超出行星范围"}
	}
	if gap < 2 {
		return nil, &blueprint.Error{Code: "GEN_E_SURFACE", Message: "产线块间距至少为 2 格"}
	}
	if len(blocks) == 0 {
		return nil, &blueprint.Error{Code: "GEN_E_SURFACE", Message: "纬带装箱至少需要一个产线块"}
	}
	rules := newSurfacePackRules(gap)
	rules.widthLimit = widthLimit
	rules.ctx, rules.accept, rules.acceptPlacement = ctx, accept, acceptPlacement
	bands := surfaceLatitudeBands(segment)
	for i, size := range blocks {
		if size.width <= 0 || size.height <= 0 {
			return nil, &blueprint.Error{Code: "GEN_E_SURFACE", Message: fmt.Sprintf("第 %d 个产线块占地必须为正数", i+1)}
		}
		if !slices.ContainsFunc(bands, func(band surfacePackedBand) bool { return rules.fitsEmpty(band, size) }) {
			return nil, &blueprint.Error{Code: "GEN_E_SURFACE_CAPACITY", Message: fmt.Sprintf("第 %d 个产线块（%dx%d）超过任一纬带的安全容量，不能截断机器，请拆分布局", i+1, size.width, size.height)}
		}
	}
	return packSurfaceLayout(layout.Mode, segment, preferred, layout.ExpandAdjacent, bands, blocks, rules)
}

// packSurfaceLayout 按模式选择目标纬带并输出南到北重映射结果。
// 职责：explicit 固定包含首选行的纬带；auto 对每个可容纳首块的纬带试装并比较。
// 使用：planSurfaceBlocksWidthChecked 校验后调用。
// 边界：输入已校验；不修改 bands 与 blocks。
func packSurfaceLayout(mode string, segment, preferred int, expand bool, bands []surfacePackedBand, blocks []surfaceBlockSize, rules surfacePackRules) (*surfacePacking, error) {
	var attempt *surfacePackAttempt
	target := -1
	if mode == "explicitTropic" {
		// 首选行落在极点等不属于任何纬带时，回落到行距最近的纬带，preferred 仍保留用户输入。
		for i, band := range bands {
			if target < 0 || bandRowGap(band, preferred) < bandRowGap(bands[target], preferred) {
				target = i
			}
		}
		if !expand && !rules.fitsEmpty(bands[target], blocks[0]) {
			return nil, &blueprint.Error{Code: "GEN_E_SURFACE_CAPACITY", Message: "指定纬带无法容纳首个产线块，请启用邻圈扩展或拆分布局"}
		}
		var err error
		if attempt, err = packSurfaceBands(bands, surfaceBandOrder(bands, target, preferred, expand), blocks, rules, surfaceMaxAreas); err != nil {
			return nil, err
		}
	} else {
		// 自动模式按目标纬带安全容量、剩余行余量、所用纬带数、离赤道距离依次比较。
		bestCapacity, bestSlack := 0, 0
		for i, band := range bands {
			if !rules.fitsEmpty(band, blocks[0]) {
				continue
			}
			candidate, err := packSurfaceBands(bands, surfaceBandOrder(bands, i, bandCenter(band), expand), blocks, rules, surfaceMaxAreas)
			if err != nil {
				if failure, ok := err.(*blueprint.Error); !ok || failure.Code != "GEN_E_SURFACE_CAPACITY" {
					return nil, err
				}
				continue
			}
			state := candidate.states[i]
			capacity := rules.usableWidth(band) * rules.usableHeight(band)
			slack := rules.edgeMargin + rules.usableHeight(band) - state.shelfY - state.shelfHeight
			better := attempt == nil || cmp.Or(
				cmp.Compare(bestCapacity, capacity),
				cmp.Compare(bestSlack, slack),
				cmp.Compare(candidate.opened, attempt.opened),
				cmp.Compare(absInt(bandCenter(band)), absInt(bandCenter(bands[target]))),
			) < 0
			if better {
				attempt, target, bestCapacity, bestSlack = candidate, i, capacity, slack
			}
		}
		if attempt == nil {
			if expand {
				return nil, &blueprint.Error{Code: "GEN_E_SURFACE_CAPACITY", Message: fmt.Sprintf("产线块总量超过 %d 个纬带区域的安全容量，请拆分布局", surfaceMaxAreas)}
			}
			return nil, &blueprint.Error{Code: "GEN_E_SURFACE_CAPACITY", Message: "没有单一纬带可容纳全部产线块，请启用邻圈扩展或拆分布局"}
		}
	}

	// 只输出实际使用的纬带，并按南到北重映射块的纬带下标。
	used := make([]int, 0, attempt.opened)
	for i, state := range attempt.states {
		if state.used {
			used = append(used, i)
		}
	}
	slices.SortFunc(used, func(left, right int) int { return cmp.Compare(bands[left].low, bands[right].low) })
	remap := make(map[int]int, len(used))
	packing := &surfacePacking{segment: segment, preferred: preferred, bands: make([]surfacePackedBand, len(used)), blocks: make([]surfacePackedBlock, len(blocks))}
	for i, index := range used {
		remap[index] = i
		packing.bands[i] = bands[index]
	}
	for i, block := range attempt.blocks {
		packing.blocks[i] = surfacePackedBlock{band: remap[block.band], x: block.x, y: block.y}
	}
	return packing, nil
}
