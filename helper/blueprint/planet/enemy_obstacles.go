package planet

// 文件职责：把已核对原版模型的静态敌方设施登记为带绝对姿态的障碍；使用：候选选址及最终端点、带路校验。

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/saveanalysis"
)

// obstacleBoxes 按原版定向盒的世界范围登记。查询端点和立柱可共用同一条线段到盒距离规则。
type obstacleBoxes map[[3]int][]*placement.Box

func (boxes *obstacleBoxes) add(box *placement.Box) {
	if *boxes == nil {
		*boxes = make(obstacleBoxes)
	}
	low, high := box.Bounds()
	for x := obstacleCell(low[0]); x <= obstacleCell(high[0]); x++ {
		for y := obstacleCell(low[1]); y <= obstacleCell(high[1]); y++ {
			for z := obstacleCell(low[2]); z <= obstacleCell(high[2]); z++ {
				key := [3]int{x, y, z}
				(*boxes)[key] = append((*boxes)[key], box)
			}
		}
	}
}

// spanConflict 以原版盒的窄相位核对候选端点或连接段。
func (boxes obstacleBoxes) spanConflict(a, b geometry.WorldPoint, radius float64) bool {
	if len(boxes) == 0 {
		return false
	}
	first := placement.Vector{float64(a.X), float64(a.Y), float64(a.Z)}
	second := placement.Vector{float64(b.X), float64(b.Y), float64(b.Z)}
	for x := obstacleCell(min(first[0], second[0]) - radius); x <= obstacleCell(max(first[0], second[0])+radius); x++ {
		for y := obstacleCell(min(first[1], second[1]) - radius); y <= obstacleCell(max(first[1], second[1])+radius); y++ {
			for z := obstacleCell(min(first[2], second[2]) - radius); z <= obstacleCell(max(first[2], second[2])+radius); z++ {
				for _, box := range boxes[[3]int{x, y, z}] {
					if box.SegmentDistanceSquared(first, second) <= radius*radius {
						return true
					}
				}
			}
		}
	}
	return false
}

func (idx obstacleIndex) routeSpanConflict(a, b Position, radius float64) bool {
	if idx.surfaceSpanConflict(a, b, radius) {
		return true
	}
	if len(idx.enemyBoxes) == 0 || a == b {
		return false
	}
	first, err := world(a)
	if err != nil {
		return true
	}
	second, err := world(b)
	return err != nil || idx.enemyBoxes.spanConflict(first, second, radius)
}

// enemyRotation 把 Unity 的 x/y/z/w 旋转应用于局部数值轴。
func enemyRotation(q [4]float64, v placement.Vector) placement.Vector {
	axis := placement.Vector{q[0], q[1], q[2]}
	twice := axis.Cross(v).Scale(2)
	return v.Add(twice.Scale(q[3])).Add(axis.Cross(twice))
}

func savedEnemyBoxes(enemy saveanalysis.GroundEnemy) []placement.Box {
	shapes := enemyColliderShapes(enemy.ProtoID, enemy.ModelIndex)
	if len(shapes) == 0 {
		return nil
	}
	q := enemy.Rotation
	length := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])
	if !(length > .99 && length < 1.01) {
		return nil
	}
	for i := range q {
		q[i] /= length
	}
	var boxes []placement.Box
	for _, shape := range shapes {
		if length := enemy.ConnectorLength; length > 1 && length < 400 {
			// CreateEnemyDisplayComponents 使用单精度重设连接器沿原朝向的轴向尺寸。
			shape.center[2] = float64(length / 2)
			shape.half[2] = float64((length - 1) / 2)
		}
		box := placement.Box{
			Center:   placement.Vector{enemy.Position.X, enemy.Position.Y, enemy.Position.Z}.Add(enemyRotation(q, shape.center)),
			HalfSize: shape.half,
		}
		for i := range box.Axes {
			var axis placement.Vector
			axis[i] = 1
			box.Axes[i] = enemyRotation(q, axis)
		}
		if box.Valid() {
			boxes = append(boxes, box)
		}
	}
	return boxes
}

type enemyCollider struct {
	center, half placement.Vector
}

// sameSavedObstacle 比较实物占位值，允许相同敌方几何在任务内复用采集前缀。
func sameSavedObstacle(a, b Obstacle) bool {
	if a.beltEnd != b.beltEnd && (a.beltEnd == nil || b.beltEnd == nil || *a.beltEnd != *b.beltEnd) {
		return false
	}
	a.beltEnd, b.beltEnd = nil, nil
	boxA, boxB := a.enemyBox, b.enemyBox
	a.enemyBox, b.enemyBox = nil, nil
	return a == b && (boxA == nil && boxB == nil || boxA != nil && boxB != nil && *boxA == *boxB)
}
