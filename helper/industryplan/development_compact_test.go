package industryplan

import (
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestCompactDevelopmentActualFeedbackIsCandidateLocal(t *testing.T) {
	prior := assignment{sourceLimits: map[resourceSite]float64{{11, 1006}: 400}}
	first := &SourcePlacementError{ItemID: 1006, AvailableRatePerMinute: 330}
	second := &SourcePlacementError{ItemID: 1011, AvailableRatePerMinute: 0}
	err := &siteFeedbackBatch{first: first, others: []siteFailure{{planetID: 22, err: second}}}
	next, changed := compactWorksiteRepair(prior, Result{}, 11, err, nil, nil, true)
	if zero, found := next.sourceLimits[resourceSite{22, 1011}]; !changed || !found || zero != 0 ||
		next.sourceLimits[resourceSite{11, 1006}] != 330 || len(prior.sourceLimits) != 1 ||
		prior.sourceLimits[resourceSite{11, 1006}] != 400 {
		t.Fatalf("试排限额未按真实批次单独更新：%+v／%+v", prior.sourceLimits, next.sourceLimits)
	}
	if _, changed := compactWorksiteRepair(next, Result{}, 11, err, nil, nil, true); changed {
		t.Fatal("同一实际退件不能无限复跑")
	}
	placement := &FactoryPlacementError{FirstUnplaced: 1, DeferredTemplates: true, Err: errors.New("快模板未摆下")}
	retry, changed := compactWorksiteRepair(next, Result{}, 11, placement, nil, nil, true)
	if !changed || retry.fullSearch[11] != retryQuickFactorySearch || len(next.fullSearch) != 0 {
		t.Fatalf("快模板未落位必须保留原模板后备：%+v", retry.fullSearch)
	}
}

func TestCompactDevelopmentPreservesFixedDeliveryAndExternalLimits(t *testing.T) {
	photonCap := 120.0
	req := Request{Quant: quant.Request{Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 100}}}}
	req.Dyson.Mode, req.Dyson.ExternalPhotonLimitPerMinute = "external", &photonCap
	prior := Result{Plan: quant.Result{ExternalInputItemIDs: []int{criticalPhotonID}}}
	next := Result{
		Plan: quant.Result{ExternalInputItemIDs: []int{criticalPhotonID}, RawInputs: []quant.ItemRate{{ItemID: criticalPhotonID, RatePerMinute: 120}}},
		Planets: []PlanetPlan{
			{PlanetID: 11, Ports: []Port{{ItemID: 6006, Kind: "delivery", RatePerMinute: 60}}},
			{PlanetID: 22, Ports: []Port{{ItemID: 6006, Kind: "delivery", RatePerMinute: 40}}},
		},
	}
	if !compactWorksiteTerms(req, prior, next) {
		t.Fatal("合法拆分交付或等值光子限额被拒绝")
	}
	next.Plan.RawInputs[0].RatePerMinute = 121
	if compactWorksiteTerms(req, prior, next) {
		t.Fatal("越过光子限额的换工艺被放行")
	}
	next.Plan.RawInputs[0].RatePerMinute = 120
	next.Plan.ExternalInputItemIDs = []int{criticalPhotonID, 1011}
	if compactWorksiteTerms(req, prior, next) {
		t.Fatal("不能通过增加稀有矿外供完成换工艺")
	}
	next.Plan.ExternalInputItemIDs = prior.Plan.ExternalInputItemIDs
	next.Planets[1].Ports[0].RatePerMinute = 39
	if compactWorksiteTerms(req, prior, next) {
		t.Fatal("少于原目标的换工艺方案不可接受")
	}
}

func TestDevelopmentCompactScopeCanRemoveManufacturingAndKeepLocks(t *testing.T) {
	book := Result{Verified: true, CenterPlanetID: 1, Planets: []PlanetPlan{
		{PlanetID: 1, Plan: quant.Result{MachineCount: 20}},
		{PlanetID: 2, Plan: quant.Result{MachineCount: 55}},
		{PlanetID: 3, Plan: quant.Result{MachineCount: 15}},
		{PlanetID: 4},
		{PlanetID: 5},
	}}
	world := World{Planets: []Planet{
		{ID: 1, Buildable: true}, {ID: 2, Buildable: true}, {ID: 3, Buildable: true}, {ID: 4, Buildable: true},
		{ID: 5, Buildable: true, Resources: []Resource{{ItemID: 1011, Kind: "solid", Count: 30, CapacityPerMinute: 400, UnitRatePerMinute: 30}}},
		{ID: 6, Buildable: true, Resources: []Resource{{ItemID: 1117, Kind: "solid", Count: 30000, CapacityPerMinute: 400000, UnitRatePerMinute: 30}}},
	}}
	req := Request{StoragePlanetID: 4}
	q := quant.Result{MachineCount: 75, RawInputs: []quant.ItemRate{{ItemID: 1011, RatePerMinute: 95}}}
	got, _ := developmentCompactScope(req, world, book, q)
	if !slices.Equal(got, []int64{3}) {
		t.Fatalf("只能退非必需的旧制造点，保留同域矿和指定仓：%v", got)
	}
	q.RawInputs = append(q.RawInputs, quant.ItemRate{ItemID: 1117, RatePerMinute: 95})
	if got, _ = developmentCompactScope(req, world, book, q); len(got) != 0 {
		t.Fatalf("不能借未获选星的资源补上报价：%v", got)
	}
	q.RawInputs = q.RawInputs[:1]
	q.MachineCount = 91
	if got, _ = developmentCompactScope(req, world, book, q); len(got) != 0 {
		t.Fatalf("旧机器容量不够不能作为报价通过：%v", got)
	}
}
