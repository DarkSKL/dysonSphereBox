package industryplan

// 文件职责：验证同批制造失败保留每星的成功前缀和原分工。使用：高负荷分工修复回归。边界：使用少量工序隔离迁移逻辑。

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// TestGeometryBatchPreservesMeasuredPower 职责：核对几何终检退件不会被较早欠电盖住。
// 使用：高负荷初次并行核验回归；边界：前面已收到的欠电保留，取消中产生的错误不参与修复。
func TestGeometryBatchPreservesMeasuredPower(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, stopOnFinalGeometry{}, true)
	jobs := []siteLayoutCheck{{input: PlanetPlan{PlanetID: 101}}, {input: PlanetPlan{PlanetID: 102}},
		{input: PlanetPlan{PlanetID: 103}}, {input: PlanetPlan{PlanetID: 104}}, {input: PlanetPlan{PlanetID: 105}}}
	laterStarted := make(chan struct{})
	hard := &SiteGeometryError{Err: errors.New("带距超过原版限制")}
	measured := &PowerLoadError{RequiredMW: 120, Err: errors.New("实装欠电")}
	check := func(work context.Context, input PlanetPlan) (PlanetActual, error) {
		switch input.PlanetID {
		case 102:
			return PlanetActual{}, measured
		case 103:
			select {
			case <-laterStarted:
				return PlanetActual{}, hard
			case <-work.Done():
				return PlanetActual{}, work.Err()
			}
		case 104:
			close(laterStarted)
		case 105:
			t.Error("几何确定失败后不应再派新工位")
		}
		<-work.Done()
		return PlanetActual{}, &SourcePlacementError{ItemID: 1006, Err: work.Err()}
	}
	checked := checkLayoutBatch(ctx, jobs, 3, check, Progress{}, func(Progress) {})
	first, err := layoutBatchFailure(checked)
	var batch *siteFeedbackBatch
	if ctx.Err() != nil || len(checked) != 2 || first != 103 || !errors.Is(err, hard) ||
		!errors.As(err, &batch) || len(batch.others) != 1 || batch.others[0].planetID != 102 || batch.others[0].err != measured {
		t.Fatalf("硬错误、真实欠电或取消边界失效：checked=%v，first=%d，err=%v", checked, first, err)
	}
	powered, failed := spillTestSite(102, "保留"), spillTestSite(103, "迁移")
	powered.Power = &PowerPlan{RequiredMW: 100, PowerMW: 100}
	book := Result{Planets: []PlanetPlan{powered, failed}}
	planets := map[int64]Planet{102: {ID: 102, Buildable: true}, 103: {ID: 103, Buildable: true}, 104: {ID: 104, Buildable: true}}
	ids := []int64{102, 103, 104}
	single, ok := repairAssignment(assignment{}, book, first, err, planets, ids)
	host := single.moves["迁移"]
	if !ok || host == 0 || host == 103 {
		t.Fatalf("应先尝试迁移失败工地的工序：%+v", single)
	}
	combined, ok := repairAssignment(single, book, batch.others[0].planetID, batch.others[0].err, planets, ids)
	if !ok || combined.moves["迁移"] != host || combined.powerMultipliers[102] != 1.2 || len(single.powerMultipliers) != 0 {
		t.Fatalf("同批补电应保留变更和单项后备：%+v", combined)
	}
}

// TestExpansionCollectsSitePowerInOneBatch 验证从已验工地开始增产时，一轮回执包含每个独立欠电点。
func TestExpansionCollectsSitePowerInOneBatch(t *testing.T) {
	ctx := context.WithValue(context.Background(), batchSourceSurveyKey{}, true)
	book := Result{}
	book.Plan.MachineCount = 4096
	for _, id := range []int64{301, 2501, 4703, 5103} {
		book.Planets = append(book.Planets, PlanetPlan{PlanetID: id})
	}
	validate := func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		return PlanetActual{}, &PowerLoadError{RequiredMW: float64(site.PlanetID), Err: errors.New("工地欠电")}
	}
	first, err := verifyCandidate(ctx, &book, Result{}, assignment{retainedWorksites: true}, World{LayoutWorkers: 2}, validate, func(Progress) {})
	var batch *siteFeedbackBatch
	if first != 301 || !errors.As(err, &batch) || len(batch.others) != len(book.Planets)-1 {
		t.Fatalf("扩产遗漏欠电工地，首星 %d，反馈 %v", first, err)
	}
	for i, failure := range batch.others {
		var load *PowerLoadError
		if failure.planetID != book.Planets[i+1].PlanetID || !errors.As(failure.err, &load) || load.RequiredMW != float64(failure.planetID) {
			t.Fatalf("工地欠电回执与合同不符：%+v", failure)
		}
	}
}

// TestSerialPowerRepairCollectsMeasuredLoads 核对只有大单补电中的单工位继续查独立实耗，遇到空间退件即停。
func TestSerialPowerRepairCollectsMeasuredLoads(t *testing.T) {
	space := 90.
	measured := &PowerLoadError{RequiredMW: 120, MeasuredLayout: true, Err: errors.New("实装欠电")}
	unplaced := &PowerLoadError{RequiredMW: 120, AvailableMW: &space, Err: errors.New("机组没有落点")}
	for _, tc := range []struct {
		name   string
		policy assignment
		want   []int64
		first  int64
	}{
		{"初次欠电立即回报", assignment{}, []int64{1}, 1},
		{"同档补电收齐独立实耗", assignment{powerMultipliers: map[int64]float64{1: 1.05}}, []int64{1, 2, 3, 4}, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(t.Context(), batchSourceSurveyKey{}, true)
			book := Result{}
			for _, id := range []int64{1, 2, 3, 4, 5} {
				book.Planets = append(book.Planets, PlanetPlan{PlanetID: id})
			}
			var checked []int64
			first, err := verifyCandidate(ctx, &book, Result{}, tc.policy, World{LayoutWorkers: 1}, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
				checked = append(checked, site.PlanetID)
				switch site.PlanetID {
				case 1, 3:
					return PlanetActual{}, measured
				case 4:
					return PlanetActual{}, unplaced
				}
				return PlanetActual{}, nil
			}, func(Progress) {})
			if first != tc.first || !slices.Equal(checked, tc.want) {
				t.Fatalf("首退星 %d，错误 %v，实查星球 %v", first, err, checked)
			}
			if first == 1 {
				if !errors.Is(err, measured) || len(book.Actuals) != 0 {
					t.Fatalf("首次欠电回执不符：%v，已通过 %v", err, book.Actuals)
				}
				return
			}
			var batch *siteFeedbackBatch
			if !errors.Is(err, unplaced) || !errors.As(err, &batch) || len(batch.others) != 2 ||
				batch.others[0] != (siteFailure{1, measured}) || batch.others[1] != (siteFailure{3, measured}) {
				t.Fatalf("独立欠电未按实测星号归并：%v", err)
			}
			if _, ok := book.Actuals[2]; !ok || len(book.Actuals) != 1 {
				t.Fatalf("实装欠电或没有落点不能登记为施工通过：%v", book.Actuals)
			}
		})
	}
}

// TestMoveFailedFactoryTails 同时回收两颗结束试排的星，另一颗缺电的星不被当作制造容量不足。
func TestMoveFailedFactoryTails(t *testing.T) {
	one := spillTestSite(101, "a", "b", "c")
	two := spillTestSite(102, "d", "e")
	three := spillTestSite(103)
	four := spillTestSite(104)
	book := Result{Planets: []PlanetPlan{one, two, three, four}}
	issue := &FactoryPlacementError{FirstUnplaced: 1, Err: errors.New("第2块未放下")}
	jobs := []siteLayoutCheck{{input: one, err: issue}, {input: two, err: issue}, {input: three, err: &PowerLoadError{RequiredMW: 50, Err: errors.New("补电")}}}
	failure := collectFactoryTails(issue, jobs)
	var batch *siteFeedbackBatch
	if !errors.As(failure, &batch) || len(batch.factoryCuts) != 2 || batch.factoryCuts[101] != 1 || batch.factoryCuts[102] != 1 {
		t.Fatalf("无法对回原工序的反馈 %v", failure)
	}
	world := map[int64]Planet{}
	ids := []int64{101, 102, 103, 104}
	for _, id := range ids {
		world[id] = Planet{ID: id, StarID: 1, Buildable: true, DrySurface: true}
	}
	original := assignment{moves: map[string]int64{"a": 101, "d": 102}}
	next, ok := repairFactoryWorksites(original, book, batch, world, ids)
	if !ok || next.moves["a"] != 101 || next.moves["d"] != 102 || !next.fullFactories[101] || !next.fullFactories[102] {
		t.Fatal("已放下的工序没有留在原星", next)
	}
	for _, block := range []string{"b", "c", "e"} {
		if target := next.moves[block]; target != 103 && target != 104 {
			t.Fatalf("后缀 %s 回到失败星 %d", block, target)
		}
	}
	if len(original.moves) != 2 || original.fullFactories != nil || book.Planets[2].Plan.MachineCount != 0 || book.Planets[3].Plan.MachineCount != 0 {
		t.Fatal("已确认的单星后备或原账本被写入")
	}
	if _, ok := repairFactoryWorksites(original, book, batch, world, ids[:2]); ok {
		t.Fatal("承接星均无空间不应发布这组迁移")
	}
}

// TestMixedFactoryPowerFeedback 核对两种回执的先后顺序和原分工的保留，实测欠电不能把已迁走的后缀移回原星。
func TestMixedFactoryPowerFeedback(t *testing.T) {
	factory := spillTestSite(101, "a", "b")
	powered := spillTestSite(102, "c")
	powered.Power = &PowerPlan{RequiredMW: 100, PowerMW: 100}
	host := spillTestSite(103)
	book := Result{Planets: []PlanetPlan{factory, powered, host}}
	space := &FactoryPlacementError{FirstUnplaced: 1, Err: errors.New("后缀放不下")}
	power := &PowerLoadError{RequiredMW: 120, MeasuredLayout: true, Err: errors.New("供电不足")}
	spatial, electric := siteLayoutCheck{input: factory, err: space}, siteLayoutCheck{input: powered, err: power}
	world := map[int64]Planet{}
	ids := []int64{101, 102, 103}
	for _, id := range ids {
		world[id] = Planet{ID: id, Buildable: true, StarID: 1, DrySurface: true}
	}
	for _, jobs := range [][]siteLayoutCheck{{spatial, electric}, {electric, spatial}} {
		_, first := layoutBatchFailure(jobs)
		var batch *siteFeedbackBatch
		if !errors.As(collectFactoryTails(first, jobs), &batch) || len(batch.factoryCuts) != 1 || batch.factoryPower[102] != 120 {
			t.Fatal("未收齐同批迁厂与补电回执")
		}
		original := assignment{moves: map[string]int64{"a": 101, "b": 101, "c": 102}}
		next, ok := repairFactoryWorksites(original, book, batch, world, ids)
		if !ok || next.powerMultipliers[102] != 1.2 || next.moves["a"] != 101 || next.moves["b"] == 101 || next.moves["c"] != 102 ||
			len(original.powerMultipliers) != 0 || original.moves["b"] != 101 {
			t.Fatalf("混合回执丢失，其中分工 %v，供电 %v", next.moves, next.powerMultipliers)
		}
	}
}
