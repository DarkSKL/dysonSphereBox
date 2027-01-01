package industryplan

// 职责：核对充分开发分工的凭证能到达采集和施工入口，且普通备选分工隔离。
// 使用：规划回归；边界：使用不透明句柄，不依赖工作区实体。

import (
	"context"
	"errors"
	"testing"
)

// TestRetainedLayoutYieldsToFactorySearch 核对固定工区能原地修矿，须迁厂时仍由普通分工完成。
func TestRetainedLayoutYieldsToFactorySearch(t *testing.T) {
	kept := assignment{center: 101, retainedWorksites: true}
	free := assignment{center: 101}
	book := Result{Planets: []PlanetPlan{spillTestSite(101, "甲", "乙"), spillTestSite(102, "丙")}}
	stars := map[int64]Planet{101: {ID: 101}, 102: {ID: 102}}
	if kept.searchFingerprint(book) == free.searchFingerprint(book) {
		t.Fatal("固定工区候选遮掉了普通施工分工")
	}
	failed := &FactoryPlacementError{FirstUnplaced: 1, Err: errors.New("工区未放下")}
	if _, ok := repairAssignment(kept, book, 101, failed, stars, []int64{101, 102}); ok {
		t.Fatal("固定工区重复迁厂")
	}
	repaired, ok := repairAssignment(free, book, 101, failed, stars, []int64{101, 102})
	if !ok || repaired.moves["甲"] != 101 || repaired.moves["乙"] != 102 {
		t.Fatal("普通分工没有保留可施工前缀并迁移失败工序")
	}
	mine := &SourcePlacementError{ItemID: 1006, AvailableRatePerMinute: 90, Err: errors.New("矿口受限")}
	if repaired, ok = repairAssignment(kept, book, 101, mine, stars, []int64{101, 102}); !ok || repaired.sourceLimits[resourceSite{101, 1006}] != 90 {
		t.Fatal("已验工地未采用原地修矿反馈")
	}
}

// TestExpansionMiningArtifactScope 确认前档矿区证据不会泄漏到同合同的普通后备。
func TestExpansionMiningArtifactScope(t *testing.T) {
	artifact := new(int)
	sites := []PlanetPlan{{PlanetID: 101, Mines: []Mine{{ItemID: 1006, FacilityID: 2301, RatePerMinute: 60}}}, {PlanetID: 102}}
	previous := Result{Planets: sites, Actuals: map[int64]PlanetActual{101: {Artifact: artifact, ConnectedMining: map[int]float64{1006: 200}}}}
	policy := expansionAssignment(previous, previous.Plan)
	plain := policy
	plain.miningWitnesses = nil
	if policy.searchFingerprint(previous) == plain.searchFingerprint(previous) {
		t.Fatal("凭证候选和原搜索候选的重试身份相同")
	}
	for _, trial := range []struct {
		policy   assignment
		expected any
	}{{policy, artifact}, {plain, nil}} {
		before, layouts := 0, 0
		world := World{CheckSourceSites: func(ctx context.Context, site PlanetPlan) error {
			before++
			if actual := ExpansionMiningArtifact(ctx, site.PlanetID); actual != trial.expected {
				t.Fatal("预检未收到该分工的矿区证据")
			}
			return nil
		}}
		validate := func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
			layouts++
			expected := trial.expected
			if site.PlanetID == 102 {
				expected = nil
			}
			if actual := ExpansionMiningArtifact(ctx, site.PlanetID); actual != expected {
				t.Fatal("施工未收到该星的矿区证据")
			}
			return PlanetActual{}, nil
		}
		current := Result{Planets: sites}
		_, err := verifyCandidate(t.Context(), &current, Result{}, trial.policy, world, validate, func(Progress) {})
		if err != nil || before != 1 || layouts != 2 {
			t.Fatalf("应走真实逐星预检及施工：%d %d %v", before, layouts, err)
		}
	}
}
