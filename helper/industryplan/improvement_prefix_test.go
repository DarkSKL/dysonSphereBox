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
