package build

// 文件职责：由完整布局规则已签发的配送设施数证明后续分离式候选严格劣于已验收方案。
// 使用：设施全部成形后、全场排版和布线前。边界：同数和更少配送器仍比较完整成图。

import (
	"DysonSphereBox/helper/blueprint"
	"context"
	"fmt"
	"math"
)

// distributorFacilityLimitKey 职责：保存当前备用候选的设施数上界。使用：分离式装配。边界：与旧估算和同组带长界隔离。
type distributorFacilityLimitKey struct{}

// WithDistributorFacilityLimit 职责：把已通过完整规则与形状验收的同轮配送主组界限绑定到备用候选。
// 使用：仅传递真实设施数。边界：非配送、空或未验收的界限不参与证明。
func WithDistributorFacilityLimit(ctx context.Context, best LayoutCeiling) context.Context {
	if best.mode != 2 || best.facilities <= 0 || !(best.cost > 0) || math.IsInf(best.cost, 0) {
		return ctx
	}
	return context.WithValue(ctx, distributorFacilityLimitKey{}, best.facilities)
}

// checkDistributorFacilities 职责：仅以分离式已经形成且不再删除的实际配送器作严格支配证明。
// 使用：独立设施建立后、布线和供电前。边界：不比较面积估计，不计储物箱、带节和临时设施，不改变达产和供电验证。
func (b *builder) checkDistributorFacilities(ctx context.Context) error {
	count, _ := ctx.Value(distributorFacilityLimitKey{}).(int)
	if count <= 0 || !b.denseSpatial || b.policy == nil || b.policy.mode != 2 || b.policy.density != densityDense || b.setting.UseMixed {
		return nil
	}
	actual := denseFlyFacilityCount(b.all)
	if actual <= count {
		return nil
	}
	return &blueprint.Error{Code: "GEN_I_DENSITY_DOMINATED", Message: fmt.Sprintf("分离式配送已固定的配送器 %d 台多于本轮已验收方案的 %d 台，后续带尾处理和供电不会删除配送器", actual, count)}
}
