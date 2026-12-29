package build

// 文件职责：验证同料多去向的末端分流。使用：按整机、拆行和显式拓扑回归。
// 边界：只改变分拣器、接收行和额定需求，不依赖具体物料编号或几何布局。
import (
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// TestConveyorOutputShares 职责：应在末路超取且单臂能精确限制用量时保留独立取料。
// 使用：同一来源按 60 和 90 件/分分别送往两行。边界：直通已指定、标称用量刚好、
// 多源分担、外部输出和分拣能力不匹配时，仍按既有规则选择末路。
func TestConveyorOutputShares(t *testing.T) {
	const item = 17
	b := builder{policy: &assemblyPolicy{mode: 2, density: densityDense}, setting: Setting{InserterLv: 1}}
	origin := &transportRow{}
	dst := &transportRow{count: 2}
	dst.info.MachineCount = 4
	dst.info.netInputs = map[int]materialRate{item: exact.Int(180)}
	dst.info.facts = &quant.ProductionFacts{ConfiguredRecipeInputs: map[int]materialRate{item: exact.Int(240)}}
	side := &transportRoute{from: origin, to: &transportRow{}, edge: quant.FlowEdge{ItemID: item}, rate: exact.Int(60)}
	tail := &transportRoute{from: origin, to: dst, edge: side.edge, rate: exact.Int(90)}
	routes := []*transportRoute{side, tail}
	check := func(reason string, want bool) {
		t.Helper()
		if b.separateOutputShares(origin, routes) != want {
			t.Errorf("%s：应保留独立末路=%t", reason, want)
		}
	}
	check("分行后名义需求120，计划90", true)
	origin.terminalTrunk = tail
	check("有明确末路", false)
	origin.terminalTrunk = nil
	dst.info.facts.ConfiguredRecipeInputs[item] = exact.Int(180)
	check("无额外需求", false)
	dst.info.facts.ConfiguredRecipeInputs[item] = exact.Int(240)
	b.setting.InserterLv = 2
	check("单臂不能精确限定计划份额", false)
	b.setting.InserterLv = 1
	dst.info.netInputs[item] = exact.Int(200)
	check("另有供料端", false)
	dst.info.netInputs[item] = exact.Int(180)
	tail.to = nil
	check("厂界出货", false)
	tail.to = dst
	check("恢复原始份额", true)
	b.policy.mode = 1
	check("直连沿用自身分流", false)
	b.policy.mode = 3
	check("塔物流保留塔口分配", false)
}
