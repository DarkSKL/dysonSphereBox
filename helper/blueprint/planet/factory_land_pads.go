package planet

import "DysonSphereBox/helper/blueprint/build/geometry"

type nativeLandModel struct {
	points  [][2]float64
	stacked bool
}

// nativeFactoryPadsFit 核查正式蓝图中普通设备的原版陆脚。普通模型按自己的转角投射；堆叠设备只检查贴地底座。
func nativeFactoryPadsFit(object Object, check func(Position) bool) bool {
	if object.Building.ItemID >= 2001 && object.Building.ItemID <= 2014 {
		// 输送带和分拣器由原版连接条件判定，不查询普通设备支脚表。
		return true
	}
	model, ok := nativeLandModels[[2]int16{object.Building.ItemID, object.Building.ModelIndex}]
	if !ok || model.stacked && object.First.Height > 0 {
		return true
	}
	return surfacePoints(object.First, float64(object.Building.Yaw), object.First.Height*float64(geometry.LayerPitch), model.points, check)
}

// nativePadsAfterTerrain 职责：补查独立制造图在无地基时需要的普通设备陆脚。
// 使用：同一批实物刚通过 terrainConflict 时。边界：仅地基条件改变，已验的液面、塔脚和障碍不重复查询。
func (req *Request) nativePadsAfterTerrain(objects []Object) bool {
	if req.groundPad == nil || req.Foundation == "" || req.Foundation == "none" {
		return true
	}
	for i := range objects {
		if !nativeFactoryPadsFit(objects[i], req.groundPad) {
			return false
		}
	}
	return true
}
