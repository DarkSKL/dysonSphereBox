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
