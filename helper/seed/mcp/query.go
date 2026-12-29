package mcp

// 文件职责：执行单个星系原生查询。使用：恒星选择、行星过滤和输出限额依次执行。边界：不保存星图或启动扫描。

import (
	"DysonSphereBox/constant/seed"
	"DysonSphereBox/helper/seed/engine"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// matches 职责：按行星属性做交集。使用：每个数组内部做并集。边界：矿物按实际存在的节点匹配。
func (f *planetFilter) matches(p engine.PlanetView) bool {
	if f == nil || f.All {
		return true
	}
	if len(f.PlanetNumbers) > 0 && !slices.Contains(f.PlanetNumbers, p.Index+1) || len(f.Types) > 0 && !slices.Contains(f.Types, p.Type) || len(f.ThemeIDs) > 0 && !slices.Contains(f.ThemeIDs, p.Theme.ID) || len(f.OceanTypes) > 0 && !slices.Contains(f.OceanTypes, p.Theme.WaterItemID) {
		return false
	}
	if len(f.GasTypes) > 0 && !slices.ContainsFunc(p.Gases, func(g engine.GasView) bool { return slices.Contains(f.GasTypes, g.GasType) }) {
		return false
	}
	return len(f.VeinTypes) == 0 || slices.ContainsFunc(p.ActualVeins, func(v engine.ActualVeinView) bool { return slices.Contains(f.VeinTypes, v.VeinType) })
}

// selected 职责：求恒星编号和规则位图交集。使用：外部编号从一开始。边界：无条件默认第一颗。
func (r queryRequest) selected() (uint64, error) {
	raw := r.StarSelector.Rule
	hasRule := len(raw) > 0 && string(raw) != "null"
	ids := r.StarSelector.StarNumbers
	if !hasRule && len(ids) == 0 {
		ids = []int{1}
	}
	var mask uint64
	for _, n := range ids {
		if n < 1 || n > r.Params.StarCount || mask&(1<<(n-1)) != 0 {
			return 0, errors.New("恒星编号越界或重复")
		}
		mask |= 1 << (n - 1)
	}
	if hasRule {
		plan, err := compile(raw)
		if err != nil {
			return 0, err
		}
		matches, err := plan.Match(new(engine.GalaxyWorkspace), r.Seed, r.Params)
		if err != nil {
			return 0, err
		}
		if len(ids) == 0 {
			return matches, nil
		}
		mask &= matches
	}
	return mask, nil
}

// execute 职责：生成精确资源并投影。使用：输出保留估算区间与实际数量。边界：所有层级截断标志合并，取消时不返回半份星图。
// 逻辑流：校验选择和限额，生成单星系，取恒星交集，按请求裁剪资源、恒星及行星。
func (r queryRequest) execute(ctx context.Context, cb func(json.RawMessage)) (object, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	l := r.Limits
	if l.MaxStars < 1 || l.MaxStars > 5 || l.MaxPlanetsPerStar < 1 || l.MaxPlanetsPerStar > 5 || l.MaxVeinsPerPlanet < 1 || l.MaxVeinsPerPlanet > 6 || l.MaxResourceItems < 1 || l.MaxResourceItems > 8 || len(r.StarSelector.StarNumbers) > 8 {
		return nil, errors.New("星系查询上限无效")
	}
	include := make(map[string]bool)
	for _, key := range r.Include {
		if include[key] || !slices.Contains([]string{"galaxyResources", "stars", "planets", "veins", "gases"}, key) {
			return nil, errors.New("星系查询输出范围无效")
		}
		include[key] = true
	}
	if len(include) == 0 {
		return nil, errors.New("需要指定星系查询内容")
	}
	if f := r.PlanetFilter; f != nil && f.All && (len(f.PlanetNumbers)+len(f.Types)+len(f.ThemeIDs)+len(f.OceanTypes)+len(f.GasTypes)+len(f.VeinTypes) > 0) {
		return nil, errors.New("全部行星与其他过滤条件不能同时使用")
	}
	notify(cb, object{"stage": "generating"})
	g, err := engine.GenerateGalaxy(r.Seed, r.Params, engine.ResourceActual)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	notify(cb, object{"stage": "filtering"})
	mask, err := r.selected()
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	indexes := engine.Indexes(mask)
	code := fmt.Sprintf("%08d", r.Seed)
	result := object{"seed": code, "seedValue": r.Seed, "params": r.Params, "resourceMode": "actual", "engineVersion": seed.EngineVersion, "ruleVersion": seed.RuleVersion, "matchedStarCount": len(indexes), "returnedStarCount": 0}
	truncated := false
	if include["galaxyResources"] {
		all := resources(g.Totals, g.ActualTotals)
		truncated = len(all) > l.MaxResourceItems
		result["galaxyResources"] = all[:min(len(all), l.MaxResourceItems)]
		result["resourcesTruncated"] = truncated
	}
	summary := "种子 " + code + " 星系资源已按条件筛选"
	details := include["planets"] || include["veins"] || include["gases"]
	if include["stars"] || details {
		stars := make([]object, 0, l.MaxStars)
		count := 0
		for _, i := range indexes {
			if len(stars) == l.MaxStars {
				truncated = true
				break
			}
			s := g.Stars[i]
			v := starSummary(s)
			v["position"], v["lifetime"], v["age"], v["radius"] = s.Position, s.Lifetime, s.Age, s.Radius
			v["color"], v["initialHiveCount"], v["maxHiveCount"] = s.Color, s.InitialHiveCount, s.MaxHiveCount
			if details {
				planets := make([]object, 0, l.MaxPlanetsPerStar)
				matched := 0
				for _, p := range s.Planets {
					if !r.PlanetFilter.matches(p) {
						continue
					}
					matched++
					if len(planets) == l.MaxPlanetsPerStar {
						truncated = true
						continue
					}
					q, cut := projectPlanet(p, include, l.MaxVeinsPerPlanet)
					truncated = truncated || cut
					planets = append(planets, q)
				}
				count += len(planets)
				v["matchedPlanetCount"], v["returnedPlanetCount"], v["planetsTruncated"], v["planets"] = matched, len(planets), matched > len(planets), planets
			}
			stars = append(stars, v)
		}
		result["stars"], result["returnedStarCount"] = stars, len(stars)
		summary = fmt.Sprintf("种子 %s 共 %d 颗恒星符合条件，返回 %d 颗", code, len(indexes), len(stars))
		if details {
			summary += fmt.Sprintf("，含 %d 颗行星", count)
		}
	}
	result["summary"], result["truncated"] = summary, truncated
	return result, nil
}
