package build

// 文件职责：把独立工艺组的局部球面迁移中心绑定到实体身份。
// 使用：只对同格距的直构工厂开放。边界：不按坐标聚类，不拆开同一工艺组内的任何连接。
import "DysonSphereBox/helper/blueprint"

// stripMaxPairs 职责：统一直构工厂与分组标识的容量。使用：每两条工艺链为一组。边界：只支持已验证的二十条链。
const stripMaxPairs = 10

// stripMeridians 职责：保存每组的经向中心。使用：实体、两端姿态和分拣器的货物目标共用。边界：零号归全厂，不参与局部变换。
type stripMeridians [stripMaxPairs + 1]float32

// stripGroupMeridians 职责：从已编号的工艺实体提取每组所在的经线。使用：映射前调用一次。
// 边界：任一索引或记录不一致时，所有端点退回同一全厂变换，避免局部生效造成采样漂移。
func (b *builder) stripGroupMeridians(records []blueprint.Building, move *denseSurfaceRelocation) *stripMeridians {
	if b.policy == nil || !b.policy.stripCasimir || move.orthogonal || move.halfTurn || move.sourceSegments != move.targetSegments || len(records) != len(b.all) {
		return nil
	}
	var lo, hi stripMeridians
	var seen [stripMaxPairs + 1]bool
	for i, p := range b.all {
		r := &records[i]
		if p == nil || r.Index != int32(i) || r.ItemID != p.record.ItemID || r.ModelIndex != p.record.ModelIndex || p.stripBlock > stripMaxPairs {
			return nil
		}
		k := p.stripBlock
		if k == 0 {
			continue
		}
		x := r.LocalOffset.X
		if !seen[k] {
			lo[k], hi[k], seen[k] = x, x, true
			continue
		}
		lo[k], hi[k] = min(lo[k], x), max(hi[k], x)
	}
	var out *stripMeridians
	for k, ok := range seen {
		if ok {
			if out == nil {
				out = new(stripMeridians)
			}
			out[k] = (lo[k] + hi[k]) / 2
		}
	}
	return out
}
