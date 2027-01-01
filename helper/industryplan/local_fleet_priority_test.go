package industryplan

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

// TestFleetRepairBatchChecksOtherSitesOnlyAfterTheFleetSite 复核一次本地机位修复先核目标工地，同时保留其他实际施工失败。
func TestFleetRepairBatchChecksOtherSitesOnlyAfterTheFleetSite(t *testing.T) {
	fleet := &LocalFleetError{ItemID: 1001, Required: 123, Capacity: 100, Err: errors.New("测试塔位超限")}
	power := &PowerLoadError{RequiredMW: 81, Err: errors.New("测试供电不足")}
	for _, tc := range []struct {
		name  string
		first error
		want  int
		early bool
	}{{"机位仍不足", fleet, 1, true}, {"已修复", nil, 4, false}, {"发现另一类独立缺口", power, 4, false}} {
		t.Run(tc.name, func(t *testing.T) {
			jobs := make([]siteLayoutCheck, 4)
			for i := range jobs {
				jobs[i].input.PlanetID = int64(i + 5101)
			}
			var firstDone atomic.Bool
			var checked atomic.Int32
			validate := func(_ context.Context, p PlanetPlan) (PlanetActual, error) {
				checked.Add(1)
				if p.PlanetID == 5101 {
					firstDone.Store(true)
					return PlanetActual{}, tc.first
				}
				if !firstDone.Load() {
					t.Error("其它工地在复核上一轮失败的工地之前已开始")
				}
				if p.PlanetID == 5103 {
					return PlanetActual{}, power
				}
				return PlanetActual{}, nil
			}
			batch, early := checkFleetRepairBatch(t.Context(), jobs, 3, validate, Progress{Total: len(jobs)}, func(Progress) {})
			if len(batch) != tc.want || int(checked.Load()) != tc.want || early != tc.early {
				t.Fatalf("完成 %d 个、校验 %d 次、提前反馈=%t", len(batch), checked.Load(), early)
			}
			id, err := layoutBatchFailure(batch)
			if tc.first == nil {
				if id != 5103 || !errors.Is(err, power) {
					t.Fatalf("未返还其余工地失败：%d %v", id, err)
				}
			} else if id != 5101 || !errors.Is(err, tc.first) {
				t.Fatalf("漏了先验工地反馈：%d %v", id, err)
			}
		})
	}
}
