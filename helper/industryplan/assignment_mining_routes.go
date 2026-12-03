package industryplan

// 职责：将上一档已通过船队与矿源核验的直采航线用于原分工优先供货。
// 使用：仅充分开发的前档候选；边界：航次、功耗、采速和配船始终按新合同重新计算，旧容量只是优先分配额度。

// surveyedMiningRoutes 按原航线顺序保留可以由出口星直接开采的那部分，转运和工艺产物的未证实部分不计入额度。
func surveyedMiningRoutes(book Result) map[int][]Route {
	if !book.Verified {
		return nil
	}
	mined := map[resourceSite]float64{}
	buildable := map[int64]bool{}
	for _, site := range book.Planets {
		buildable[site.PlanetID] = true
		for _, mine := range site.Mines {
			if mine.Kind != "orbital" && significant(mine.RatePerMinute) {
				mined[resourceSite{planetID: site.PlanetID, itemID: mine.ItemID}] += mine.RatePerMinute
			}
		}
	}
	var routes map[int][]Route
	for _, route := range book.Routes {
		if route.FromPlanetID == route.ToPlanetID || !buildable[route.FromPlanetID] ||
			!buildable[route.ToPlanetID] || !significant(route.RatePerMinute) {
			continue
		}
		source := resourceSite{planetID: route.FromPlanetID, itemID: route.ItemID}
		rate := min(mined[source], route.RatePerMinute)
		if !significant(rate) {
			continue
		}
		mined[source] -= rate
		route.RatePerMinute = rate
		if routes == nil {
			routes = make(map[int][]Route)
		}
		routes[route.ItemID] = append(routes[route.ItemID], route)
	}
	return routes
}

// reserveSurveyedMiningRoutes 用现行矿源和运力校验服务上档目的星，再由普通分配处理所有剩余需求。
func (c *candidate) reserveSurveyedMiningRoutes(item int, used map[int64]float64) {
	surveyed := c.surveyedMining[item]
	if len(surveyed) == 0 {
		return
	}
	for _, route := range c.preferredMiningRoutes[item] {
		to, from := c.world[route.ToPlanetID], c.world[route.FromPlanetID]
		if to == nil || from == nil || !significant(-to.balance[item]) {
			continue
		}
		request := min(-to.balance[item], route.RatePerMinute)
		to.balance[item] += c.useResource(to, item, request, used, []int64{route.FromPlanetID}, surveyed)
	}
}
