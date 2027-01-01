package planet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

func TestSolidMiningUpperFallback(t *testing.T) {
	d := saveanalysis.PlanetResourceDetail{
		SHA256:     "snapshot",
		Planet:     saveanalysis.PlanetResourceSummary{PlanetID: 101},
		VeinSource: "saved",
		Veins: []saveanalysis.PlanetVein{
			{ID: 1, VeinType: 6, ItemID: 1006, Amount: 200, Position: galaxy.Vector{X: 200}},
			{ID: 2, VeinType: 6, ItemID: 1006, Amount: 200, Position: galaxy.Vector{Y: 200}, MinerEntityIDs: []int64{1}},
			{ID: 3, VeinType: 6, ItemID: 1006, Amount: 200, Position: galaxy.Vector{Z: 150}},
		},
	}
	m := industryplan.MiningSettings{FacilityID: 2316, FacilityMultiplier: 1, SpeedMultiplier: 1.5}
	o := ProductionOptions{Setting: build.Setting{BeltLv: 1}}
	for _, wait := range []time.Duration{0, time.Nanosecond} {
		u, err := SolidMiningUpper(t.Context(), d, o, 1006, m, wait)
		if err != nil || u != (MiningUpper{RatePerMinute: 90, Known: true}) {
			t.Fatalf("未完整求证应回退到90地质宽界: %+v %v", u, err)
		}
	}
	o.Foundation = "planet"
	if u, err := SolidMiningUpper(t.Context(), d, o, 1006, m, time.Second); err != nil || u.Known {
		t.Fatalf("允许铺地时不可应用该证书: %+v %v", u, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := SolidMiningUpper(ctx, d, o, 1006, m, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("应保持取消错误: %v", err)
	}
}

func TestSolidMiningUpperGraph(t *testing.T) {
	// 三个间距足够且不共矿的当选点通过一个较弱候选关联在同组件。
	// 其余点分别测试共矿和机体不可兼容，所有合法路径最多可取得六点。
	poses := []miningUpperPose{
		{point: [3]float64{0, 0, 0}, veins: []int{1, 2}, limit: 2},
		{point: [3]float64{5, 0, 0}, veins: []int{3, 4}, limit: 2},
		{point: [3]float64{10, 0, 0}, veins: []int{5, 6}, limit: 2},
		{point: [3]float64{5, 0, 0}, veins: []int{1, 3, 5}, limit: 1},
		{point: [3]float64{.5, 0, 0}, veins: []int{2, 7}, limit: 2},
	}
	if got := miningUpperGraph(t.Context(), poses, 1); got != 6 {
		t.Fatalf("独立着色后的最大带额 = %d，想要6", got)
	}
}

func TestSolidMiningUpperRealDomain(t *testing.T) {
	path, pathFreeze := os.Getenv("DSBOX_BOUND_SAVE"), os.Getenv("DSBOX_BOUND_FREEZE")
	if path == "" || pathFreeze == "" {
		t.Skip("需提供同档真实冻结域")
	}
	s, err := saveanalysis.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	var freeze struct {
		Snapshot        string
		FixedPlanets    []struct{ ID int64 }
		ConnectedMining map[string]map[string]float64
	}
	raw, err := os.ReadFile(pathFreeze)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &freeze); err != nil {
		t.Fatal(err)
	}
	tech := s.PlanningTechnology()
	if len(freeze.FixedPlanets) == 0 || tech == nil || freeze.Snapshot != s.PlanetResourceCatalog().SHA256 {
		t.Fatal("冻结域与真实档不一致")
	}
	m := industryplan.MiningSettings{FacilityID: 2316, FacilityMultiplier: 1, SpeedMultiplier: tech.MiningSpeed}
	o := ProductionOptions{Foundation: "none", Setting: build.Setting{BeltLv: 1}}
	var total float64
	towers := 0
	ids := map[int64]bool{}
	for _, f := range freeze.FixedPlanets {
		if ids[f.ID] {
			t.Fatalf("重复星球 %d", f.ID)
		}
		ids[f.ID] = true
		d, err := s.PlanningPlanetDetail(t.Context(), f.ID)
		if err != nil {
			t.Fatal(err)
		}
		upper, err := SolidMiningUpper(t.Context(), d, o, 1006, m, 10*time.Second)
		connected := freeze.ConnectedMining[fmt.Sprint(f.ID)]["1006"]
		if err != nil || !upper.Known || upper.RatePerMinute+1e-6 < connected {
			t.Fatalf("星%d 实接 %.6f 超界，下证和上证不能同时成立: %+v %v", f.ID, connected, upper, err)
		}
		t.Logf("planet=%d upper=%.0f tower=%t witness=%.3f", f.ID, upper.RatePerMinute, upper.TowerBound, connected)
		total += upper.RatePerMinute
		if upper.TowerBound {
			towers++
		}
	}
	t.Logf("snapshot=%s sites=%d tower=%d coal=%.0f", freeze.Snapshot, len(ids), towers, total)
	if raw := os.Getenv("DSBOX_BOUND_EXPECTED"); raw != "" {
		want, err := strconv.ParseFloat(raw, 64)
		if err != nil || total != want {
			t.Fatalf("真档合计 %.0f 未还原独立证书 %s: %v", total, raw, err)
		}
	}
}
