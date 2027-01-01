package industryplan

// 职责：将通过矿源核验的直采航线用于原分工优先供货。
// 边界：航次、功耗、相邻矿区和配船按新合同重新核对，旧容量只是试排优先额度。

// surveyedMiningRoutes 按原航线顺序保留可以由出口星直接开采的那部分，转运和工艺产物的未证实部分不计入额度。
func surveyedMiningRoutes(book Result) map[int][]Route {
	if !book.Verified {
		return nil
	}
	return miningRoutesAfterSourceSurvey(book)
}

// miningRoutesAfterSourceSurvey 从已通过整批实地矿源预检的合同提取原路线优先级，不表示原路线已经完成实际配船。
func miningRoutesAfterSourceSurvey(book Result) map[int][]Route {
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

// shareCoalIncrement 在按原需求保留旧航线后，让各星共享煤的已实测余额，再由常规路径补足未结算需求。
// 旧航线目的星优先；新增吨位仍由 useResource 重新计算船时、功耗与运输限制。
func (c *candidate) shareCoalIncrement(used map[int64]float64) {
	known := c.surveyedMining[coalItemID]
	if len(known) == 0 {
		return
	}
	destinations := make(map[int64]bool)
	for _, route := range c.preferredMiningRoutes[coalItemID] {
		destinations[route.ToPlanetID] = true
	}
	for _, id := range c.ids {
		if local := c.measuredCoalLocal[id]; significant(local) {
			destinations[id] = true
			to := c.world[id]
			if need := min(-to.balance[coalItemID], local); significant(need) {
				to.balance[coalItemID] += c.useResource(to, coalItemID, need, used, []int64{id}, known)
			}
		}
	}
	for _, prior := range [...]bool{true, false} {
		for _, id := range c.ids {
			if destinations[id] != prior {
				continue
			}
			to := c.world[id]
			if need := -to.balance[coalItemID]; significant(need) {
				to.balance[coalItemID] += c.useResource(to, coalItemID, need, used, c.orderFor(id), known)
			}
		}
	}
}

// measuredCoalLocal 从旧合同剔除已登记的直采外运，只保留矿源本地使用的旧量。
func measuredCoalLocal(book Result, exports []Route) map[int64]float64 {
	local := make(map[int64]float64)
	for _, site := range book.Planets {
		for _, mine := range site.Mines {
			if mine.ItemID == coalItemID && mine.Kind == "solid" {
				local[site.PlanetID] += mine.RatePerMinute
			}
		}
	}
	for _, route := range exports {
		local[route.FromPlanetID] -= route.RatePerMinute
	}
	return local
}

// preserveSurveyedWorksites 固定未改派的制造位，并按矿源回执优先还原旧采集航线。
// 候选重新验证所有矿量、塔和运输；普通未锁定候选仍可重新安排制造。
func preserveSurveyedWorksites(policy assignment, book Result) assignment {
	policy.moves = policy.fixedBlockMoves(book)
	policy.preferredMiningRoutes = miningRoutesAfterSourceSurvey(book)
	return policy
}
