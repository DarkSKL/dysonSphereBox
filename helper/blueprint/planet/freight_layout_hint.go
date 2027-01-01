package planet

// 文件职责：为同一工地补仓及收发分离复用已验图的制造分块顺序。
// 使用：固定分工的单次快试。边界：只保存工序身份和搜索偏好，所有落点、出矿、货流和用电都重新实测。
import (
	"maps"
	"slices"
)

// FreightLayoutHint 仅描述普通布局失败后才选中的整块或按机位实测拆分的工区。
type FreightLayoutHint struct {
	PlanetID                     int64
	Blocks                       []string
	Whole, Full, NoReplay, Forks bool
	Splits                       map[int]int
}

// freightLayoutHint 跟随本次实物结果保存，不在抢先试排或取消时替换其它工地的回执。
func freightLayoutHint(input ProductionRequest) *FreightLayoutHint {
	t := input.Options.subdivision
	site := input.Plan
	if t == nil || !t.retryWhole && len(t.measured) == 0 || site.SinglePlanet || site.PlanetID <= 0 ||
		len(site.BlockIDs) == 0 || len(site.BlockIDs) != len(site.Plan.Productions) || slices.Contains(site.BlockIDs, "") {
		return nil
	}
	return &FreightLayoutHint{PlanetID: site.PlanetID, Blocks: slices.Clone(site.BlockIDs),
		Whole: t.retryWhole, Full: t.retryFastSite, NoReplay: t.retryGroupReplay, Forks: t.probeForks, Splits: maps.Clone(t.measured)}
}

// firstFreightLayout 在已完成实际合并的工序上按编号复核。身份不符时恢复首轮原设置。
func firstFreightLayout(input ProductionRequest) *moduleSubdivision {
	h := input.Options.FreightLayout
	if !input.Options.ProbeArrivalLayout || h == nil || input.Plan.SinglePlanet || h.PlanetID != input.Plan.PlanetID ||
		len(h.Blocks) == 0 || !slices.Equal(h.Blocks, input.Plan.BlockIDs) || len(h.Blocks) != len(input.Plan.Plan.Productions) {
		return &moduleSubdivision{retryFastSite: input.Plan.RetryFactoryTemplates}
	}
	return &moduleSubdivision{retryWhole: h.Whole, retryFastSite: h.Full || input.Plan.RetryFactoryTemplates,
		retryGroupReplay: h.NoReplay, probeForks: h.Forks, measured: maps.Clone(h.Splits)}
}
