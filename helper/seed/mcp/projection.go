package mcp

// 文件职责：格式化原生 MCP 结果。使用：保留旧字段并扩展精确值。边界：不会改变底层资源单位。

import (
	"DysonSphereBox/constant/seed"
	"DysonSphereBox/helper/seed/engine"
	"math"
)

// veinNames 职责：中文矿脉名称。使用：按枚举编号取值。边界：零号无矿。
var veinNames = [...]string{"", "铁矿", "铜矿", "硅石", "钛石", "石矿", "煤矿", "原油", "可燃冰", "金伯利矿石", "分形硅石", "有机晶体", "光栅石", "刺笋结晶", "单极磁石"}

// themeNames 职责：中文主题名称。使用：展示行星类别。边界：与主题编号一一对应。
var themeNames = [...]string{"", "地中海", "气态巨星", "气态巨星", "冰巨星", "冰巨星", "干旱荒漠", "灰烬冻土", "海洋丛林", "熔岩", "冰原冻土", "贫瘠荒漠", "戈壁", "火山灰", "红石", "草原", "水世界", "黑石盐滩", "樱林海", "飓风石林", "猩红冰湖", "气态巨星", "热带草原", "橙晶荒漠", "极寒冻土", "潘多拉沼泽"}

// starSummary 职责：生成恒星摘要。使用：命中和单星系共用。边界：把零基序号转换为用户编号。
func starSummary(s engine.StarView) object {
	return object{"starNumber": s.Index + 1, "name": s.Name, "type": s.Type, "typeLabel": [...]string{"主序星", "巨星", "白矮星", "中子星", "黑洞"}[s.Type], "spectr": s.Spectr, "luminosity": s.Luminosity, "dysonRadius": s.DysonRadius, "mass": s.Mass, "temperature": s.Temperature, "planetCount": len(s.Planets)}
}

// resources 职责：合并估算与实际总量。使用：保持旧版平均与区间字段。边界：实际值额外保留原始整数和原油速率。
func resources(est []engine.VeinSummary, actual []engine.ActualVeinView) []object {
	var byType [15]engine.ActualVeinView
	for _, v := range actual {
		byType[v.VeinType] = v
	}
	out := make([]object, 0, len(est))
	for _, e := range est {
		k := e.VeinType
		item := object{"veinType": k, "veinName": veinNames[k], "unit": "amount", "min": e.Min, "max": e.Max, "avg": e.Avg}
		if k == engine.VeinOil {
			rate := func(x float64) float64 { return math.Round(x*seed.OilRate*1e4) / 1e4 }
			item["unit"], item["min"], item["avg"], item["max"] = "perSecond", rate(float64(e.Min)), rate(e.Avg), rate(float64(e.Max))
		}
		if actual != nil {
			v := byType[k]
			item["amount"], item["groupCount"], item["patchCount"] = v.Amount, v.GroupCount, v.PatchCount
			if k == engine.VeinOil {
				item["oilRate"] = v.OilRate
			}
		}
		out = append(out, item)
	}
	return out
}

// projectPlanet 职责：投影行星编号和资源。使用：按 include 选择字段。边界：矿脉按每颗行星独立裁剪。
func projectPlanet(p engine.PlanetView, include map[string]bool, limit int) (object, bool) {
	var parent any
	if p.OrbitAround != nil {
		parent = *p.OrbitAround + 1
	}
	v := object{"planetNumber": p.Index + 1, "type": p.Type, "typeLabel": themeNames[p.Theme.ID], "theme": p.Theme, "orbitAround": parent, "orbitIndex": p.OrbitIndex, "orbitRadius": p.OrbitRadius, "orbitalPeriod": p.OrbitalPeriod, "obliquity": p.Obliquity, "rotationPeriod": p.RotationPeriod, "luminosity": p.Luminosity, "orbitPhase": p.OrbitPhase, "rotationPhase": p.RotationPhase, "singularities": p.Singularities}
	cut := false
	if include["veins"] {
		est := make([]engine.VeinSummary, 0, len(p.Veins))
		for _, e := range p.Veins {
			est = append(est, engine.VeinSummary{VeinType: e.VeinType, Min: e.MinTotal, Avg: e.AvgTotal, Max: e.MaxTotal})
		}
		all := resources(est, p.ActualVeins)
		cut = len(all) > limit
		v["veins"], v["veinsTruncated"] = all[:min(len(all), limit)], cut
	}
	if include["gases"] {
		gases := make([]object, 0, len(p.Gases))
		for _, g := range p.Gases {
			name := map[engine.GasItemID]string{engine.GasFireice: "可燃冰", engine.GasHydrogen: "氢", engine.GasDeuterium: "重氢"}[g.GasType]
			gases = append(gases, object{"gasName": name, "gasType": g.GasType, "rate": g.Rate})
		}
		v["gases"] = gases
	}
	return v, cut
}
