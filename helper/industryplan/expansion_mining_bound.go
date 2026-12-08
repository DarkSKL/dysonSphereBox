package industryplan

// 文件职责：把工艺的守恒下界与同一施工域的矿口上界比较。使用：已经验成底档的扩产试排。
// 边界：证书仅排除当前具体工艺，保留原外供、其它工艺以及所有未能证明的分工候选。

import (
	"context"
	"fmt"
	"slices"

	"DysonSphereBox/helper/quant"
)

// fixedMiningProofKey 标记一次 Plan 内首次验成的星域；其它订单及普通单不会共享它。
type fixedMiningProofKey struct{}

// fixedMiningProof 缓存同一星域和同一矿机设置的完整上界；取消的分支没有可复用的计算结果。
type fixedMiningProof struct {
	world    World
	settings MiningSettings
	rates    map[int64]float64
	upper    float64
	checked  bool
}

// fixedCoalShortfall 在本档实际采用的配方、科技和硅矿回退确定后检查最低采煤需求。
// 先用已验实物排除无需精算的情况，再比较精确物料下界与可复算的全域上界；任何一端未知都继续施工。
func fixedCoalShortfall(ctx context.Context, req *Request, base quant.Result, prior *Result) (Result, bool) {
	proof, _ := ctx.Value(fixedMiningProofKey{}).(*fixedMiningProof)
	if proof == nil || prior == nil || !prior.Verified || prior.miningSnapshotID == "" || prior.miningSnapshotID != proof.world.SnapshotID ||
		!enabled(req.EnableMining, true) || !req.Mining.MaximizeOutput || req.Mining.FacilityID != 2316 || slices.Contains(base.ExternalInputItemIDs, coalItemID) {
		return Result{}, false
	}
	if proof.checked && proof.settings == req.Mining && proof.rates == nil {
		return Result{}, false
	}
	observed := 0.
	for _, actual := range prior.Actuals {
		observed += actual.ConnectedMining[coalItemID]
	}
	need := recipeItemRate(base.RawInputs, coalItemID)
	// 当两项替代均已验成、距离实接产能不足一个收敛步时，即使整域尚有余量，也先用各星几何避免超派。
	constrainSites := need > 0 && need*expansionTolerance >= observed && usesExpansionOrganic(*prior) && usesExpansionKimberlite(*prior)
	if need <= observed && !constrainSites || ctx.Err() != nil {
		return Result{}, false
	}
	var floor float64
	if need > observed {
		var err error
		floor, err = quant.RawInputFloor(ctx, req.Quant, coalItemID)
		if err != nil || !finite(floor) {
			return Result{}, false
		}
	}
	if !constrainSites && floor <= observed+quant.FlowTolerance(floor, observed) {
		return Result{}, false
	}
	if !proof.checked || proof.settings != req.Mining {
		rates, err := proof.world.FixedMiningUpper(ctx, proof.world.Planets, coalItemID, req.Mining)
		if err != nil || ctx.Err() != nil {
			return Result{}, false
		}
		proof.rates, proof.upper, proof.checked, proof.settings = nil, 0, true, req.Mining
		if len(rates) == 0 || len(rates) != len(proof.world.Planets) {
			return Result{}, false
		}
		for _, site := range proof.world.Planets {
			rate, found := rates[site.ID]
			if !found || !finite(rate) || rate < 0 {
				return Result{}, false
			}
			proof.upper += rate
		}
		proof.rates = rates
	}
	for id, actual := range prior.Actuals {
		connected, upper := actual.ConnectedMining[coalItemID], proof.rates[id]
		if connected > upper+quant.FlowTolerance(connected, upper) {
			return Result{}, false
		}
	}
	req.coalMiningUpper = proof.rates
	if floor <= proof.upper+quant.FlowTolerance(floor, proof.upper) {
		return Result{}, false
	}
	gap := ResourceGap{ItemID: coalItemID, RequiredPerMinute: floor, AvailablePerMinute: proof.upper, ShortfallPerMinute: floor - proof.upper}
	return Result{Plan: base, CenterPlanetID: req.CenterPlanetID, Preference: req.Preference, Logistics: req.Logistics,
		Status: "infeasible", ResourceGaps: []ResourceGap{gap}, Warnings: []string{fmt.Sprintf(
			"当前工艺至少需要 %.3f 煤/min，所选 %d 颗星球的新建矿区最多可接出 %.3f 煤/min，缺口至少约 %.3f 煤/min。", floor, len(proof.rates), proof.upper, gap.ShortfallPerMinute)}}, true
}
