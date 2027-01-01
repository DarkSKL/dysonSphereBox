package industryplan

import (
	"context"
	"math"

	"DysonSphereBox/helper/industryplan/search"
)

// prepareRetainedMining 从同一存档中已验收的矿带提取实际接入物流塔的能力。
func prepareRetainedMining(ctx context.Context, req Request, world World, previous *Result, planets map[int64]Planet) (Request, error) {
	req.retainedMiningCapacity = nil
	if previous == nil || !previous.Verified || world.SnapshotID == "" || previous.miningSnapshotID != world.SnapshotID ||
		req.Mining.FacilityID != 2301 || !enabled(req.EnableMining, true) {
		return req, nil
	}
	for _, site := range previous.Planets {
		planet, exists := planets[site.PlanetID]
		if !exists || !planet.Buildable {
			continue
		}
		connected := previous.Actuals[site.PlanetID].ConnectedMining
		var matching map[int]float64
		for _, mine := range site.Mines {
			rate := connected[mine.ItemID]
			if mine.Kind == "solid" && (mine.Source == "saved" || mine.Source == "generated") &&
				mine.FacilityID == req.Mining.FacilityID && mine.SpeedMultiplier == req.Mining.SpeedMultiplier &&
				mine.FacilityMultiplier == req.Mining.FacilityMultiplier && significant(rate) && !math.IsInf(rate, 0) {
				if matching == nil {
					matching = make(map[int]float64)
				}
				matching[mine.ItemID] = rate
			}
		}
		if len(matching) == 0 {
			continue
		}
		if err := search.Checkpoint(ctx); err != nil {
			return req, err
		}
		if !planet.ResourcesKnown && world.CachedResources != nil {
			if resources, known, found := world.CachedResources(planet.ID); found && known {
				planet.Resources, planet.ResourcesKnown, planet.resourcesChecked = resources, true, true
			}
		}
		if !planet.ResourcesKnown && world.ResolveResources != nil {
			resources, known, err := world.ResolveResources(ctx, planet.ID)
			if err != nil {
				return req, err
			}
			planet.Resources, planet.ResourcesKnown, planet.resourcesChecked = resources, known, true
		}
		planets[planet.ID] = planet
		if !planet.ResourcesKnown {
			continue
		}
		for _, res := range planet.Resources {
			if rate := matching[res.ItemID]; rate > 0 && retainedSolidResource(res) {
				if req.retainedMiningCapacity == nil {
					req.retainedMiningCapacity = make(map[resourceSite]float64)
				}
				req.retainedMiningCapacity[resourceSite{planet.ID, res.ItemID}] = rate
			}
		}
	}
	return req, nil
}

func retainedSolidResource(res Resource) bool {
	return res.Kind == "solid" && (res.Source == "saved" || res.Source == "generated") && res.Count > 0 &&
		(res.RemainingItems == nil || *res.RemainingItems > 0) &&
		!(res.CapacityPerMinute > 0 && res.UnitRatePerMinute > 0)
}

// siteResourceCapacity 在获选分工内承认可达矿带的实物下界。实际施工仍检查本次增加的矿机、物流和供电。
func siteResourceCapacity(req Request, id int64, res Resource, demand float64) (capacity, unit float64, facility int) {
	capacity, unit, facility = resourceCapacity(req, res, demand)
	if capacity > 0 && unit > 0 && facility == 2301 && retainedSolidResource(res) {
		capacity = max(capacity, req.retainedMiningCapacity[resourceSite{id, res.ItemID}])
	}
	return capacity, unit, facility
}

// miningCapacity 使用真实的订单带级。是否启用辅机功耗预估不改变采集设备能够接出的材料流量。
func (c *candidate) miningCapacity(id int64, res Resource, demand float64) (capacity, unit float64, facility int) {
	req := c.req
	if c.miningBeltLevel > 0 {
		req.ConstructionBeltLevel = c.miningBeltLevel
	}
	capacity, unit, facility = siteResourceCapacity(req, id, res, demand)
	if res.ItemID == coalItemID && facility == 2316 && retainedSolidResource(res) {
		if upper, known := req.coalMiningUpper[id]; known {
			if upper == 0 {
				return 0, 0, 0 // 已查明没有合法接带位，这颗星不会触发资料未知的反馈。
			}
			capacity = min(capacity, upper)
		}
	}
	return capacity, unit, facility
}
