package build

// 文件职责：按跨子环真实连线计算分拣器带端的局部水平朝向。
// 使用：原生槽位已固定后的端点候选；边界：不旋转生产建筑、不改俯仰、不移动货物采样。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"math"
)

// nativeBeltEndHeading 职责：按同一条球面弦计算一个或两个带端的水平朝向。
// 使用：固定编码内的原生端点枚举，沿用本轮粘贴投影。边界：按首端、次端顺序核查，机器端仍由真实槽位决定，最终角度和跨度校验不变。
func (cache *nativeInserterSurfaceCache) nativeBeltEndHeading(r blueprint.Building, inputBelt, outputBelt bool) (blueprint.Building, error) {
	var world [2]vector
	for i, point := range [2]blueprint.Point{r.LocalOffset, r.LocalOffset2} {
		p, err := fixedPastePoint(&cache.projection, cache.encoding, r.AreaIndex, point)
		if err != nil {
			return r, err
		}
		world[i] = p
	}
	direction := placement.Vector{world[1].x - world[0].x, world[1].y - world[0].y, world[1].z - world[0].z}
	for i, enabled := range [2]bool{inputBelt, outputBelt} {
		if !enabled {
			continue
		}
		frame, err := cache.encoding.recordPose(world[i], 0, 0, 0)
		if err != nil {
			return r, err
		}
		yaw := float32(math.Mod(math.Atan2(direction.Dot(frame.axes[0]), direction.Dot(frame.axes[2]))*180/math.Pi+360, 360))
		if i == 0 {
			r.Yaw = yaw
		} else {
			r.Yaw2 = yaw
		}
	}
	return r, nil
}
