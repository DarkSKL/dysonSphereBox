package industryplan

// 文件职责：核算整线玩家外供临界光子；使用：量化预检与候选结算；边界：同一上限覆盖所有星球和辅助燃料。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/quant"
)

// criticalPhotonID 职责：标识原版临界光子；使用：量化、接收与外供核算；边界：物品编号与配方编号无关。
const criticalPhotonID = 1208

// ValidateExternalPhotonLimit 职责：检查玩家外供限额；使用：工作区入口与领域规划；边界：省略或零有效，其他模式忽略留存值。
func (s DysonSettings) ValidateExternalPhotonLimit() error {
	if limit := s.ExternalPhotonLimitPerMinute; s.Mode == "external" && limit != nil && (!finite(*limit) || *limit < 0) {
		return fmt.Errorf("临界光子外供上限须为有限的非负数")
	}
	return nil
}

// externalPhotonSupply 职责：结算配方和供电的外部净流入；使用：全线量化预检与最终候选；边界：RawInputs 已包含内制燃料及显式来料，只另加直接外供的发电消耗，内部路线不进入外供账。
func externalPhotonSupply(settings DysonSettings, plan quant.Result, external []External) *ExternalPhotonSupply {
	if settings.Mode != "external" {
		return nil
	}
	supply := &ExternalPhotonSupply{LimitPerMinute: settings.ExternalPhotonLimitPerMinute}
	for _, input := range plan.RawInputs {
		if input.ItemID == criticalPhotonID {
			supply.RequiredPerMinute += input.RatePerMinute
		}
	}
	for _, input := range external {
		if input.ItemID == criticalPhotonID && input.Kind == "fuel-input" && input.PeerPlanetID == 0 {
			supply.RequiredPerMinute += input.RatePerMinute
		}
	}
	if limit := supply.LimitPerMinute; limit != nil {
		required := supply.RequiredPerMinute
		// 只消去小数等值运算的舍入误差；零供给不能覆盖任何正需求。
		if required > *limit && (*limit == 0 || required-*limit > 8*(required-math.Nextafter(required, 0))) {
			supply.ShortfallPerMinute = required - *limit
		}
	}
	return supply
}

// shortfallMessage 职责：解释已核算的外供缺口；使用：候选拒绝或预检；边界：仅对已给出上限且实际短缺的结果调用。
func (s *ExternalPhotonSupply) shortfallMessage() string {
	return fmt.Sprintf("全线需要 %.9g 件临界光子/分钟，玩家外供上限为 %.9g 件/分钟，缺少 %.9g 件/分钟。请增加外供或调整产量、配方与电源。", s.RequiredPerMinute, *s.LimitPerMinute, s.ShortfallPerMinute)
}
