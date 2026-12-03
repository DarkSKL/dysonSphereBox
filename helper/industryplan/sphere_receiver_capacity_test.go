package industryplan

import (
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
	"context"
	"errors"
	"math"
	"testing"
)

// TestSphereReceiverCapacityRedistributesOnSameDeclaration 验证已实放接收器的上限、剩余需求再分配及同球扣账。
func TestSphereReceiverCapacityRedistributesOnSameDeclaration(t *testing.T) {
	off := false
	supply := DysonSupply{StarID: 1, PlanetIDs: []int64{101, 102, 104}, AvailableMW: 300000, Efficiency: .8, Uptime: 1}
	origins := map[int64]*location{}
	for _, id := range []int64{101, 102, 104, 205, 206} {
		origins[id] = &location{planet: Planet{ID: id, StarID: 1, Buildable: true}, plan: PlanetPlan{PlanetID: id}, balance: map[int]float64{}}
	}
	req := Request{Dyson: DysonSettings{Mode: "sphere", Lenses: true, Supplies: []DysonSupply{supply}}, EnableLogistics: &off}
	c := candidate{ctx: context.Background(), req: req, ids: []int64{101, 102, 104, 205, 206}, world: origins, sourceLimits: map[resourceSite]float64{{104, criticalPhotonID}: 432}}
	origins[205].balance[criticalPhotonID] = -1200
	origins[206].balance[criticalPhotonID] = -900
	c.allocatePhotons(false)
	if c.failure != "" {
		t.Fatal(c.failure)
	}
	if last := origins[104].plan.Photons; last == nil || last.Count != 36 {
		t.Fatalf("未限制 104 的实测设备数：%+v", last)
	}
	for _, id := range []int64{205, 206} {
		if math.Abs(origins[id].balance[criticalPhotonID]) > 1e-6 || origins[id].plan.Photons != nil {
			t.Fatalf("接收或物料错配到 %d", id)
		}
	}
	var used, received float64
	for _, id := range supply.PlanetIDs {
		p := origins[id].plan.Photons
		used += p.SpherePowerMW
		received += p.RatePerMinute
		if p.LensRatePerMinute != float64(p.Count) {
			t.Fatalf("透镜合同不符：%+v", p)
		}
	}
	if received != 2100 || used != c.sphereUsed[1] || used > 300000 {
		t.Fatalf("共享预算或净流不符：%.3f, %.3f", used, received)
	}
	c.req.Dyson.Supplies[0].AvailableMW = used
	catalog, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.sourceFor(origins[101], EnergyChoice{FacilityID: 2208}, 15, catalog); err == nil {
		t.Fatal("射线发电不能占用光子已经用满的同球功率")
	}
	origins[205].balance[criticalPhotonID] = -1200
	c.allocatePhotons(false)
	if c.failure == "" || c.sphereUsed[1] != used {
		t.Fatal("不得超用同一颗球的声明功率")
	}
}

func TestPhotonFeedbackKeepsGeneratorIndependent(t *testing.T) {
	cause := errors.New("native receiver location")
	failure := &SourcePlacementError{ItemID: criticalPhotonID, AvailableRatePerMinute: 432,
		Err: &PowerSiteError{FacilityID: 2208, Placed: 36, Err: cause}}
	policy, ok := repairAssignment(assignment{}, Result{}, 104, failure, nil, nil)
	if !ok || policy.sourceLimits[resourceSite{104, criticalPhotonID}] != 432 || !errors.Is(failure, cause) {
		t.Fatalf("光子回执或原错误丢失：%v", failure)
	}
	if _, ok := repairPowerSite(Request{}, assignment{}, Result{}, 104, failure); ok {
		t.Fatal("光子接收限制不能代替普通电源限制")
	}
}

func TestSphereSpreadPriorityKeepsScoreFallback(t *testing.T) {

	makeOne := func(score float64, peak int, spread bool) evaluated {
		return evaluated{result: Result{Status: "conditional", Score: score, Planets: []PlanetPlan{{Plan: quant.Result{MachineCount: peak}}}}, policy: assignment{estimateLocalPower: spread}}
	}
	e := []evaluated{makeOne(14, 4097, false), makeOne(15, 3950, false), makeOne(20, 1385, true), makeOne(21, 1387, true)}
	prioritizeSphereSpread(Request{Preference: "energy", Dyson: DysonSettings{Mode: "sphere"}}, e)
	if e[0].result.Score != 20 || e[1].result.Score != 14 || e[2].result.Score != 15 || e[3].result.Score != 21 {
		t.Fatal("优先试摆丢掉正常能源排序的后备")
	}
}
