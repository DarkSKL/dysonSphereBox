package industryworkspace

// 文件职责：对已选工地重排后出现的独立收料塔试用行星站，保留未替换的原工地。
// 使用：每轮收发重排后试验，对最终施工编码独立复验。边界：仅消费当轮候选，不能复用旧站点证据。

import (
	"context"
	"fmt"

	"DysonSphereBox/helper/industryplan"
)

// preferReceiverSites 职责：逐星重验实物分图及既有合同；使用：本轮收发已验收后；边界：可选方案任一步失败都保留原塔。
func preferReceiverSites(ctx context.Context, plan *industryplan.Result, limits constructionLimits) bool {
	changed := false
	for _, site := range plan.Planets {
		if ctx.Err() != nil {
			break
		}
		old := plan.Actuals[site.PlanetID]
		base, _ := old.Artifact.(*verifiedConstruction)
		if base == nil || len(base.parts) == 0 {
			continue
		}
		// 取走的仅为临时副本，不改变原图、矿机见证或已验收的外运配置。
		trial := base.layout.TakeReceiverTrial()
		if trial == nil || trial.ReceiverCount() == 0 || trial.StationCount < site.StationCount ||
			trial.StationCount+trial.ReceiverCount() != base.layout.StationCount ||
			trial.BuildingCount != base.layout.BuildingCount || trial.RequiredGridMW > base.layout.RequiredGridMW {
			continue
		}
		candidate := *base
		candidate.layout = *trial
		candidate.parts = []ConstructionPart{{Code: trial.Blueprint, Buildings: trial.BuildingCount, FoundationCells: trial.FoundationCells, Kind: "whole"}}
		if limits.Enabled && (trial.BuildingCount > limits.MaxBuildings || trial.FoundationCells > limits.MaxFoundation) {
			parts, err := splitConstructionBlueprintAt(ctx, trial.Blueprint, limits.MaxBuildings, limits.MaxFoundation, &trial.Anchor.Latitude)
			if err != nil || len(parts) == 0 || len(parts) > len(base.parts) {
				continue
			}
			candidate.parts = parts
			candidate.layout.Blueprint = ""
		}
		codes := make([]string, len(candidate.parts))
		for i, part := range candidate.parts {
			codes[i] = part.Code
		}
		if trial.VerifyReceivers(ctx, codes) != nil {
			continue
		}
		next := old
		next.Artifact = &candidate
		next.Charging = trial.Actual.Charging
		next.PlanetaryChargeJoules = trial.Actual.PlanetaryChargeJoules
		if !withinStartupPower(next) || checkExportSite(site, old, next, base.separate) != nil {
			continue
		}
		plan.Actuals[site.PlanetID] = next
		changed = true
	}
	return changed
}

// checkReceiverSheets 职责：核对重新编码后的最终站点；使用：站组和跨星物流归档后；边界：实际工地已换回原塔时不套用旧凭证。
func (b *Bundle) checkReceiverSheets(ctx context.Context) error {
	for _, site := range b.Report.Planets {
		actual := b.Plan.Actuals[site.ID]
		built, _ := actual.Artifact.(*verifiedConstruction)
		if built == nil || built.layout.ReceiverCount() == 0 {
			continue
		}
		if site.Stations != built.layout.StationCount+built.layout.ReceiverCount() || actual.PlanetaryChargeJoules != built.layout.Actual.PlanetaryChargeJoules {
			return fmt.Errorf("星球 %d 行星收货站数或预充预算不一致", site.ID)
		}
		codes := make([]string, len(site.Sheets))
		for i, s := range site.Sheets {
			codes[i] = b.Codes[s.ID]
		}
		if err := built.layout.VerifyReceivers(ctx, codes); err != nil {
			return fmt.Errorf("星球 %d 行星收货站回放失败：%w", site.ID, err)
		}
	}
	return ctx.Err()
}
