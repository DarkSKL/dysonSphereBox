package planet

// 文件职责：修复储物仓建造盒或分流器净空与特斯拉塔的冲突，不改变固定设施、接带或制造设备。

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
)

// storagePolePlacementFailure 保留完整原错误，只把已实证的同块原落点交给本星制造后备。
type storagePolePlacementFailure struct {
	module string
	at     Position
	err    error
}

func (e *storagePolePlacementFailure) Error() string { return e.err.Error() }
func (e *storagePolePlacementFailure) Unwrap() error { return e.err }

// repeatsStoragePolePlacement 只排除诊断明确指认的同一物体姿态；其它模板及经纬仍可试布。
func repeatsStoragePolePlacement(failure *storagePolePlacementFailure, module string, objects []Object) bool {
	return failure != nil && module == failure.module && slices.ContainsFunc(objects, func(object Object) bool {
		return object.Building.ItemID == 2201 && object.Building.ModelIndex == 44 && object.First == failure.at
	})
}

// repairProjectedStoragePole 只试移原版终检点名且未连接物料的电杆。复制体逐项重验，成功后整星仍会重新连接并检查电网。
func repairProjectedStoragePole(ctx context.Context, req, local Request, hit buildcore.PlanetStaticConflict, occupied obstacleIndex, catalog *placement.Catalog, placementVerified bool) []Object {
	if !req.projectedPoleRepair {
		return nil
	}
	poleIndex, boxIndex, ok := storagePolePair(local.Objects, hit)
	if !ok {
		return nil
	}
	return trialStoragePole(ctx, req, local, poleIndex, boxIndex, occupied, catalog, func(trial Request) bool {
		// 已改写相对几何，不能向原模板、原锚点的凭据缓存写入通过结果。
		_, err := buildPlanet(ctx, trial, placementVerified)
		return err == nil
	})
}

// buildProductionGeometry 只有整星输出明确报告仓杆或分流器与电杆的冲突时才局部避让。移动后从真实发电根重新布网并完整编码，失败保留原始诊断。
func buildProductionGeometry(ctx context.Context, req Request, plan industryplan.PlanetPlan, catalog *placement.Catalog) (Result, Request, error) {
	if !req.projectedPoleRepair || plan.Power == nil {
		result, err := buildWithModuleBeltContact(ctx, req)
		return result, req, err
	}
	var hit buildcore.PlanetStaticConflict
	result, originalErr := buildWithModuleBeltContact(buildcore.WithPlanetStaticConflict(ctx, &hit), req)
	if originalErr == nil || ctx.Err() != nil {
		return result, req, originalErr
	}
	pole, box, ok := storagePolePair(req.Objects, hit)
	if !ok {
		return result, req, originalErr
	}
	deviceFacts, err := facts.Load()
	if err != nil {
		return result, req, originalErr
	}
	rest := req
	rest.Objects = slices.Concat(req.Objects[:pole], req.Objects[pole+1:])
	occupied := newObstacleIndex(extendOccupancy(rest, catalog))
	var accepted Request
	if trialStoragePole(ctx, req, req, pole, box, occupied, catalog, func(trial Request) bool {
		if err := connectPowerGrid(ctx, &trial, catalog, deviceFacts); err != nil {
			return false
		}
		if actualElectricalDemand(trial, plan, deviceFacts) > plan.Power.PowerMW+plan.Power.ExternalGridMW+1e-6 {
			return false
		}
		built, err := Build(ctx, trial)
		if err != nil {
			return false
		}
		trial.finalPoleShift = true
		result, accepted = built, trial
		return true
	}) != nil {
		return result, accepted, nil
	}
	if ctx.Err() != nil {
		return Result{}, req, ctx.Err()
	}
	if o := req.Objects[pole]; o.Module != "" && o.Module == req.Objects[box].Module {
		return result, req, &storagePolePlacementFailure{module: o.Module, at: o.First, err: originalErr}
	}
	return result, req, originalErr
}

// storagePoleObstacle 与换锚复查共用允许移杆的固定设施集合。
func storagePoleObstacle(b blueprint.Building) bool {
	return b.ItemID == 2101 && b.ModelIndex == 51 || b.ItemID == 2020
}

// storagePolePair 只识别终检点名的仓库或分流器与电杆。外部索引和带路一律不得改变。
func storagePolePair(objects []Object, hit buildcore.PlanetStaticConflict) (int, int, bool) {
	if !hit.Found || hit.First < 0 || hit.Second < 0 || hit.First >= len(objects) || hit.Second >= len(objects) {
		return 0, 0, false
	}
	poleIndex, boxIndex := hit.First, hit.Second
	if objects[poleIndex].Building.ItemID != 2201 {
		poleIndex, boxIndex = boxIndex, poleIndex
	}
	pole, box := objects[poleIndex], objects[boxIndex]
	if pole.Building.ItemID != 2201 || pole.Building.ModelIndex != 44 || !storagePoleObstacle(box.Building) ||
		pole.First != pole.Second || pole.Building.InputObjIdx != -1 || pole.Building.OutputObjIdx != -1 ||
		slices.ContainsFunc(objects, func(object Object) bool {
			return object.Building.InputObjIdx == pole.Building.Index || object.Building.OutputObjIdx == pole.Building.Index
		}) {
		return 0, 0, false
	}
	return poleIndex, boxIndex, true
}

// trialStoragePole 只在原杆附近试位。调用方仍负责当前层级的完整几何、电网和原错误。
func trialStoragePole(ctx context.Context, req, local Request, poleIndex, boxIndex int, occupied obstacleIndex, catalog *placement.Catalog, verify func(Request) bool) []Object {
	pole, box := local.Objects[poleIndex], local.Objects[boxIndex]
	lat, err := geometry.LatitudeStep32(geometry.Vanilla200)
	if err != nil {
		return nil
	}
	lon, err := geometry.PasteLongitudeStep32(geometry.Radians(pole.First.Latitude), geometry.Vanilla200)
	if err != nil {
		return nil
	}
	awayX := math.Copysign(1, math.Remainder(pole.First.Longitude-box.First.Longitude, 2*math.Pi))
	awayY := math.Copysign(1, pole.First.Latitude-box.First.Latitude)
	trial := local
	trial.Objects = slices.Clone(local.Objects)
	for _, at := range [...][2]float64{{.5, 0}, {0, .5}, {-.5, 0}, {0, -.5}, {.5, .5}, {.5, -.5}, {-.5, .5}, {-.5, -.5}, {1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
		if ctx.Err() != nil {
			return nil
		}
		p := pole.First
		p.Longitude = float64(float32(p.Longitude) + float32(at[0]*awayX*float64(lon)))
		p.Latitude = float64(float32(p.Latitude) + float32(at[1]*awayY*float64(lat)))
		shifted := pole
		shifted.First, shifted.Second = p, p
		if !validPosition(p) || req.siteOccupied(ctx, []Object{shifted}, occupied, catalog) || req.terrainConflict([]Object{shifted}, catalog) {
			continue
		}
		trial.Objects[poleIndex] = shifted
		if verify(trial) {
			return trial.Objects
		}
	}
	return nil
}
