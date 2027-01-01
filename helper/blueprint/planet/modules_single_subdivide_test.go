package planet

// 文件职责：核验单星不能同纬放齐的整数工区。使用：实际原版模板、干地选址和严格回读。边界：不代替真实存档的整星供电验收。

import (
	"math"
	"sync"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

// TestSingleSubdivisionAcrossNativeBands 验证任一纬带只能容下一个独立半块时，另一半可在原星另一纬带完整接入。
func TestSingleSubdivisionAcrossNativeBands(t *testing.T) {
	ctx := WithTemplateCache(t.Context())
	base := moduleRegionTestPlan(t, ctx, 2394.728541090909)
	if len(base.Productions) != 1 || base.Productions[0].MachineCount != 32 {
		t.Fatal("需要一个额定32机且有实际流量尾数的铁块工区")
	}
	row := base.Productions[0]
	needPower := true
	options := ProductionOptions{Setting: build.Setting{NeedPower: &needPower, BeltLv: 3, InserterLv: 3}, subdivision: &moduleSubdivision{}}
	input := ProductionRequest{Plan: industryplan.PlanetPlan{PlanetID: 101, Plan: base, SinglePlanet: true}, Options: options}
	for _, raw := range base.RawInputs {
		input.Plan.Ports = append(input.Plan.Ports, industryplan.Port{ItemID: raw.ItemID, Kind: "external", RatePerMinute: raw.RatePerMinute})
	}
	input.Plan.Ports = append(input.Plan.Ports, industryplan.Port{ItemID: row.MainItemID, Kind: "export", PeerPlanetID: 102, RatePerMinute: row.OutputCount})
	line, err := manufacturingMaterial(ctx, base, []quant.Production{row}, 0)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := industryplan.SplitProductions(ctx, line, 16)
	if err != nil {
		t.Fatal(err)
	}
	material, err := moduleMaterialPlan(ctx, base, parts.Productions[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	key, err := independentTemplateIdentity(material, options.Setting, 2)
	if err != nil {
		t.Fatal(err)
	}
	var regions []build.DensityLatitudeOption
	for _, region := range build.DensityLatitudeOptions() {
		if region.Position == "center" && region.Tier == 2 {
			regions = append(regions, region)
		}
	}
	step, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	templates := ctx.Value(templateCacheKey{}).(*sync.Map)
	var dry [][4]float64
	options.firstVerifiedLayout = true
	for _, region := range regions {
		shape, err := generateIndependentTemplate(ctx, options, material, 2, region, false)
		if err != nil {
			t.Fatal(err)
		}
		templates.Store("subdivided/"+region.Value+"/"+key, shape)
		origin := Position{Latitude: float64(float32(shape.generated.SurfacePlan.AnchorLatitudeGrid) * float32(step))}
		objects, err := ProjectDocument(ctx, shape.document, origin, "半块陆地轮廓")
		if err != nil {
			t.Fatal(err)
		}
		patch := [4]float64{math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)}
		for _, object := range objects {
			for _, point := range []Position{object.First, object.Second} {
				lon := math.Remainder(point.Longitude, 2*math.Pi)
				patch[0], patch[1] = min(patch[0], lon), max(patch[1], lon)
				patch[2], patch[3] = min(patch[2], point.Latitude), max(patch[3], point.Latitude)
			}
		}
		dry = append(dry, patch)
	}
	const pad = .018
	req := Request{PlanetID: 101, wet: func(point Position) (bool, bool) {
		lon := math.Remainder(point.Longitude, 2*math.Pi)
		for _, patch := range dry {
			if lon >= patch[0]-pad && lon <= patch[1]+pad && point.Latitude >= patch[2]-pad && point.Latitude <= patch[3]+pad {
				return false, true
			}
		}
		return true, true
	}}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var partial []build.BoundaryPort
	for _, region := range regions {
		if _, placed := placeSubdividedModule(ctx, &req, input, 0, 2, region, catalog, templates, &partial); placed || len(req.Objects) != 0 || len(partial) != 0 || req.GameVersion != "" {
			t.Fatalf("只有一个半块的位置时不能提交：%s, 实体=%d, 带口=%d", region.Value, len(req.Objects), len(partial))
		}
	}
	var actual industryplan.PlanetActual
	// 以非空直连图进入单星首轮, 当前行已是无邻边的独立工区。
	if err := appendManufacturingRows(ctx, &req, input, &actual, catalog, make(directModules, 1), []int{0}); err != nil {
		t.Fatal(err)
	}
	if !input.Options.subdivision.usedFastSite {
		t.Fatal("跨纬分块必须由整星快试后备保护")
	}
	var north, south int
	for _, object := range req.Objects {
		if int(object.Building.RecipeID) == row.RecipeID && int(object.Building.ItemID) == row.MachineID {
			if object.First.Latitude > 0 {
				north++
			} else {
				south++
			}
		}
	}
	if north != 16 || south != 16 {
		t.Fatalf("应分别在两块干地落位额定16台：北%d 南%d", north, south)
	}
	for _, want := range input.Plan.Ports {
		var rate float64
		for _, port := range actual.Ports {
			if port.ItemID == want.ItemID && port.Kind == want.Kind && port.PeerPlanetID == want.PeerPlanetID {
				rate += port.RatePerMinute
			}
		}
		if math.Abs(rate-want.RatePerMinute) > quant.FlowTolerance(rate, want.RatePerMinute) {
			t.Fatalf("分块不得改变端口 %+v，实际 %g/min", want, rate)
		}
	}
	built, err := Build(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := blueprint.Decode(built.Blueprint, true)
	if err != nil || doc.Summary.ItemCounts[int16(row.MachineID)] != row.MachineCount {
		t.Fatalf("严格回读丢失合规设备：%v", err)
	}
}
