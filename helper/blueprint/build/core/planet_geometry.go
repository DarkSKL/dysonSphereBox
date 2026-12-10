package build

// 文件职责：将局部生成器的原版物理检查复用于整星装配；使用：已完成 Area 映射的文档；边界：不代替游戏实贴。

import (
	"context"

	"DysonSphereBox/helper/blueprint"
	gridgeo "DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// PlanetInserterBoxes 用已投影到行星的分拣器、输入和输出设施重建原版拉伸盒，供矿点避让。三条记录保留原连接编号。
func PlanetInserterBoxes(ctx context.Context, records [3]blueprint.Building, starts [3]gridgeo.WorldPoint, armEnd gridgeo.WorldPoint) ([]placement.OwnedBox, error) {
	var first [3]vector
	for i, p := range starts {
		first[i] = vector{float64(p.X), float64(p.Y), float64(p.Z)}
	}
	second := first
	second[0] = vector{float64(armEnd.X), float64(armEnd.Y), float64(armEnd.Z)}
	return (&surfaceEncoding{}).surfaceInserterBoxesAtWorld(ctx, records[:], first[:], second[:], nil)
}

// PlanetStaticOverlap 职责：复用整星终检的静态建造盒判断一对世界落点；使用：模块内实体共同选址；边界：不代替带路、地形或全图检查，无已核对原型时不接受该候选。
func PlanetStaticOverlap(catalog *placement.Catalog, a, b blueprint.Building, aPoint, bPoint gridgeo.WorldPoint) bool {
	aRadius, _ := catalog.ColliderRadii(a.ItemID, a.ModelIndex)
	bRadius, _ := catalog.ColliderRadii(b.ItemID, b.ModelIndex)
	radius := aRadius + bRadius + .0002
	if aRadius > 0 && bRadius > 0 {
		if distance, err := gridgeo.DistanceSquared32(aPoint, bPoint); err == nil && float64(distance) > radius*radius {
			return false
		}
	}
	as, errA := catalog.Shapes(a.ItemID, a.ModelIndex)
	bs, errB := catalog.Shapes(b.ItemID, b.ModelIndex)
	if errA != nil || errB != nil {
		return true
	}
	aOrigin := vector{float64(aPoint.X), float64(aPoint.Y), float64(aPoint.Z)}
	bOrigin := vector{float64(bPoint.X), float64(bPoint.Y), float64(bPoint.Z)}
	for _, left := range as {
		boxA, err := surfaceColliderBox(aOrigin, a.Yaw, left)
		if err != nil {
			return true
		}
		boxA = nativeStaticConstructionClearance(a.ItemID, boxA)
		for _, right := range bs {
			boxB, err := surfaceColliderBox(bOrigin, b.Yaw, right)
			if err != nil || boxA.Overlaps(nativeStaticConstructionClearance(b.ItemID, boxB)) {
				return true
			}
		}
	}
	return false
}

// ValidatePlanetGeometry 职责：复核同一星球内的静态碰撞、传送带接线及物流塔；使用：整星文档编码前；边界：地形、存量和跨星运力由调用方验证。
func ValidatePlanetGeometry(ctx context.Context, document blueprint.Document, latitude int) error {
	encoding := &surfaceEncoding{areas: document.Areas, plan: &SurfacePlan{
		GridSegment: 200, AnchorLatitudeGrid: latitude, PrimaryAreaIndex: int(document.PrimaryAreaIndex),
	}}
	if witness, _ := ctx.Value(planetBeltConflictKey{}).(*PlanetBeltConflict); witness != nil && ctx.Err() == nil {
		if err := witness.recheck(encoding, document.Buildings); err != nil {
			return err
		}
	}
	// 终检只读取当前文档与锚点。首个需要坐标的规则仍负责原有投影错误。
	if records := document.Buildings; len(records) > 0 {
		encoding.positionSnapshot = &surfacePositionSnapshot{firstRecord: &records[0], count: len(records)}
	}
	if err := encoding.validateStaticColliders(ctx, document.Buildings); err != nil {
		return err
	}
	// 纬向平移会改变带节点与设备建造盒的间距，按整图投影重新核对原版连接和附加通道。
	if err := encoding.validateBeltBuildingOccupancy(ctx, document.Buildings); err != nil {
		return err
	}
	if err := encoding.validateSurfaceStationSpacing(ctx, document.Buildings); err != nil {
		return err
	}
	if err := encoding.validateBeltDistancesContext(ctx, document.Buildings); err != nil {
		return err
	}
	if err := encoding.validateBeltCrossings(ctx, document.Buildings); err != nil {
		return err
	}
	if err := encoding.validateSurfacePowerNodeSpacing(ctx, document.Buildings); err != nil {
		return err
	}
	if _, err := encoding.surfaceInserterBoxes(ctx, document.Buildings); err != nil {
		return err
	}
	return validateStationPorts(ctx, document.Buildings, 0)
}
