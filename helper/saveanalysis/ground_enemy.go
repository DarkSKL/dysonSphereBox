package saveanalysis

import (
	"math"

	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// GroundEnemy 保存已确认的静态敌方设施的实体姿态；原版模型空间及碰撞核验由施工层处理。
type GroundEnemy struct {
	ID, ProtoID, ModelIndex int64
	Position                galaxy.Vector
	Rotation                [4]float64
	// ConnectorLength 来自验证匹配的 DFGConnectorComponent，零值为未保存长度。
	ConnectorLength float32
}

// building 按存档的原始单精度数字构造地面敌方设施。
func (enemy *layoutEnemyData) building() GroundEnemy {
	p, q := enemy.position, enemy.rotation
	return GroundEnemy{ID: enemy.id, ProtoID: enemy.proto, ModelIndex: enemy.model,
		Position: galaxy.Vector{X: float64(floatValue(p.x)), Y: float64(floatValue(p.y)), Z: float64(floatValue(p.z))},
		Rotation: [4]float64{float64(floatValue(q.x)), float64(floatValue(q.y)), float64(floatValue(q.z)), float64(floatValue(q.w))}}
}

// validPose 拒绝尚未写入位置或朝向的占位记录；上层仍保留原基地区域。
func (enemy GroundEnemy) validPose() bool {
	p, q := enemy.Position, enemy.Rotation
	d := p.X*p.X + p.Y*p.Y + p.Z*p.Z
	l := q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3]
	return d > 0 && !math.IsInf(d, 0) && l > .99*.99 && l < 1.01*1.01
}
