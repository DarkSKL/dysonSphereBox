package industryplan

import (
	"context"
	"errors"
	"testing"
)

// TestLayoutValidatorCancellationFailsContract 核对验证器的独立取消会阻止发布缺少实物回执的方案。
func TestLayoutValidatorCancellationFailsContract(t *testing.T) {
	for _, tc := range []struct {
		name    string
		workers int
		sites   []PlanetPlan
	}{
		{"single", 1, []PlanetPlan{{PlanetID: 101}}},
		{"batch", 2, []PlanetPlan{{PlanetID: 102}, {PlanetID: 101}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			item := Result{Planets: tc.sites}
			id, err := verifyCandidate(ctx, &item, Result{}, assignment{}, World{LayoutWorkers: tc.workers},
				func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
					if site.PlanetID == 101 {
						return PlanetActual{}, context.Canceled
					}
					return PlanetActual{Artifact: site.PlanetID}, nil
				}, func(Progress) {})
			if ctx.Err() != nil || id != 101 || !errors.Is(err, context.Canceled) {
				t.Fatalf("父任务仍有效时必须传播工地自身的取消：星球 %d，错误 %v，父任务 %v", id, err, ctx.Err())
			}
			if _, ok := item.Actuals[101]; ok {
				t.Fatal("取消的工地不能得到成功回执")
			}
		})
	}
}
