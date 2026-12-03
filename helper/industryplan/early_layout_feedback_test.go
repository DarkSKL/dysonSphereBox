package industryplan

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// TestEarlyContractFeedback 用三个受控工位核对真失败、已完成实物和已取消后序的区分。
func TestEarlyContractFeedback(t *testing.T) {
	start := make(chan struct{})
	accepted := make(chan struct{})
	var finished atomic.Int32
	reason := &PowerLoadError{RequiredMW: 120, Err: errors.New("需补电")}
	jobs := []siteLayoutCheck{{input: PlanetPlan{PlanetID: 1}}, {input: PlanetPlan{PlanetID: 2}}, {input: PlanetPlan{PlanetID: 3}}, {input: PlanetPlan{PlanetID: 4}}}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	validator := func(c context.Context, p PlanetPlan) (PlanetActual, error) {
		defer finished.Add(1)
		switch p.PlanetID {
		case 1:
			<-start
			return PlanetActual{Artifact: 1}, nil
		case 2:
			<-accepted
			return PlanetActual{}, reason
		case 3:
			close(start)
			<-c.Done()
			return PlanetActual{}, errors.New("已取消的工位")
		default:
			<-c.Done()
			return PlanetActual{}, context.Canceled
		}
	}
	done := false
	records, early := checkEarlyLayoutBatch(ctx, jobs, 3, validator, Progress{}, func(p Progress) {
		if p.Completed == 1 && !done {
			done = true
			close(accepted)
		}
	})
	id, err := layoutBatchFailure(records)
	if !early || ctx.Err() != nil || len(records) != 2 || id != 2 || !errors.Is(err, reason) || records[0].actual.Artifact != 1 || finished.Load() < 3 {
		t.Fatalf("错误提前回执 %+v, %v, %d, %v", records, early, id, err)
	}
	records, early = checkEarlyLayoutBatch(ctx, jobs, 3, func(ctx context.Context, p PlanetPlan) (PlanetActual, error) {
		return PlanetActual{Artifact: p.PlanetID}, nil
	}, Progress{}, func(Progress) {})
	if early || len(records) != 4 {
		t.Fatalf("全成功工地没有收齐：%d", len(records))
	}
	a := assignment{}
	b := a
	b.completeFeedback = true
	if a.searchFingerprint(Result{}) == b.searchFingerprint(Result{}) {
		t.Fatal("完整后备被快查去重")
	}
}

// TestEarlyReceiptBindsToNamedPlanet 核对取消前序后，后序星的实物不会被指派给数组开头的其他星。
func TestEarlyReceiptBindsToNamedPlanet(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	sites := []PlanetPlan{{PlanetID: 1}, {PlanetID: 2}, {PlanetID: 3}, {PlanetID: 4}}
	r := Result{Planets: sites}
	r.Plan.MachineCount = 2500
	second := make(chan struct{})
	var once atomic.Bool
	bad := &PowerLoadError{RequiredMW: 120, Err: errors.New("欠电")}
	v := func(ctx context.Context, p PlanetPlan) (PlanetActual, error) {
		switch p.PlanetID {
		case 1, 4:
			<-ctx.Done()
			return PlanetActual{}, ctx.Err()
		case 2:
			return PlanetActual{Artifact: 2}, nil
		case 3:
			<-second
			return PlanetActual{}, bad
		}
		panic("未知工地")
	}
	id, err := verifyCandidate(ctx, &r, Result{}, assignment{}, World{LayoutWorkers: 3}, v, func(p Progress) {
		if p.Completed == 1 && once.CompareAndSwap(false, true) {
			close(second)
		}
	})
	if id != 3 || !errors.Is(err, bad) || r.Actuals[2].Artifact != 2 || len(r.Actuals) != 1 {
		t.Fatalf("跨星回执绑定错误：%d, %v, %+v", id, err, r.Actuals)
	}
}
