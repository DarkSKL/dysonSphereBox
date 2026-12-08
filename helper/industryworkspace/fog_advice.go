package industryworkspace

// 文件职责：把已核对的原料缺口、当前配方和存档中的真实黑雾基地关联到一起。建议供玩家选址，独立于规划器的物料、运力与导出判断。

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// fogDropRule 保存原版能否掉落该物品的条件；外主题减产只用于识别是否仍可掉落，不换算击杀产能。
type fogDropRule struct {
	minimumLevel                        int
	themeMask                           uint32
	reducedOutsideTheme, alwaysUnlocked bool
	unlockRecipes                       []int
}

// fogBaseCandidate 保存同一星球已实体化基地中等级最高者，以及与本单已知收货地点的距离。
type fogBaseCandidate struct {
	farmsite FogFarmSite
	theme    uint32
	distance float64
}

// annotateFogAdvice 只在确有资源差额时读基地和配方。未查完的矿源保持未定，正式验收不引入黑雾供给。
func (b *Bundle) annotateFogAdvice(snapshot *saveanalysis.Snapshot, selection Selection) {
	if snapshot == nil || len(b.Report.ResourceGaps) == 0 {
		return
	}
	bases := b.fogBases(snapshot, selection.Sites)
	graph := b.Plan.Plan.FlowGraph
	if graph == nil && len(b.Plan.Plan.Productions) > 0 {
		if derived, err := quant.BuildFlowGraph(b.Plan.Plan); err == nil {
			graph = &derived
		}
	}
	coverage := make(map[int64]int)
	for _, gap := range b.Report.ResourceGaps {
		advice := FogAdvice{ItemID: gap.ItemID}
		switch {
		case gap.PendingPlanets+gap.UnknownPlanets > 0:
			advice.Message = "还有星球的矿源未查明，查完后才能确定每分钟需要补多少。"
		case !snapshot.DarkFogCombatEnabled():
			advice.Message = "这份存档未启用黑雾地面战斗。"
		case snapshot.DarkFogDropScale() <= 0:
			advice.Message = "存档中的黑雾残骸产出倍率为零。"
		default:
			advice.Options = fogRecoveryOptions(b.Plan.Plan, graph, gap)
			if len(advice.Options) == 0 {
				advice.Message = "本单的原料与可单独替代的制造环节中，没有可回收的黑雾掉落物。"
			}
			coveredSites := make(map[int64]bool)
			for i := range advice.Options {
				o := &advice.Options[i]
				o.Sites, o.Message = eligibleFogSites(snapshot, bases, *o)
				for _, site := range o.Sites {
					coveredSites[site.PlanetID] = true
				}
			}
			for id := range coveredSites {
				coverage[id]++
			}
		}
		b.Report.FogAdvice = append(b.Report.FogAdvice, advice)
	}
	// 一颗星对多种缺口的支持已汇总，再稳定排序。每个物品仅保留三个首选基地，避免桥接大批重复坐标。
	for i := range b.Report.FogAdvice {
		advice := &b.Report.FogAdvice[i]
		for j := range advice.Options {
			o := &advice.Options[j]
			for k := range o.Sites {
				o.Sites[k].GapCount = coverage[o.Sites[k].PlanetID]
			}
			slices.SortFunc(o.Sites, func(a, b FogFarmSite) int {
				if d := cmp.Compare(b.GapCount, a.GapCount); d != 0 {
					return d
				}
				if a.ReducedByTheme != b.ReducedByTheme {
					if a.ReducedByTheme {
						return 1
					}
					return -1
				}
				if d := cmp.Compare(bases[a.PlanetID].distance, bases[b.PlanetID].distance); d != 0 {
					return d
				}
				if d := cmp.Compare(b.Level, a.Level); d != 0 {
					return d
				}
				return cmp.Compare(a.PlanetID, b.PlanetID)
			})
			o.Sites = o.Sites[:min(3, len(o.Sites))]
		}
		slices.SortFunc(advice.Options, func(a, b FogRecoveryOption) int {
			if (len(a.Sites) > 0) != (len(b.Sites) > 0) {
				if len(a.Sites) > 0 {
					return -1
				}
				return 1
			}
			if d := cmp.Compare(b.ReplacesPerMinute, a.ReplacesPerMinute); d != 0 {
				return d
			}
			if a.ItemID != b.ItemID {
				if a.ItemID == advice.ItemID {
					return -1
				}
				if b.ItemID == advice.ItemID {
					return 1
				}
			}
			if d := cmp.Compare(a.MinimumLevel, b.MinimumLevel); d != 0 {
				return d
			}
			return cmp.Compare(a.ItemID, b.ItemID)
		})
	}
}

// fogBases 按原版地面实体筛出可定位的基地。一个星球有多个基地时同等条件优先最高等级，其次按基地编号。
func (b *Bundle) fogBases(snapshot *saveanalysis.Snapshot, sites []Site) map[int64]fogBaseCandidate {
	delivery := make(map[int64]bool)
	for i, target := range b.Request.Planning.Quant.Targets {
		id := b.Request.Planning.DeliveryPlanetIDs[target.ItemID]
		if i < len(b.Request.Planning.TargetPlanetIDs) {
			id = b.Request.Planning.TargetPlanetIDs[i]
		}
		if id == 0 {
			id = b.Report.CenterPlanetID
		}
		if id == 0 {
			id = b.Request.Planning.CenterPlanetID
		}
		if id != 0 {
			delivery[id] = true
		}
	}
	var destinations []galaxy.Vector
	for _, site := range sites {
		if delivery[site.ID] {
			destinations = append(destinations, site.Position)
		}
	}
	bases := make(map[int64]fogBaseCandidate)
	for _, site := range sites {
		if site.Gas {
			continue
		}
		var best saveanalysis.RelayZone
		for _, base := range snapshot.GroundBaseZones(site.ID) {
			if !base.Realized || base.BaseID <= 0 {
				continue
			}
			if best.BaseID == 0 || base.Level > best.Level || (base.Level == best.Level && base.BaseID < best.BaseID) {
				best = base
			}
		}
		if best.BaseID == 0 {
			continue
		}
		c := fogBaseCandidate{distance: math.Inf(1)}
		if bit, known := fogThemeBits[snapshot.PlanetThemeID(site.ID)]; known {
			c.theme = 1<<(bit&31) | 1<<24
		}
		p := best.Position
		c.farmsite = FogFarmSite{PlanetID: site.ID, BaseID: best.BaseID, Level: best.Level, Longitude: math.Atan2(p.X, -p.Z) * 180 / math.Pi, Latitude: math.Atan2(p.Y, math.Hypot(p.X, p.Z)) * 180 / math.Pi}
		for _, pos := range destinations {
			dx, dy, dz := site.Position.X-pos.X, site.Position.Y-pos.Y, site.Position.Z-pos.Z
			c.distance = math.Min(c.distance, dx*dx+dy*dy+dz*dz)
		}
		bases[site.ID] = c
	}
	return bases
}

// eligibleFogSites 按历史解锁、地面等级、星球主题和该星有效掉落筛选逐项核对。原因按最后实际到达的条件给出。
func eligibleFogSites(snapshot *saveanalysis.Snapshot, bases map[int64]fogBaseCandidate, option FogRecoveryOption) ([]FogFarmSite, string) {
	rule := fogDropRules[option.ItemID]
	if !rule.alwaysUnlocked && !snapshot.DarkFogDropItemUnlocked(int64(option.ItemID)) && !slices.ContainsFunc(rule.unlockRecipes, snapshot.RecipeUnlocked) {
		return nil, "存档科技尚未解锁这种掉落物。"
	}
	if len(bases) == 0 {
		return nil, "本档尚未发现有实体和坐标的黑雾地面基地。"
	}
	var sites []FogFarmSite
	var reachedLevel, possibleTheme, unknownTheme bool
	for _, candidate := range bases {
		site := candidate.farmsite
		if site.Level < int64(rule.minimumLevel) {
			continue
		}
		reachedLevel = true
		if candidate.theme == 0 && rule.themeMask != math.MaxInt32 {
			unknownTheme = true
			continue
		}
		site.ReducedByTheme = rule.themeMask&candidate.theme != candidate.theme
		if site.ReducedByTheme && !rule.reducedOutsideTheme {
			continue
		}
		possibleTheme = true
		if snapshot.DarkFogDropAllowed(site.PlanetID, int64(option.ItemID)) {
			sites = append(sites, site)
		}
	}
	switch {
	case len(sites) > 0:
		return sites, ""
	case !reachedLevel:
		return nil, fmt.Sprintf("本档已找到的地面基地都低于 %d 级。", rule.minimumLevel)
	case !possibleTheme && unknownTheme:
		return nil, "部分基地所在星球的掉落主题尚未核实。"
	case !possibleTheme:
		return nil, "达到等级的基地所在星球不能掉落这种物品。"
	default:
		return nil, "符合条件的星球已关闭这种物品的掉落，可在游戏的黑雾掉落筛选中调整。"
	}
}
