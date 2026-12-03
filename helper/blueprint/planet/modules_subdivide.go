package planet

// 文件职责：在已经选定的星球内试摆多原料制造块；使用：跨星制造装配；边界：保持原分工、整数设备和额定产耗。

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

// subdivideWideRecipes 职责：用经实测较易布线的尺寸试摆宽工区；使用：原星施工前；边界：机组和产耗仍对应原块，原尺寸仍可重试。
func subdivideWideRecipes(ctx context.Context, site industryplan.PlanetPlan) (industryplan.PlanetPlan, []int, error) {
	limitFor := func(p quant.Production) int {
		if p.Capacity == nil {
			return p.MachineCount
		}
		switch {
		case len(p.Inputs) >= 7 || p.RecipeID == 58:
			return 8
		case p.RecipeID == 16 || p.RecipeID == 25:
			// 原油精炼按两路出料布带，硫酸按三路进料布带；减少单组跨行带路，保留原额定总量。
			return 16
		default:
			return p.MachineCount
		}
	}
	if !slices.ContainsFunc(site.Plan.Productions, func(p quant.Production) bool { return p.MachineCount > limitFor(p) }) {
		return site, nil, nil
	}
	rows := make([]quant.Production, 0, len(site.Plan.Productions))
	parents := make([]int, 0, len(site.Plan.Productions))
	ids := make([]string, 0, len(site.BlockIDs))
	for i, p := range site.Plan.Productions {
		pieces := []quant.Production{p}
		if limit := limitFor(p); p.MachineCount > limit {
			line, err := manufacturingMaterial(ctx, site.Plan, pieces, i)
			if err != nil {
				return site, nil, err
			}
			parts, err := industryplan.SplitProductions(ctx, line, limit)
			if err != nil {
				return site, nil, err
			}
			pieces = parts.Productions
		}
		for part, row := range pieces {
			rows = append(rows, row)
			parents = append(parents, i)
			if i < len(site.BlockIDs) {
				id := site.BlockIDs[i]
				if len(pieces) > 1 {
					id = fmt.Sprintf("%s/工区%d", id, part+1)
				}
				ids = append(ids, id)
			}
		}
	}
	site.Plan.Productions, site.BlockIDs = rows, ids
	graph, err := quant.BuildFlowGraphContext(ctx, site.Plan)
	if err != nil {
		return site, nil, err
	}
	site.Plan.FlowGraph = &graph
	return site, parents, nil
}

// moduleSubdivision 职责：保留同一次整星核验中的小工区使用状态和进度上界；使用：几何通过后仍需重试整块时；边界：每次整星核验独立持有。
type moduleSubdivision struct {
	used, retryWhole bool
	placed, reported int
	// replayed 记录已采用的制造落位；后续实体校验失败可清除并回到原搜索。
	replayed manufacturingPlacementKey
	// 直连工区复用导致后续失败时，整星按原摆放流程再核验一次。
	usedGroupReplay, retryGroupReplay bool
	// usedFastSite 标记首轮省略或限时试造的组合，失败时恢复同一合同的原候选。
	usedFastSite, retryFastSite bool
}

// reportPlaced 职责：累计当前试摆的制造设备；使用：单块落位后；边界：重试整块时只上报超过首轮进度的增量。
func (s *moduleSubdivision) reportPlaced(ctx context.Context, count int) {
	if s == nil {
		industryplan.ReportPlacedMachines(ctx, count)
		return
	}
	s.placed += count
	if s.placed > s.reported {
		industryplan.ReportPlacedMachines(ctx, s.placed-s.reported)
		s.reported = s.placed
	}
}

// placeSubdividedModule 职责：在原占用之后试摆两个较小的独立工区；使用：整块低纬试摆失败后、重新生成高纬模板前；边界：两块都落位才提交，保留额定设备和原合同净流，整星仍须复核。
func placeSubdividedModule(ctx context.Context, req *Request, input ProductionRequest, index, workers int, region build.DensityLatitudeOption, catalog *placement.Catalog, templates *sync.Map, boundary *[]build.BoundaryPort) (obstacleIndex, bool) {
	ctx, cancel := search.WithActiveTimeout(ctx, initialTemplateWindow)
	defer cancel()
	plan := input.Plan.Plan
	production := plan.Productions[index]
	material, err := manufacturingMaterial(ctx, plan, []quant.Production{production}, index)
	if err != nil {
		return obstacleIndex{}, false
	}
	parts, err := industryplan.SplitProductions(ctx, material, (production.MachineCount+1)/2)
	if err != nil {
		return obstacleIndex{}, false
	}

	trial := *req
	trial.manufacturingOccupancy = nil
	occupied := newObstacleIndex(append(extendOccupancy(trial, catalog), trial.minerals...))
	options := input.Options
	options.firstVerifiedLayout = true
	var ports []build.BoundaryPort
	for i, part := range parts.Productions {
		material, err := moduleMaterialPlan(ctx, plan, part, index)
		if err != nil {
			return obstacleIndex{}, false
		}
		identity, err := independentTemplateIdentity(material, options.Setting, workers)
		if err != nil {
			return obstacleIndex{}, false
		}
		key := "subdivided/" + region.Value + "/" + identity
		var template moduleTemplate
		if cached, ok := templates.Load(key); ok {
			template = cached.(moduleTemplate)
		} else {
			template, err = generateIndependentTemplate(ctx, options, material, workers, region, false)
			if err != nil {
				return obstacleIndex{}, false
			}
			templates.Store(key, template)
		}
		generated := template.generated
		if generated.SurfacePlan == nil || generated.LogisticsSummary == nil {
			return obstacleIndex{}, false
		}
		label := fmt.Sprintf("制造模块 %d/工区%d", index+1, i+1)
		objects, err := placeManufacturingTemplate(ctx, trial, template.document, generated.SurfacePlan.AnchorLatitudeGrid, region, label, &moduleSiteCursor{}, occupied, catalog)
		if err != nil || len(objects) == 0 {
			return obstacleIndex{}, false
		}
		attachManufacturing(&trial, objects, moduleBoundaryPorts(part, generated.LogisticsSummary.ExternalPorts), template.document.GameVersion, &occupied, catalog, &ports)
	}
	if ctx.Err() != nil {
		return obstacleIndex{}, false
	}
	req.Objects, req.GameVersion = trial.Objects, trial.GameVersion
	*boundary = append(*boundary, ports...)
	return occupied, true
}
