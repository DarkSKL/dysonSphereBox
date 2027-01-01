package industryplan

// 文件职责：核对已确认矿源下的优先加工报价与原低档回退。使用：完整 Plan 回归。
// 边界：单星可控勘察和施工回执验证候选顺序及交付，不代替原版实体落位。

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestByproductPriorityQuoteRetainsLowerLayout 核对优先报价必须经过施工，退件后重新验证原低档。
func TestByproductPriorityQuoteRetainsLowerLayout(t *testing.T) {
	const water, stone, coal, crude = 1000, 1005, 1006, 1007
	const plastic, sulfur, hydrogen, planet = 1115, 1116, 1120, 101
	req := Request{
		Quant:                    quant.Request{Targets: []quant.Target{{ItemID: hydrogen, RatePerMinute: 30}}},
		CenterPlanetID:           planet,
		StoragePlanetID:          planet,
		AllowByproductSupplement: true,
		ByproductProductIDs:      []int{sulfur, plastic},
	}
	world := World{
		Planets: []Planet{{ID: planet, StarID: 1, Buildable: true}},
		ResolveResources: func(context.Context, int64) ([]Resource, bool, error) {
			return []Resource{
				{ItemID: crude, Kind: "oil", CapacityPerMinute: 120, UnitRatePerMinute: 60},
				{ItemID: water, Kind: "liquid", CapacityPerMinute: 120, UnitRatePerMinute: 60},
				{ItemID: stone, Kind: "solid", CapacityPerMinute: 40, UnitRatePerMinute: 40},
				{ItemID: coal, Kind: "solid", CapacityPerMinute: 8, UnitRatePerMinute: 8},
			}, true, nil
		},
	}
	// 硫酸满产需要 80 石矿/分。第一次减半后，余油能生产塑料，但 7.5 塑料/分超过 8 煤/分的供给。
	// 再下探时，保持低档塑料 .9375 的同时可恢复 20 硫酸，实际落位是否通过由 validator 决定。
	type delivery struct{ sulfur, plastic, hydrogen float64 }
	preferred := delivery{sulfur: 20, plastic: 0.9375, hydrogen: 30}
	lower := delivery{sulfur: 2.5, plastic: 0.9375, hydrogen: 30}
	for _, tc := range []struct {
		name   string
		reject bool
		want   delivery
	}{
		{name: "优先报价通过", want: preferred},
		{name: "优先报价退件后重新实摆原低档", reject: true, want: lower},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tried []delivery
			var notes []string
			result, err := Plan(t.Context(), req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
				var rates delivery
				for _, port := range site.Ports {
					if port.Kind != "delivery" {
						continue
					}
					switch port.ItemID {
					case sulfur:
						rates.sulfur += port.RatePerMinute
					case plastic:
						rates.plastic += port.RatePerMinute
					case hydrogen:
						rates.hydrogen += port.RatePerMinute
					}
				}
				tried = append(tried, rates)
				if tc.reject && rates == preferred {
					return PlanetActual{}, errors.New("优先报价的硫酸工区未通过落位")
				}
				return PlanetActual{Ports: site.Ports, Artifact: rates}, nil
			}, func(p Progress) {
				if p.Trace != nil && p.Trace.Kind == "byproduct-scale-down" {
					notes = append(notes, p.Trace.Reason)
				}
			})
			if err != nil || !result.Verified || !slices.Equal(result.AchievedTargets, req.Quant.Targets) {
				t.Fatalf("主单未按原目标通过核验：状态 %s，交付 %v，错误 %v，说明 %v", result.Status, result.AchievedTargets, err, result.Warnings)
			}
			if len(notes) < 2 || !strings.Contains(notes[0], "已确认的石矿供应") || !strings.Contains(notes[1], "已确认的煤矿供应") {
				t.Fatalf("前两档应依次由已确认的石矿、煤矿短缺退回，得到 %v", notes)
			}
			at := slices.Index(tried, preferred)
			if at < 0 || tc.reject && !slices.Contains(tried[at+1:], lower) || !tc.reject && slices.Contains(tried, lower) {
				t.Fatalf("优先报价及原低档未按要求进入施工，得到 %+v", tried)
			}
			wantProducts := []quant.Target{{ItemID: sulfur, RatePerMinute: tc.want.sulfur}, {ItemID: plastic, RatePerMinute: tc.want.plastic}}
			if actual := result.Actuals[planet].Artifact; actual != tc.want || !slices.Equal(result.ByproductProducts, wantProducts) {
				t.Fatalf("公布的加工与原单实摆不符：实摆 %+v，已公布 %v，预期 %+v", actual, result.ByproductProducts, tc.want)
			}
		})
	}
}
