package industryworkspace

// 文件职责：为规划中的外供缺口补充轨道采集依据并生成施工步骤。
// 使用：工作区报告、分享 ZIP 与蓝图书；边界：不分配采集星、运力或游戏内航线。

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

// annotateOrbitalSupply 从同次规划的资源摘要补充采集候选，供页面与施工说明复用。
// 逻辑流：区分规划判定的采集缺口和持续外供，保留有真实气态资源的候选，再排除明确禁运的星球。
// 边界：普通外供仅在物料无制造配方且禁运过滤后仍有候选时提示采集选项；真正的采集缺口保留空候选诊断。
func (b *Bundle) annotateOrbitalSupply(world industryplan.World, sites map[int64]Site, data *quant.Dataset) {
	for i := range b.Report.External {
		e := &b.Report.External[i]
		switch e.Kind {
		case "collector-disabled", "collector-placement":
		case "declared-input":
			if !data.ExternalOnly[data.ByID[e.ItemID].Name] {
				continue
			}
		default:
			continue
		}
		if receiver, ok := sites[e.PlanetID]; !ok || receiver.Gas || e.PeerPlanetID != 0 || e.RatePerMinute <= 0 {
			continue
		}
		supply := &industryplan.OrbitalSupply{}
		for _, p := range world.Planets {
			if p.Buildable || p.ID == e.PlanetID || !slices.ContainsFunc(p.Resources, func(r industryplan.Resource) bool {
				return r.ItemID == e.ItemID && r.Kind == "orbital" && (r.Source == "saved" || r.Source == "generated") && r.BaseRatePerMinute > 0
			}) {
				continue
			}
			if world.RemoteRules != nil {
				if _, banned := world.RemoteRules(p.ID, e.PlanetID, int64(e.ItemID)); banned {
					continue
				}
			}
			site := sites[p.ID]
			name := site.Name
			if name == "" {
				name = p.Name
			}
			if site.Star != "" && name != "" {
				name = site.Star + " / " + name
			}
			supply.Candidates = append(supply.Candidates, industryplan.OrbitalCandidate{PlanetID: p.ID, Name: name})
		}
		if len(supply.Candidates) > 0 || e.Kind != "declared-input" {
			slices.SortFunc(supply.Candidates, func(a, b industryplan.OrbitalCandidate) int {
				return cmp.Compare(a.PlanetID, b.PlanetID)
			})
			e.OrbitalSupply = supply
		}
	}
}

// writeOrbitalSupply 根据已归属的物料缺口输出施工步骤，供两种导出共用。
// 边界：空候选只说明缺口及外供重算，不建议施工；有候选时也只核验蓝图接入口，不保证原版收货。
func (b *Bundle) writeOrbitalSupply(out *strings.Builder, e industryplan.External, item, receiver string) {
	if len(e.OrbitalSupply.Candidates) == 0 {
		fmt.Fprintf(out, "\n轨道采集缺口　%s　固态收货星 %s　需 %s 件/分钟。当前没有可用的轨道采集候选。请改用其他方式持续供货，并将该物料加入「持续外供物品」后重新规划。", item, receiver, industryplan.DemandText(e.RatePerMinute))
		return
	}
	if e.Kind == "declared-input" {
		fmt.Fprintf(out, "\n持续外供　%s　固态收货星 %s　需 %s 件/分钟。可尝试手动轨道采集，也可用其他持续供货方式。\n", item, receiver, industryplan.DemandText(e.RatePerMinute))
	} else {
		fmt.Fprintf(out, "\n手动轨道采集　%s　固态收货星 %s　需 %s 件/分钟。当前规划无法自动生成采集施工图。\n", item, receiver, industryplan.DemandText(e.RatePerMinute))
	}
	out.WriteString("  若原方案因无法自动生成采集而不能导出，将该物料加入「持续外供物品」后重新规划。\n  采集星未指定。")
	var candidates []string
	for _, source := range e.OrbitalSupply.Candidates {
		if source.Name != "" {
			candidates = append(candidates, fmt.Sprintf("%s（%d）", source.Name, source.PlanetID))
		} else {
			candidates = append(candidates, fmt.Sprintf("星球 %d", source.PlanetID))
		}
	}
	fmt.Fprintf(out, "存档资源候选：%s。请选择有该物料且允许运输的气态星。原版气态星不能粘贴蓝图，在赤道手动放置轨道采集器。\n", strings.Join(candidates, "、"))
	if b.Report.Exportable && slices.ContainsFunc(b.Report.Planets, func(p PlanetSheet) bool {
		return p.ID == e.PlanetID && slices.ContainsFunc(p.Ports, func(port industryplan.Port) bool {
			return port.ItemID == e.ItemID && port.Kind == "external" && port.PeerPlanetID == 0 && port.RatePerMinute+quant.FlowTolerance(port.RatePerMinute, e.RatePerMinute) >= e.RatePerMinute
		})
	}) {
		out.WriteString("  蓝图已核验该物料的本地外供接入口。")
	} else {
		out.WriteString("  先在收货星确认该物料的本地外供接入口。")
	}
	out.WriteString("若使用轨道采集，在收货星对应物料的星际物流塔货槽设置「星际需求」，启用「轨道采集器」，给塔供电并装入运输船。\n")
	out.WriteString("  若接入塔已设为「指定优先」或受规划站组约束，且承担规划内航线，保留它的航线和站组。另建专用星际物流塔，允许普通配对、不加入规划站组，按上述步骤接收采集物，再用传送带持续送入原外供接入口。核对天体航线、禁运及运输船航程，跨恒星时按实际航程备好翘曲器。\n")
	out.WriteString("  采集器及收货船数由玩家按实测补足。持续收货尚待原版游戏验证，请连续观察到货速率能否维持上述需求。")
}
