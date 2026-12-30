package build

// 文件职责：按地面双轨单元的真实宽高选择列数，在获准纬带内组织全厂。
// 使用：仅接收进出料已经闭合的配送单元。边界：仍须通过原生装箱、动态碰撞、供电和最终形状检查。

import (
	"context"
	"math"
)

// distributorRailPitch 职责：从已核对的密铺节距得到不小于原型的半格周期。
// 使用：同列设备平移及跨行净空。边界：只适用于已验证的机型，保留用户配置的附加间距。
func distributorRailPitch(kind, extra int) (float64, error) {
	pitch, err := referenceLineSpacing(kind, extra)
	if err != nil {
		return 0, err
	}
	return math.Ceil(pitch*2) / 2, nil
}

// distributorRailCenters 职责：读取一组双排最外两行的实际机器中心。使用：密铺机器内收及重复单元行距。
// 边界：不把箱体或电塔当作机器，不从物料数量推测物理范围。
func distributorRailCenters(row *transportRow) (float64, float64, error) {
	low, high := math.Inf(1), math.Inf(-1)
	for _, m := range row.line.machines {
		low, high = math.Min(low, m.a.y), math.Max(high, m.a.y)
	}
	if low >= high {
		return 0, 0, railLayoutError("未形成相向的两排机器")
	}
	return low, high, nil
}

// condenseDistributorRail 职责：按真实机器列共同平移整机、相连分拣器和抓取带点。
// 使用：密铺的标准地面双排接入箱体之前。边界：不改变带端间距下界或分拣器标称跨度，普通布局保留原始整数间距。
func (b *builder) condenseDistributorRail(u denseSpatialUnit, conf geometry) error {
	if b.policy.density != densityDense {
		return nil
	}
	kind := u.row.info.MachineType
	extra := b.setting.extraSpace(kind)
	full := machineSpacing(kind, conf, extra)
	pitch, err := distributorRailPitch(kind, extra)
	if err != nil {
		return err
	}
	low, high, err := distributorRailCenters(u.row)
	if err != nil {
		return err
	}
	start := u.row.line.machines[0].a.x
	mid := (low + high) / 2
	// 采用紧凑双排的 0.92 格近端余量，内收量只取完整四分之一格。
	// 仅移动机器和臂的机器端。轨道高度、带端和真实槽号保持不变。
	const minGap = .92
	inset := math.Max(0, math.Floor((1+conf.Lack-minGap)*4)/4)
	for _, e := range u.entities {
		column := math.Max(0, math.Round((e.a.x-start)/full))
		dx := column * (pitch - full)
		e.a.x += dx
		e.b.x += dx
		if e.record.RecipeID > 0 {
			dy := math.Copysign(inset, mid-e.a.y)
			e.a.y += dy
			e.b.y += dy
		} else if e.record.ItemID >= 2011 && e.record.ItemID <= 2014 {
			if e.input == nil || e.output == nil {
				return railLayoutError("机排分拣器缺少连接宿主")
			}
			if e.input.record.RecipeID > 0 {
				e.a.y += math.Copysign(inset, mid-e.a.y)
			}
			if e.output.record.RecipeID > 0 {
				e.b.y += math.Copysign(inset, mid-e.b.y)
			}
		}
	}
	return nil
}

// placeDistributorRails 职责：按真实单元占地和纬带预算确定紧凑列数。
// 使用：双轨闭合后独立装箱。边界：经向投影仅用于布局评分，纬带、设施碰撞和实际投影由已有原生流程核验。
// 逻辑流：1. 求地面单元的最大宽高和中心间距 => 2. 以全厂形状代价选择行列 => 3. 整块平移并保留电力预置空间。
func (b *builder) placeDistributorRails(ctx context.Context, units []denseSpatialUnit) ([]denseSpatialUnit, error) {
	if len(units) == 0 || len(units[0].rows) == 0 {
		return nil, railLayoutError("没有可装箱的双轨机排")
	}
	lo, hi := bounds(b.all)
	pitch, step := math.Ceil(hi.x-lo.x+1), math.Ceil(hi.y-lo.y+1)
	available := 0.
	if b.policy.density == densityStandard {
		for _, band := range surfaceLatitudeBands(defaultSurfaceGridSegment) {
			available = math.Max(available, float64(band.high-band.low+1))
		}
	} else {
		row := units[0].rows[0]
		low, high, err := distributorRailCenters(row)
		if err != nil {
			return nil, err
		}
		gap, err := distributorRailPitch(row.info.MachineType, 0)
		if err != nil {
			return nil, err
		}
		// 纵向中心间距与实物外缘都要满足。制造台的两侧占地比熔炉大，
		// 若只按中心距，会把端部单元挤成狭长凸出。
		step = math.Max(high-low+gap, math.Ceil(hi.y-lo.y))
		available = denseLatitudeHeightLimit(ctx, math.Inf(1))
	}
	bestRows, bestScore := 0, math.Inf(1)
	// 进出料都在单元内，列选择没有未接线路的估计误差。预留南北各一格。
	const margin = 1
	for cols := 1; cols <= len(units); cols++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows := (len(units) + cols - 1) / cols
		h, w := float64(rows)*step, float64(cols)*pitch
		if h+2*margin > available {
			continue
		}
		if b.policy.density == densityDense {
			// 赤道中心到外侧纬圈的半高折算。每周为分段数的五倍细格。
			w /= math.Cos(h * math.Pi / (5 * defaultSurfaceGridSegment))
		}
		aspect := math.Max(w/h, h/w)
		score := layoutShapeCost(b.policy.shape.PreferredAspect, h*w, aspect)
		if score < bestScore {
			bestRows, bestScore = rows, score
		}
	}
	if bestRows == 0 {
		return nil, railLayoutError("当前纬带放不下一组机排")
	}
	b.denseLatitudeSpan = float64(bestRows) * step
	for i, u := range units {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		col, row := i/bestRows, i%bestRows
		shift(u.entities, float64(col)*pitch-lo.x, float64(row)*step-lo.y+margin, 0)
	}
	return units, nil
}

// distributorRailPowerBounds 职责：将单元电塔的候选中心收在自身机排内。
// 使用：原生装箱前横向保留一格，沿相邻排额外保留半格。边界：不改变真实电塔半径或最终电网检查。
func distributorRailPowerBounds(ctx context.Context, entities []*placed) *connectedPowerBounds {
	if !distributorRailsActive(ctx) {
		return nil
	}
	a, c := bounds(entities)
	a.x, a.y = a.x+1, a.y+1.5
	c.x, c.y = c.x-1, c.y-1.5
	return &connectedPowerBounds{minimum: a, maximum: c}
}
