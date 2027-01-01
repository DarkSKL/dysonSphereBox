package industryplan

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestImprovedLayoutChecksSupportBeforeFactories 模拟二次换位中两颗配套星各自缺电，补电后全队续查。
func TestImprovedLayoutChecksSupportBeforeFactories(t *testing.T) {
	var jobs []siteLayoutCheck
	for i := 1; i <= 6; i++ {
		site := PlanetPlan{PlanetID: int64(i)}
		if i%2 == 0 {
			site.Plan.Productions = []quant.Production{{MachineCount: 32}}
		}
		jobs = append(jobs, siteLayoutCheck{input: site})
	}
	var factories atomic.Int32
	bad := &PowerLoadError{RequiredMW: 216.8, Err: errors.New("配套星欠电")}
	run := func(healthy bool) []siteLayoutCheck {
		complete := 0
		validate := func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
			if site.PlanetID%2 == 0 {
				factories.Add(1)
			} else if !healthy && site.PlanetID <= 3 {
				return PlanetActual{}, bad
			}
			return PlanetActual{}, nil
		}
		return checkImprovedLayout(t.Context(), jobs, 2, validate, Progress{}, func(p Progress) {
			if p.Completed < complete {
				t.Errorf("完成计数倒退 %d 到 %d", complete, p.Completed)
			}
			complete = p.Completed
		})
	}
	output := run(false)
	id, err := layoutBatchFailure(output)
	var parallel *siteFeedbackBatch
	if id != 1 || !errors.As(err, &parallel) || len(parallel.others) != 1 || parallel.others[0].planetID != 3 || factories.Load() != 0 {
		t.Fatalf("应先归还两星电力反馈：%d %v，已开工厂 %d", id, err, factories.Load())
	}
	if output = run(true); len(output) != len(jobs) || factories.Load() != 3 {
		t.Fatalf("供电修正后应运行每座工厂：%d %d", len(output), factories.Load())
	}
}
