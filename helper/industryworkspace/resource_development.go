package industryworkspace

// 文件职责：汇总本星实际接入产线的资源覆盖情况。
// 使用：逐星施工与导出说明。边界：统计不改变矿机布局和订单净交付。

import (
	"slices"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/saveanalysis"
)

// ResourceDevelopment 职责：描述本星一种产线原料的采集情况。使用：施工报告。边界：液面只统计泵站数量。
type ResourceDevelopment struct {
	// ItemID 为当前工地实际采集的物品。
	ItemID int `json:"itemId"`
	// Available 统计本星同种资源中未占用且可定位的矿点。
	Available int `json:"available"`
	// Covered 仅计入蓝图覆盖的可用矿点，同一矿点共采只计一次。
	Covered int `json:"covered"`
	// Liquid 表示从液面抽取，不含离散油井。
	Liquid bool `json:"liquid"`
	// Facilities 按实装采集设施计数。
	Facilities int `json:"facilities"`
}

// resourceDevelopment 职责：按产线实际矿路统计覆盖。使用：获选工地打包时调用。
// 边界：跳过未采集的矿种及占用、埋藏、无法定位的矿点，不因星球存在可采资源增加工地。
func resourceDevelopment(detail saveanalysis.PlanetResourceDetail, mining []planet.MiningCoverage) []ResourceDevelopment {
	rows := map[int]*ResourceDevelopment{}
	covered := map[int64]int{}
	for _, m := range mining {
		r := rows[m.ItemID]
		if r == nil {
			r = &ResourceDevelopment{ItemID: m.ItemID, Liquid: m.FacilityID == 2306}
			rows[m.ItemID] = r
		}
		r.Facilities++
		for _, id := range m.VeinIDs {
			covered[id] = m.ItemID
		}
	}
	seen := make(map[int64]bool, len(detail.Veins))
	for _, v := range detail.Veins {
		r := rows[int(v.ItemID)]
		if r == nil || v.ID <= 0 || seen[v.ID] || v.ItemID <= 0 || v.Amount <= 0 || len(v.MinerEntityIDs) != 0 || v.IsSurfaceMiningBlocked() || v.VeinType == 7 && (v.Rate == nil || *v.Rate <= 0) {
			continue
		}
		// 与矿机选址共用球面坐标判据。
		if _, _, ok := mapPoint(v.Position); !ok {
			continue
		}
		seen[v.ID] = true
		r.Available++
		if covered[v.ID] == r.ItemID {
			r.Covered++
		}
	}
	out := make([]ResourceDevelopment, 0, len(rows))
	for _, r := range rows {
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b ResourceDevelopment) int { return a.ItemID - b.ItemID })
	return out
}
