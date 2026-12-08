package industryplan

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestByproductDeliveryAndStorage 核对交付、加工和仓储使用同一份物料余额。
func TestByproductDeliveryAndStorage(t *testing.T) {
	const oil, hydrogen, fuelRod = 1114, 1120, 1801
	off := false
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{10000}},
	}}
	for _, tc := range []struct {
		name       string
		products   []int
		supplement bool
		rejectRod  bool
		wantRods   float64
	}{
		{name: "关闭"},
		{name: "只有氢余料", products: []int{fuelRod}},
		{name: "补齐钛块", products: []int{fuelRod}, supplement: true, wantRods: 6},
		{name: "加工工地不可建仍交付原单", products: []int{fuelRod}, supplement: true, rejectRod: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := Request{Quant: quant.Request{Targets: []quant.Target{{ItemID: oil, RatePerMinute: 60}}},
				EnableMining: &off, TargetPlanetIDs: []int64{102}, ByproductProductIDs: tc.products, AllowByproductSupplement: tc.supplement}
			result, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
				if tc.rejectRod && slices.ContainsFunc(site.Plan.Productions, func(p quant.Production) bool { return p.MainItemID == fuelRod }) {
					return PlanetActual{}, errors.New("测试工地容不下燃料棒生产线")
				}
				return PlanetActual{Ports: site.Ports}, nil
			}, nil)
			if err != nil || !result.Verified {
				t.Fatalf("主订单未通过核验：%s %v %v", result.Status, result.Warnings, err)
			}
			var oilDelivered, rodsDelivered, storedHydrogen float64
			for _, site := range result.Planets {
				for _, port := range site.Ports {
					switch {
					case port.Kind == "delivery" && port.ItemID == oil && site.PlanetID == 102:
						oilDelivered += port.RatePerMinute
					case port.Kind == "delivery" && port.ItemID == fuelRod && site.PlanetID == result.CenterPlanetID:
						rodsDelivered += port.RatePerMinute
					case port.Kind == "storage" && port.ItemID == hydrogen:
						storedHydrogen += port.RatePerMinute
					}
				}
			}
			if oilDelivered != 60 || rodsDelivered != tc.wantRods || storedHydrogen != 30-5*tc.wantRods {
				t.Fatalf("精炼油交付 %g，燃料棒交付 %g，余氢入库 %g", oilDelivered, rodsDelivered, storedHydrogen)
			}
			var report []quant.Target
			if tc.wantRods > 0 {
				report = []quant.Target{{ItemID: fuelRod, RatePerMinute: tc.wantRods}}
			}
			if !slices.Equal(result.ByproductProducts, report) || !slices.Equal(result.AchievedTargets, req.Quant.Targets) {
				t.Fatalf("加工交付 %+v，主订单交付 %+v", result.ByproductProducts, result.AchievedTargets)
			}
		})
	}
}
