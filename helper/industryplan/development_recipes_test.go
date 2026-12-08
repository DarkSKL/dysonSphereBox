package industryplan

import (
	"context"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestDevelopmentRecipeOrganicKeepsFixedTargetsAndUserLocks(t *testing.T) {
	setup := func(t *testing.T) (Request, World, Result) {
		t.Helper()
		req, world, _ := expansionOrganicFixture()
		d, _ := quant.LoadVanillaDataset("Vanilla")
		req.Quant.Scheme.ItemRecipeChoices = map[string]int{
			d.ByID[expansionDiamondID].Name:  developmentRecipeIndex(d, d.ByID[expansionDiamondID].Name, kimberliteRecipeID),
			d.ByID[expansionGrapheneID].Name: 1,
		}
		base, err := quant.Solve(t.Context(), req.Quant.WithUnlockedRecipes(world.RecipeUnlocked))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range base.RawInputs {
			if !slices.Contains(base.ExternalInputItemIDs, r.ItemID) {
				world.Planets[0].Resources = append(world.Planets[0].Resources, Resource{ItemID: r.ItemID, Kind: "solid", CapacityPerMinute: r.RatePerMinute * 1.15, UnitRatePerMinute: 60})
			}
		}
		world.Planets = append(world.Planets, Planet{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{{ItemID: 1006, Kind: "solid", CapacityPerMinute: 1200, UnitRatePerMinute: 60}}})
		best := Result{Verified: true, CenterPlanetID: 101, Plan: base, Planets: []PlanetPlan{
			{PlanetID: 101, Plan: quant.Result{MachineCount: 10}},
			{PlanetID: 102, Mines: []Mine{{ItemID: 1006, Kind: "solid", RatePerMinute: 1200}}},
		}}
		return req, world, best
	}
	for _, tc := range []struct {
		name      string
		configure func(*Request, *World)
		want      bool
	}{
		{"天然晶体可就地采且原工艺锁保留", nil, true},
		{"玩家锁晶体", func(req *Request, _ *World) { req.Quant.Scheme.ItemRecipeChoices["有机晶体"] = 1 }, false},
		{"无解锁", func(_ *Request, w *World) {
			w.RecipeUnlocked = func(id int) bool { return id != organicCrystalRecipeID }
		}, false},
		{"晶体只在未选星", func(_ *Request, w *World) {
			p := &w.Planets[0]
			p.Resources = slices.DeleteFunc(p.Resources, func(r Resource) bool { return r.ItemID == organicCrystalID })
			w.Planets = append(w.Planets, Planet{ID: 103, Buildable: true, Resources: []Resource{{ItemID: organicCrystalID, Kind: "solid", Source: "saved", CapacityPerMinute: 10000, UnitRatePerMinute: 60}}})
		}, false},
		{"显式零光子", func(req *Request, _ *World) { v := 0.; req.Dyson.ExternalPhotonLimitPerMinute = &v }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, w, book := setup(t)
			if tc.configure != nil {
				tc.configure(&req, &w)
			}
			got, err := developmentRecipeCandidates(t.Context(), req, req, w, book)
			if err != nil || (len(got) == 1) != tc.want {
				t.Fatalf("候选=%d，期待可尝试 %t，%v", len(got), tc.want, err)
			}
			if len(got) > 0 {
				g := got[0]
				if !slices.Equal(g.Drops, []int64{102}) || !slices.Equal(g.Request.Quant.Targets, req.Quant.Targets) ||
					!slices.Equal(g.Base.Targets, req.Quant.Targets) || g.Process != "organic" || g.CoalSaved <= 0 ||
					len(req.Quant.Settings.DirectResourceItemIDs) != 0 || g.Request.Quant.Scheme.ItemRecipeChoices["金刚石"] != req.Quant.Scheme.ItemRecipeChoices["金刚石"] {
					t.Fatalf("不得改变原目标、原请求及锁定工艺：%+v", g)
				}
			}
		})
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	req, w, b := setup(t)
	if _, err := developmentRecipeCandidates(ctx, req, req, w, b); err != context.Canceled {
		t.Fatal("取消应原样传递", err)
	}
}
