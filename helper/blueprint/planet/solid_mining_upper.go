package planet

import (
	"context"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
)

// MiningUpper 限定同档新建的大型固矿采集速度，不包含外供、库存或已有设备产量。
type MiningUpper struct {
	RatePerMinute float64
	Known         bool // 来源或设备不明确时不能用于剪枝。
	TowerBound    bool // false 为仅按可用矿点计算的宽界。
}

// SolidMiningUpper 计算单星新采煤的必要上界。使用调用方真实存档、设备、施工带与地基设置。
// 无预算、预算耗尽或几何不全时退回地质宽界。调用方取消返回错误，不把部分结果当成证明。
func SolidMiningUpper(ctx context.Context, detail saveanalysis.PlanetResourceDetail, options ProductionOptions, item int, mining industryplan.MiningSettings, budget time.Duration) (MiningUpper, error) {
	if err := ctx.Err(); err != nil {
		return MiningUpper{}, err
	}
	if item != 1006 || mining.FacilityID != 2316 || detail.SHA256 == "" || detail.Planet.PlanetID <= 0 ||
		(detail.VeinSource != "saved" && detail.VeinSource != "generated") ||
		(options.Foundation != "" && options.Foundation != "none") {
		return MiningUpper{}, nil
	}
	// 当前几何权重使用每矿点90与每带360的确切整数量纲；其它倍率、带级不进入证书。
	if mining.SpeedMultiplier != 1.5 || mining.FacilityMultiplier != 1 || options.Setting.BeltLv != 1 {
		return MiningUpper{}, nil
	}
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: detail.Planet.PlanetID}, Resources: detail, Options: options}
	points := miningVeinPoints(&Request{}, input)
	available := 0
	for _, point := range points {
		if point.item == int64(item) && !point.occupied {
			available++
		}
	}
	wide := MiningUpper{RatePerMinute: float64(available * 90), Known: true}
	if available == 0 || budget <= 0 {
		return wide, nil
	}
	deadline, stop := context.WithTimeout(ctx, budget)
	defer stop()
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return wide, nil
	}
	req, err := savedConstructionRequest(input, catalog)
	if err != nil {
		return wide, nil
	}
	poses, radius, ok := miningUpperPoses(deadline, &req, input, catalog, item)
	if err := ctx.Err(); err != nil {
		return MiningUpper{}, err
	}
	if !ok {
		return wide, nil
	}
	limit := miningUpperGraph(deadline, poses, radius)
	if err := ctx.Err(); err != nil {
		return MiningUpper{}, err
	}
	if deadline.Err() != nil {
		return wide, nil
	}
	return MiningUpper{RatePerMinute: float64(min(available, limit) * 90), Known: true, TowerBound: true}, nil
}

// miningUpperPoses 使用反馈无关的存档占用。远供只改塔货槽，故两种角色几何共用同一证书。
func miningUpperPoses(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, item int) ([]miningUpperPose, float64, bool) {
	b := blueprint.Building{Index: 1, ItemID: 2316, ModelIndex: 256, Parameters: make([]int32, 2048)}
	shapes, err := catalog.Shapes(b.ItemID, b.ModelIndex)
	if err != nil {
		return nil, 0, false
	}
	radius, reach := groundRadius(catalog, b), recordRadius(catalog, b)+1.5
	surface := newMinerSurface(*req, catalog)
	points := miningVeinPoints(req, input)
	index := indexVeinNeighborhoods(points, max(float64(minerScanRadius), reach))
	lengths := minerTowerLengths(false, b.ItemID)
	var poses []miningUpperPose
	type poseKey struct {
		position  Position
		yaw, step float64
	}
	seen := map[poseKey]bool{}
	for _, fine := range []bool{false, true} {
		search := minerSearch{}
		for work := range search.candidates(ctx, item, points, 1, fine, false, func(p Position, yaw float64) *minerCandidate {
			w, err := world(p)
			if err != nil {
				return nil
			}
			ids := minerCoverage(p, w, yaw, true, item, points, index, 255)
			if len(ids) == 0 || minerOverlapsVein(p, w, yaw, shapes, points, index, reach) {
				return nil
			}
			return &minerCandidate{point: w, ids: ids}
		}) {
			if ctx.Err() != nil {
				return nil, 0, false
			}
			key := poseKey{work.position, work.yaw, work.step}
			if seen[key] {
				continue
			}
			seen[key] = true
			w := work.site.point
			if surface.occupied.conflicts(w, radius) || surface.occupied.stationConflict(w, b.ItemID) {
				continue
			}
			miner := Object{Building: b, First: work.position, Second: work.position, Item: item}
			miner.Building.Yaw, miner.Building.Yaw2 = float32(work.yaw), float32(work.yaw)
			found := 0
			ids := work.site.ids
			for i := range lengths {
				route, cap := req.minerTransportAtDistances(miner, input.Options, surface.occupied, surface.minerals, catalog, false, work.yaw, work.step, lengths[i:i+1])
				if len(route) == 0 {
					continue
				}
				lanes := 1
				if len(ids) > 4 {
					_, lanes = req.addMinerSideBelts(route, surface.occupied, surface.minerals, catalog, float64(len(ids))*90, cap)
				}
				found = max(found, lanes)
				if found*4 >= min(12, len(ids)) {
					break
				}
			}
			if found > 0 {
				poses = append(poses, miningUpperPose{point: [3]float64{float64(w.X), float64(w.Y), float64(w.Z)}, veins: ids, limit: found * 4})
			}
		}
	}
	return poses, radius, ctx.Err() == nil
}
