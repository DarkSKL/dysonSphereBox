package build_test

// 文件职责：复测大型真实量化配置的容量阶段，并验证伪造设备能力不能进入生产准备。
// 使用：go test ./helper/blueprint/build -run TestLargeInputCapacity -count=1 -v。
// 边界：在布局阶段开始时取消；耗时覆盖工作流产物交接与运输档位探针，不评价寻路或塔场装箱。

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	core "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/workflow"
	"DysonSphereBox/helper/quant"
)

// TestLargeInputCapacity 职责：用同一份多工序账测试普通和超密度容量入口；使用：计时回归；边界：必须观察真实容量和下游布局阶段事件。
func TestLargeInputCapacity(t *testing.T) {
	plan, err := quant.Solve(context.Background(), quant.Request{
		Dataset: "Vanilla",
		Targets: []quant.Target{
			{ItemID: 1201, RatePerMinute: 12000},
			{ItemID: 1301, RatePerMinute: 12000},
			{ItemID: 1402, RatePerMinute: 2400},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.MachineCount < 512 {
		t.Fatalf("大型配置只有 %d 台设备", plan.MachineCount)
	}
	t.Logf("设备 %d 台，产线 %d 条", plan.MachineCount, len(plan.Productions))
	for _, mode := range []int{1, 3, 4} {
		for _, density := range []string{"standard", "dense"} {
			t.Run(fmt.Sprintf("mode%d/%s", mode, density), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				var start, nextPhase, layout time.Time
				var phase string
				ctx = build.WithProgress(ctx, func(progress build.Progress) {
					if progress.Kind != build.ProgressKindPhase {
						return
					}
					if progress.Stage == "capacity" && start.IsZero() {
						start = time.Now()
					}
					if !start.IsZero() && nextPhase.IsZero() && progress.Stage != "capacity" {
						phase, nextPhase = progress.Stage, time.Now()
					}
					switch progress.Stage {
					case "capacity", "transport-options":
					default:
						if !start.IsZero() {
							layout = time.Now()
							t.Logf("首个布局阶段 %s", progress.Stage)
							cancel()
						}
					}
				})
				ctx = build.WithWorkflowTracking(ctx, func(event workflow.ExecutionEvent) error {
					if event.Status == "completed" {
						switch event.Tool {
						case "input.production-rates@1", "input.validate-production@1", "input.minimum-transport@1", "input.validate-transport@1", "transport.enumerate@1", "input.validate-transport-candidate@1":
							t.Logf("%s %.3fms", event.Tool, event.DurationMs)
						}
					}
					return nil
				})
				surface := build.SurfaceLayout{Mode: "autoTropic", GridSegment: 200, ExpandAdjacent: true}
				if density == "dense" {
					surface.Mode, surface.LatitudeZone = "explicitTropic", "equator"
				}
				_, err := build.Generate(ctx, build.Request{Plan: plan, Mode: mode, Density: density, SurfaceLayout: &surface})
				if start.IsZero() || layout.IsZero() {
					t.Fatalf("没有观察到容量和布局阶段：%v", err)
				}
				t.Logf("容量文案持续 %v，下一阶段 %s；至布局开始 %v", nextPhase.Sub(start), phase, layout.Sub(start))
				if layout.Sub(start) >= 10*time.Second {
					t.Fatal("容量至布局开始超过 10 秒")
				}
			})
		}
	}
	t.Run("forged_capacity", func(t *testing.T) {
		plan.Productions[0].Capacity.GrossInputs[0].RatePerMinute *= 0.5
		ctx := context.Background()
		req, err := core.NormalizeInputRequest(ctx, core.Request{Plan: plan, Mode: 1})
		if err != nil {
			t.Fatal(err)
		}
		data, err := core.LoadInputDatasetFacts(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		source, err := core.ValidateInputPlanSource(ctx, req, data)
		if err != nil {
			t.Fatal(err)
		}
		_, err = core.NormalizeInputProductions(ctx, req, data, source)
		var failure *blueprint.Error
		if !errors.As(err, &failure) || failure.Code != "GEN_E_PLAN_STALE" {
			t.Fatalf("伪造的毛流应在生产归一时拒绝，得到 %v", err)
		}
	})
}
