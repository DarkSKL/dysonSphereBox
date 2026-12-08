package industryplan

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"DysonSphereBox/helper/quant"
)

func TestImprovedPrefixCancelsDominatedFactoryAndKeepsEarlierError(t *testing.T) {
	var jobs []siteLayoutCheck
	for i := int64(1); i <= 7; i++ {
		site := PlanetPlan{PlanetID: i}
		if i >= 4 {
			site.Plan.Productions = []quant.Production{{MachineCount: 32}}
		}
		jobs = append(jobs, siteLayoutCheck{input: site})
	}
	first := errors.New("ordered first geometry failure")
	second := errors.New("lower-priority completes first")
	startedThird := make(chan struct{})
	canceledThird := make(chan struct{})
	fourth := atomic.Bool{}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	validate := func(work context.Context, input PlanetPlan) (PlanetActual, error) {
		switch input.PlanetID {
		case 4:
			select {
			case <-canceledThird:
				return PlanetActual{}, first
			case <-work.Done():
				return PlanetActual{}, work.Err()
			}
		case 5:
			select {
			case <-startedThird:
				return PlanetActual{}, second
			case <-work.Done():
				return PlanetActual{}, work.Err()
			}
		case 6:
			close(startedThird)
			<-work.Done()
			close(canceledThird)
			return PlanetActual{}, work.Err()
		case 7:
			fourth.Store(true)
		}
		return PlanetActual{}, nil
	}
	result := checkImprovedLayout(ctx, jobs, 3, validate, Progress{}, func(Progress) {})
	id, err := layoutBatchFailure(result)
	if id != 4 || !errors.Is(err, first) || fourth.Load() || len(result) != 5 {
		t.Fatalf("original first error and early cancellation required. id=%d err=%v startedFourth=%t kept=%d", id, err, fourth.Load(), len(result))
	}
}

func TestImprovedPrefixKeepsAllReceiptsForFeasibleImprovement(t *testing.T) {
	var jobs []siteLayoutCheck
	for i := int64(1); i <= 6; i++ {
		site := PlanetPlan{PlanetID: i}
		if i >= 4 {
			site.Plan.Productions = []quant.Production{{MachineCount: 32}}
		}
		jobs = append(jobs, siteLayoutCheck{input: site})
	}
	result := checkImprovedLayout(t.Context(), jobs, 3, func(_ context.Context, input PlanetPlan) (PlanetActual, error) {
		return PlanetActual{Artifact: input.PlanetID}, nil
	}, Progress{}, func(Progress) {})
	if len(result) != len(jobs) {
		t.Fatal("a possibly acceptable candidate needs every receipt")
	}
	for i, job := range result {
		if job.err != nil || job.actual.Artifact != jobs[i].input.PlanetID {
			t.Fatalf("invalid receipt %+v", job)
		}
	}
}

// TestExpansionFactoryGateRechecksBeforeSpeculation 对照相同首个工区失败的并发起跑数，随后证明较窄倍率可重验全部工区。
func TestExpansionFactoryGateRechecksBeforeSpeculation(t *testing.T) {
	makeJobs := func() []siteLayoutCheck {
		var jobs []siteLayoutCheck
		for i := int64(1); i <= 7; i++ {
			site := PlanetPlan{PlanetID: i}
			if i >= 4 {
				site.Plan.Productions = []quant.Production{{MachineCount: 32}}
			}
			jobs = append(jobs, siteLayoutCheck{input: site})
		}
		return jobs
	}
	geometry := errors.New("同一工区按新合同仍无空地")
	for _, c := range []struct {
		previous int64
		fail     bool
		started  int32
	}{{0, true, 3}, {4, true, 1}, {4, false, 4}} {
		order := expansionFactoryOrder{previous: c.previous}
		active := context.WithValue(t.Context(), expansionFactoryOrderKey{}, &order)
		ctx, cancel := context.WithTimeout(active, time.Second)
		var started atomic.Int32
		barrier := make(chan struct{})
		validate := func(work context.Context, site PlanetPlan) (PlanetActual, error) {
			if site.PlanetID < 4 {
				return PlanetActual{Artifact: site.PlanetID}, nil
			}
			if started.Add(1) == 3 {
				close(barrier)
			}
			if !c.fail {
				return PlanetActual{Artifact: site.PlanetID}, nil
			}
			if site.PlanetID == 4 {
				if c.previous == 0 {
					select {
					case <-barrier:
					case <-work.Done():
						return PlanetActual{}, work.Err()
					}
				}
				return PlanetActual{}, geometry
			}
			<-work.Done()
			return PlanetActual{}, work.Err()
		}
		result := checkImprovedLayout(ctx, makeJobs(), 3, validate, Progress{}, func(Progress) {})
		cancel()
		planetID, err := layoutBatchFailure(result)
		if started.Load() != c.started {
			t.Fatalf("先前失败星球 %d、失败 %t：开始 %d 工地，应为 %d", c.previous, c.fail, started.Load(), c.started)
		}
		if c.fail && (planetID != 4 || !errors.Is(err, geometry) || order.failed != 4) {
			t.Fatalf("必须用新合同重验证首个工区并返回相同反馈，得到 %d、%v、%+v", planetID, err, order)
		}
		if !c.fail && (err != nil || len(result) != 7 || order.failed != 0) {
			t.Fatalf("较窄倍率能完成时保留全部真实回执：%+v，%v", result, err)
		}
	}
}
