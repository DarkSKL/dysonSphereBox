package industryplan

// 文件职责：核对有矿、有空闲陆面的原交付星能承接替代工艺。
// 使用：以公开规划入口对比普通、指定配方与充分开发的同量工包。
// 边界：验证器仅返回受控实物回执，不代替真实存档的逐栋施工。

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestDevelopmentTriesFactoryOnRetainedDeliverySite 验证旧制造量为零不妨碍已有工地承接新厂。实摆退件仍须保留完整原工包。
func TestDevelopmentTriesFactoryOnRetainedDeliverySite(t *testing.T) {
	const receiver, factory, center = 101, 102, 103
	req := Request{CenterPlanetID: center, TargetPlanetIDs: []int64{receiver}, Profile: "low", Preference: "construction", EnablePower: true,
		Energy: EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2211, FuelItemID: 1802}},
		Quant:  quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: expansionDiamondID, RatePerMinute: 420}}},
	}
	world := World{SnapshotID: "delivery-site", RecipeUnlocked: func(int) bool { return true }, Planets: []Planet{
		{ID: receiver, StarID: 2, Buildable: true, ResourcesKnown: true, Position: [3]float64{200000}, Resources: []Resource{
			{ItemID: kimberliteItemID, Kind: "solid", Source: "saved", CapacityPerMinute: 1600, UnitRatePerMinute: 360},
		}},
		{ID: factory, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{
			{ItemID: coalItemID, Kind: "solid", Source: "saved", CapacityPerMinute: 1600, UnitRatePerMinute: 360},
		}},
		{ID: center, StarID: 2, Buildable: true, ResourcesKnown: true, Position: [3]float64{201000}},
	}}
	trials := 0
	reject := false
	validate := func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		if site.PlanetID == receiver && usesExpansionKimberlite(Result{Plan: site.Plan}) {
			trials++
			if reject {
				return PlanetActual{}, errors.New("已有实体阻挡新厂")
			}
		}
		mined := map[int]float64{}
		for _, mine := range site.Mines {
			mined[mine.ItemID] += mine.RatePerMinute
		}
		return PlanetActual{Ports: site.Ports, ConnectedMining: mined, Power: site.Power}, nil
	}
	ordinary, err := Plan(t.Context(), req, world, validate, nil)
	if err != nil || !ordinary.Verified || ordinary.CenterPlanetID != center || !slices.Equal(worksiteIDs(ordinary), []int64{receiver, factory}) ||
		ordinary.Planets[0].PlanetID != receiver || ordinary.Planets[0].Plan.MachineCount != 0 {
		t.Fatalf("基准应在独立厂星制造、交付星无厂、中心不施工：星球 %v，错误 %v，警告 %v", worksiteIDs(ordinary), err, ordinary.Warnings)
	}
	data, err := quant.LoadVanillaDataset(req.Quant.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	name := data.ByID[expansionDiamondID].Name
	locked := req
	locked.Quant.Scheme.ItemRecipeChoices = map[string]int{name: developmentRecipeIndex(data, name, kimberliteRecipeID)}
	manual, err := Plan(t.Context(), locked, world, validate, nil)
	if err != nil || !manual.Verified || !slices.Equal(worksiteIDs(manual), []int64{receiver}) || trials != 1 {
		t.Fatalf("同供能和交付设置的指定配方应可施工：星球 %v，核验 %d，错误 %v，警告 %v", worksiteIDs(manual), trials, err, manual.Warnings)
	}

	world.FactoryLandShare = func(_ context.Context, id int64) (float64, bool) {
		return .8, id == receiver
	}
	req.DevelopFully = true
	for _, fail := range []bool{false, true} {
		trials, reject = 0, fail
		got, err := Plan(t.Context(), req, world, validate, nil)
		if err != nil || !got.Verified || got.Development == nil || !got.Development.Completed || !slices.Equal(got.AchievedTargets, req.Quant.Targets) || trials == 0 {
			t.Fatalf("有空地和足够矿量的原交付星应进入实摆，失败=%t，星球 %v，实摆 %d，回执 %+v，错误 %v", fail, worksiteIDs(got), trials, got.Development, err)
		}
		if fail {
			if !slices.Equal(worksiteIDs(got), worksiteIDs(ordinary)) || !slices.Equal(got.Routes, ordinary.Routes) || got.Development.UnresolvedTrials == 0 {
				t.Fatalf("实摆失败不能丢失原工包，星球 %v，回执 %+v", worksiteIDs(got), got.Development)
			}
			continue
		}
		if !slices.Equal(worksiteIDs(got), []int64{receiver}) || !usesExpansionKimberlite(got) || got.CenterPlanetID != center || len(got.Routes) != 0 ||
			!slices.ContainsFunc(got.Actuals[receiver].Ports, func(p Port) bool {
				return p.ItemID == expansionDiamondID && p.Kind == "delivery" && p.RatePerMinute == req.Quant.Targets[0].RatePerMinute
			}) {
			t.Fatalf("重新核验后应保持固定交付、在原交付星建厂、撤掉旧厂星，星球 %v，回执 %+v", worksiteIDs(got), got.Development)
		}
	}
}
