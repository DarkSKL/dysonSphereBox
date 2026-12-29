package build

// 文件职责：在复制相邻整组机器与接线前，先验证两块刚体的静态建筑。
// 使用：工艺板短轴接缝试排。边界：未确认冲突时一律继续完整地面和球面检查。

import (
	"context"

	"DysonSphereBox/helper/blueprint"
)

// stripSeamStatic 职责：保存正放和反放时的整组原点与静态体。使用：同一批姿态枚举。边界：原点仍按完整实体计算。
type stripSeamStatic struct {
	group   *builder
	low     [2]vector
	fixed   [2][]*placed
	records []blueprint.Building
}

// newStripSeamStatic 职责：沿用正式布局的旋转、包围与坐标精度。使用：每组只构造一次。边界：只读模板，不继承实体引用。
func newStripSeamStatic(group *builder) *stripSeamStatic {
	s := &stripSeamStatic{group: group}
	for k := range s.low {
		nodes := make([]*placed, len(group.all))
		for i, p := range group.all {
			nodes[i] = &placed{record: p.record, a: p.a, b: p.b, layoutFootprint: p.layoutFootprint}
		}
		rotatePlacedQuarter(nodes, k*2)
		s.low[k], _ = bounds(nodes)
		for _, n := range nodes {
			item := n.record.ItemID
			if !surfaceIsBelt(item) && !regionIsInserter(item) {
				s.fixed[k] = append(s.fixed[k], n)
			}
		}
	}
	s.records = make([]blueprint.Building, 0, len(s.fixed[0])*2)
	return s
}

// collides 职责：用原生静态盒规则排除不可能的两组接缝。使用：候选按既定次序试排。边界：只认已证实的碰撞，未知姿态或目录异常保留完整验证。
func (s *stripSeamStatic) collides(ctx context.Context, poses []stripFieldGroupPose) bool {
	if s == nil || len(poses) != 2 {
		return false
	}
	s.records = s.records[:0]
	for _, pose := range poses {
		if pose.group != s.group || pose.turn != 0 && pose.turn != 2 {
			return false
		}
		k := pose.turn / 2
		dx, dy := pose.x-s.low[k].x, pose.y-s.low[k].y
		for _, n := range s.fixed[k] {
			p := *n
			shift([]*placed{&p}, dx, dy, 0)
			s.records = append(s.records, p.geometryRecord(int32(len(s.records))))
		}
	}
	err := newPlanarRuleEncoding().validateStaticColliders(ctx, s.records)
	failure, ok := err.(*blueprint.Error)
	return ok && failure.Code == "GEN_E_COLLISION"
}
