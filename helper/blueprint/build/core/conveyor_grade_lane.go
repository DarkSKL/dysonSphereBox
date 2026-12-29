package build

// 文件职责：为分数带头寻找轴向接入点。使用：限坡时近邻整格被挡后的接入分支。边界：不改变已有端点、障碍、坡度和合流规则。
import "math"

// reachGradeLane 职责：从实物带头沿给定正交方向伸入邻近格线。使用：在短直段上平走或逐半层抬高，再向侧面接入整数网格。
// 边界：每一步先核对原许可和净空，至多考察相邻两条平行格线。侧接段仍由主接驳流程逐一检查、去重和计价。
func (env *transportEnvironment) reachGradeLane(base []vector, outward vector, limit float64, clear func([]vector, vector) bool, extend func([]vector, vector) []vector, offer func([]vector, float64, vector)) {
	start := base[len(base)-1]
	along := start.x*outward.x + start.y*outward.y
	side := start.y*outward.x - start.x*outward.y
	// 过近的格线无法满足实际带节点的最小间隔。这里只枚举，最终以完整的世界坐标检查为准。
	first := math.Ceil(along + .3)
	for _, step := range [...]float64{.5, 0} {
		path := base
		for lane := first; lane < first+2; lane++ {
			p := path[len(path)-1]
			dist := lane - along
			q := vector{start.x + outward.x*dist, start.y + outward.y*dist, p.z + step}
			if outward.x != 0 {
				q.x = lane * outward.x
			} else {
				q.y = lane * outward.y
			}
			if step > 0 {
				q.z = math.Floor((p.z+.5*math.Min(1, dist))*2+conveyorMotionEpsilon) * .5
			}
			if q.z < p.z || q.z > limit || !clear(path, q) {
				break
			}
			if env.routeGridPoint(q) {
				offer(path, denseRouteLength(path), q)
				break
			}
			path = extend(path, q)
			cost := denseRouteLength(path)
			for delta := -1.; delta <= 1; delta++ {
				col := math.Round(side) + delta
				v := vector{outward.x*lane - outward.y*col, outward.y*lane + outward.x*col, math.Ceil(q.z*2) * .5}
				offer(path, cost, v)
				if v.z+.5 <= limit {
					v.z += .5
					offer(path, cost, v)
				}
			}
		}
	}
}
