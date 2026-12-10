package industryplan

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"DysonSphereBox/helper/quant"
)

// TestParallelRepairDispatchesMeasuredLongSitesFirst 保留刚失败工地的首验和串行次序，并复用上次实摆工时安排并行工位。
func TestParallelRepairDispatchesMeasuredLongSitesFirst(t *testing.T) {
	for _, tc := range []struct {
		workers int
		want    []int64
	}{{1, []int64{4, 1, 2, 3}}, {3, []int64{4, 3, 2, 1}}} {
		stats := map[int64]siteCheckStats{2: {lastSuccess: time.Second}, 3: {lastSuccess: time.Minute}}
		ctx := context.WithValue(t.Context(), siteCheckStatsKey{}, stats)
		result := Result{Planets: []PlanetPlan{{PlanetID: 1}, {PlanetID: 2}, {PlanetID: 3}, {PlanetID: 4}}}
		var dispatched []int64
		_, err := verifyCandidate(ctx, &result, Result{}, assignment{verifyFirst: 4}, World{LayoutWorkers: tc.workers},
			func(context.Context, PlanetPlan) (PlanetActual, error) { return PlanetActual{}, nil }, func(p Progress) {
				if p.Trace != nil && p.Trace.Kind == "site-start" {
					dispatched = append(dispatched, p.PlanetID)
				}
			})
		if err != nil || !reflect.DeepEqual(dispatched, tc.want) || len(result.Actuals) != len(tc.want) {
			t.Fatalf("%d 工位派发 %v，期望 %v，实摆回执 %d，错误 %v", tc.workers, dispatched, tc.want, len(result.Actuals), err)
		}
	}
}

// TestParallelRepairUsesOriginalFailureForRetune 用同一批失败复现耗时派工原先抢占同档补电的问题；边界：真实施工回执由受控校验提供。
func TestParallelRepairUsesOriginalFailureForRetune(t *testing.T) {
	const power, storage, first int64 = 101, 102, 103
	const oil = 1114
	stats := map[int64]siteCheckStats{power: {lastSuccess: time.Second}, storage: {lastSuccess: time.Minute}}
	ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), siteCheckStatsKey{}, stats), 2*time.Second)
	defer cancel()
	book := Result{
		Plan: quant.Result{ByproductTargets: []quant.Target{{ItemID: 1608, RatePerMinute: 100}}},
		Planets: []PlanetPlan{
			{PlanetID: power, Power: &PowerPlan{Count: 1, FacilityID: 2210, PowerMW: 72, RequiredMW: 70}},
			{PlanetID: storage, StationCount: 60, Ports: []Port{{ItemID: oil, Kind: "storage", StorageItems: 600000, RatePerMinute: 10000}}},
			{PlanetID: first},
		},
	}
	powerErr := &PowerLoadError{RequiredMW: 90, Err: errors.New("原星可增配机组")}
	storageErr := &StorageSiteError{ItemID: oil, MissingStations: 10, Err: errors.New("固定仓缺 10 塔")}
	failures := map[int64]error{power: powerErr, storage: storageErr}
	allStarted := make(chan struct{})
	var entered atomic.Int32
	var dispatched []int64
	policy := assignment{verifyFirst: first}
	id, err := verifyCandidate(ctx, &book, Result{}, policy, World{LayoutWorkers: 3}, func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
		if entered.Add(1) == 3 {
			close(allStarted)
		}
		select {
		case <-ctx.Done():
			return PlanetActual{}, ctx.Err()
		case <-allStarted:
			return PlanetActual{}, failures[site.PlanetID]
		}
	}, func(p Progress) {
		if p.Trace != nil && p.Trace.Kind == "site-start" {
			dispatched = append(dispatched, p.PlanetID)
		}
	})
	trial := byproductTrial{plan: book.Plan}
	if !reflect.DeepEqual(dispatched, []int64{first, storage, power}) || id != power || !errors.Is(err, powerErr) ||
		trial.shouldRetune(ctx, Request{StoragePlanetID: storage}, book, id, err) {
		t.Fatalf("慢仓仍应提前发工，但不能抢先缩加工：派工 %v，工地 %d，%v", dispatched, id, err)
	}
	if next, ok := repairAssignment(policy, book, id, err, nil, nil); !ok || next.powerMultipliers[power] <= 1 {
		t.Fatal("派工调整不应阻断原星补电")
	}
}

// TestParallelRepairCompletesMissingPriorityPrefix 核对几何早停后只补查原优先级空缺；边界：已完成的证据不重验，未查的尾项不进入反馈。
func TestParallelRepairCompletesMissingPriorityPrefix(t *testing.T) {
	const first, missing, geometry, tail int64 = 1, 2, 3, 4
	geometryErr := &SiteGeometryError{Err: errors.New("原版终检碰撞")}
	powerErr := &PowerLoadError{RequiredMW: 90, Err: errors.New("实摆欠电")}
	storageErr := &StorageSiteError{ItemID: 1114, MissingStations: 10, Err: errors.New("原优先级仓位阻断")}
	for _, tc := range []struct {
		name       string
		missingErr error
		want       int64
		wantErr    error
	}{
		{"几何仍优先于独立欠电", powerErr, geometry, geometryErr},
		{"先补到的原序仓位阻断优先", storageErr, missing, storageErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			stats := map[int64]siteCheckStats{geometry: {lastSuccess: time.Minute}}
			ctx = context.WithValue(context.WithValue(ctx, batchSourceSurveyKey{}, true), siteCheckStatsKey{}, stats)
			book := Result{Planets: []PlanetPlan{{PlanetID: first}, {PlanetID: missing}, {PlanetID: geometry}, {PlanetID: tail}}}
			firstStarted := make(chan struct{})
			var calls [tail + 1]atomic.Int32
			check := func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
				if calls[site.PlanetID].Add(1) != 1 {
					return PlanetActual{}, errors.New("已有准确结果的工地被重复派工")
				}
				switch site.PlanetID {
				case first:
					close(firstStarted)
					<-ctx.Done() // 几何早停后回传已完整核验的成功结果。
					return PlanetActual{}, nil
				case geometry:
					<-firstStarted
					return PlanetActual{}, geometryErr
				case missing:
					return PlanetActual{}, tc.missingErr
				default:
					return PlanetActual{}, errors.New("不应派发原序中阻断项之后的未查星")
				}
			}
			id, err := verifyCandidate(ctx, &book, Result{}, assignment{verifyFirst: first}, World{LayoutWorkers: 2}, check, func(Progress) {})
			var early *earlySiteFeedback
			if id != tc.want || !errors.Is(err, tc.wantErr) || errors.As(err, &early) != (tc.want == geometry) || ctx.Err() != nil {
				t.Fatalf("原优先级补查后反馈不符：工地 %d，错误 %v，任务 %v", id, err, ctx.Err())
			}
			if _, ok := book.Actuals[first]; !ok || len(book.Actuals) != 1 {
				t.Fatal("只有原轮实摆成功的星应留下通过回执")
			}
			if tc.want == geometry {
				var batch *siteFeedbackBatch
				if !errors.As(err, &batch) || len(batch.others) != 1 || batch.others[0].planetID != missing || !errors.Is(batch.others[0].err, powerErr) {
					t.Fatal("原版几何优先时仍应保留补查的独立欠电回执")
				}
			}
			if calls[first].Load() != 1 || calls[missing].Load() != 1 || calls[geometry].Load() != 1 || calls[tail].Load() != 0 {
				t.Fatal("只应补验缺失前项，不能重做准确回执或施工尾项")
			}
		})
	}
}

func TestCKSingleSiteDoesNotMultiplyValidation(t *testing.T) {
	failure := errors.New("独立施工验收错误")
	var originalInputs []PlanetPlan
	for _, limit := range []int{0, 6} {
		result := Result{Planets: []PlanetPlan{{PlanetID: 1}}}
		var inputs []PlanetPlan
		id, err := verifyCandidate(t.Context(), &result, Result{}, assignment{},
			World{LayoutWorkers: 4, LayoutVerificationWorkers: limit},
			func(_ context.Context, input PlanetPlan) (PlanetActual, error) {
				inputs = append(inputs, input)
				return PlanetActual{}, failure
			}, func(Progress) {})
		if id != 1 || !errors.Is(err, failure) || len(inputs) != 1 || !inputs[0].SinglePlanet || len(result.Actuals) != 0 {
			t.Fatalf("单工地上限 %d 的验收回执不同，工地=%d，输入=%v，错误=%v", limit, id, inputs, err)
		}
		if originalInputs == nil {
			originalInputs = inputs
		} else if !reflect.DeepEqual(originalInputs, inputs) {
			t.Fatal("增加外层工位改变了单星实际施工合同")
		}
	}
}

func TestCKWiderDispatchRetainsEarlyBranchAndCancellation(t *testing.T) {
	// 五个工地符合原四工位的提前反馈。六只用于实际派工，不能让该批误入普通整批。
	result := Result{Plan: quant.Result{MachineCount: 2048}}
	for i := int64(1); i <= 5; i++ {
		result.Planets = append(result.Planets, PlanetPlan{PlanetID: i})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	started := make(chan struct{})
	var count atomic.Int32
	failure := errors.New("首个工地真实失败")
	validate := func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
		if count.Add(1) == 5 {
			close(started)
		}
		if site.PlanetID == 1 {
			select {
			case <-started:
				return PlanetActual{}, failure
			case <-ctx.Done():
			}
		} else {
			<-ctx.Done()
		}
		return PlanetActual{}, ctx.Err()
	}
	id, err := verifyCandidate(ctx, &result, Result{}, assignment{}, World{LayoutWorkers: 4, LayoutVerificationWorkers: 6}, validate, func(Progress) {})
	var early *earlySiteFeedback
	if id != 1 || !errors.Is(err, failure) || !errors.As(err, &early) || len(result.Actuals) != 0 || ctx.Err() != nil {
		t.Fatalf("旧提前停止、错误或取消范围改变：工地 %d，启动 %d，错误 %v，父上下文 %v", id, count.Load(), err, ctx.Err())
	}
}
