package industryworkspace

// 文件职责：按获选蓝图统计施工星的可用矿点、已覆盖矿点和额外接驳塔。
// 使用：逐星施工与导出说明；边界：额定出带受库存限制，不能计入订单的净交付或可用燃料。

import (
	"slices"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
)

// ResourceDevelopment 将本次实际覆盖和订单之外的仓储能力分列。无限液面不计算矿点数。
type ResourceDevelopment struct {
	ItemID        int     `json:"itemId"`
	Available     int     `json:"available"`
	Covered       int     `json:"covered"`
	Liquid        bool    `json:"liquid"`
	Facilities    int     `json:"facilities"`
	ExtraStations int     `json:"extraStations"`
	ExtraRate     float64 `json:"extraRate"`
	Storage       int     `json:"storage"`
}

// needsResourceDevelopment 已无空闲矿点、缺失液种或可用塔位时，不重新生成整颗星球。
func needsResourceDevelopment(input planet.ProductionRequest, base planet.ProductionResult) bool {
	if limit := input.Options.MiningStationLimit; limit > 0 && base.StationCount >= limit {
		return false
	}
	for _, row := range resourceDevelopment(input.Resources, base.Mining) {
		if row.Covered < row.Available || row.Liquid && row.Facilities == 0 {
			return true
		}
	}
	if input.Options.MaximizeMiningOutput {
		return slices.ContainsFunc(base.Mining, func(m planet.MiningCoverage) bool { return m.FacilityID == 2301 })
	}
	return false
}

// verifiedResourceDevelopment 只用仍然满足获选合同且确有独立仓储的完整蓝图替换原图。
// 原订单已通过核验，额外矿路的失败不能改写订单的产量、燃料或物流分工。
func verifiedResourceDevelopment(site industryplan.PlanetPlan, prior, next industryplan.PlanetActual, err error) industryplan.PlanetActual {
	if err == nil {
		err = industryplan.CheckSiteWitness(site, next)
	}
	if err != nil {
		prior.Warnings = append(slices.Clone(prior.Warnings), "额外采集未通过本星施工核验，已保留原订单蓝图。"+err.Error())
		return prior
	}
	built, ok := next.Artifact.(*verifiedConstruction)
	if ok && built != nil && slices.ContainsFunc(built.layout.Mining, func(m planet.MiningCoverage) bool { return m.ReserveStorage > 0 }) {
		return next
	}
	prior.Warnings = append(slices.Clone(prior.Warnings), "本星未能接入额外仓储塔，已保留原订单蓝图。")
	return prior
}

// resourceDevelopment 对矿点编号去重。已有矿机占用、深埋及基地遮挡的矿点不属于本次可新增的采集量。
func resourceDevelopment(detail saveanalysis.PlanetResourceDetail, mining []planet.MiningCoverage) []ResourceDevelopment {
	rows := map[int]*ResourceDevelopment{}
	get := func(id int) *ResourceDevelopment {
		if rows[id] == nil {
			rows[id] = &ResourceDevelopment{ItemID: id}
		}
		return rows[id]
	}
	covered := map[int64]int{}
	for _, m := range mining {
		r := get(m.ItemID)
		r.Facilities++
		for _, id := range m.VeinIDs {
			covered[id] = m.ItemID
		}
		if m.ReserveStorage > 0 {
			r.ExtraStations++
			r.ExtraRate += m.RatePerMinute
			r.Storage += m.ReserveStorage
		}
	}
	seen := make(map[int64]bool, len(detail.Veins))
	for _, v := range detail.Veins {
		if v.ID <= 0 || seen[v.ID] || v.ItemID <= 0 || v.Amount <= 0 || len(v.MinerEntityIDs) != 0 || v.IsSurfaceMiningBlocked() || v.VeinType == 7 && (v.Rate == nil || *v.Rate <= 0) {
			continue
		}
		// 与矿机选址共用球面坐标判据，无法定位的记录不能触发整星重排。
		if _, _, ok := mapPoint(v.Position); !ok {
			continue
		}
		seen[v.ID] = true
		r := get(int(v.ItemID))
		r.Available++
		if covered[v.ID] == r.ItemID {
			r.Covered++
		}
	}
	if liquid := detail.Terrain.WaterItemID; liquid != nil && (*liquid == 1000 || *liquid == 1116) {
		get(int(*liquid)).Liquid = true
	}
	out := make([]ResourceDevelopment, 0, len(rows))
	for _, r := range rows {
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b ResourceDevelopment) int { return a.ItemID - b.ItemID })
	return out
}
