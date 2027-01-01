package industryworkspace

import (
	"context"
	"math"
	"testing"
	"time"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

// TestBlockedTraceUsesFinalMaterialGraph 核对硅矿不足、改用石料制硅后仍缺矿的订单。
// 使用：复现工作台从试算轮询到最终报告的图更新；边界：受阻订单仍须标作未核验。
func TestBlockedTraceUsesFinalMaterialGraph(t *testing.T) {
	now := time.Unix(100, 0)
	task := NewTask(1, industryplan.Request{})
	task.SetState("running", now)
	silicon := industryplan.Resource{ItemID: 1003, Kind: "solid", Source: "saved", Count: 1}
	world := industryplan.World{
		Planets: []industryplan.Planet{{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []industryplan.Resource{silicon}}},
		ResolveResources: func(context.Context, int64) ([]industryplan.Resource, bool, error) {
			return []industryplan.Resource{silicon}, true, nil
		},
	}
	req := industryplan.Request{Quant: quant.Request{Targets: []quant.Target{{ItemID: 1105, RatePerMinute: 600}}}}
	plan, err := industryplan.Plan(t.Context(), req, world, nil, func(p industryplan.Progress) { task.Observe(p, now) })
	if err != nil || plan.Status != "infeasible" || len(plan.ResourceGaps) != 1 || plan.ResourceGaps[0].ItemID != 1005 {
		t.Fatalf("石料制硅的最终缺口不符：%+v，%v", plan.ResourceGaps, err)
	}
	trial := task.TraceSince(0, now)
	if trial.Graph == nil || trial.Graph.FlowGraph == plan.Plan.FlowGraph {
		t.Fatal("首轮试算应使用直接采硅的物料图")
	}
	task.SetState("ready", now)
	task.FinishTrace(plan)
	final := task.TraceSince(trial.LastSequence, now)
	if final.Graph == nil || final.Graph.FlowGraph != plan.Plan.FlowGraph || final.Graph.Selected {
		t.Fatal("最终增量没有带回与石料缺口一致的未核验物料图")
	}
}

func TestPlanningTraceIncrementalAndBounded(t *testing.T) {
	now := time.Unix(0, 0)
	task := Task{ID: 42}
	task.SetState("running", now)
	plan := quant.Result{FlowGraph: &quant.FlowGraph{}}
	task.Observe(industryplan.Progress{Phase: "quant", Trace: &industryplan.ProgressTrace{Kind: "quant-ready", Quant: &plan}}, now)
	task.Observe(industryplan.Progress{Phase: "blueprint", PlanetID: 7, WorkDone: 1, WorkTotal: 10}, now)
	first := task.TraceSince(0, now)
	if first.Task.ID != 42 || len(first.Events) != 2 || first.Graph == nil || first.Graph.Selected {
		t.Fatalf("bad first snapshot: %+v", first)
	}
	task.SetState("paused", now.Add(time.Second))
	task.SetState("running", now.Add(time.Minute))
	delta := task.TraceSince(first.LastSequence, now.Add(time.Minute))
	if len(delta.Events) != 2 || delta.Graph != nil || delta.Events[1].ElapsedMS != 1000 {
		t.Fatalf("bad paused/resumed delta: %+v", delta)
	}
	for i := 0; i < traceCapacity; i++ {
		task.Observe(industryplan.Progress{Phase: "resources", Completed: i + 1, Total: traceCapacity}, now.Add(time.Minute))
	}
	task.SetState("ready", now.Add(time.Minute))
	task.FinishTrace(industryplan.Result{Verified: true, Plan: plan})
	latest := task.TraceSince(first.LastSequence, now.Add(time.Minute))
	if !latest.Truncated || len(latest.Events) != traceCapacity || latest.Events[len(latest.Events)-1].Kind != "ready" || latest.Graph == nil || !latest.Graph.Selected {
		t.Fatalf("bad final or overflow snapshot: %d events, last %d", len(latest.Events), latest.LastSequence)
	}
	if next := task.TraceSince(latest.LastSequence, now); len(next.Events) != 0 || next.Graph != nil {
		t.Fatalf("current cursor should not retransmit events or graph: %+v", next)
	}
	if recovered := task.TraceSince(math.MaxInt64, now); !recovered.Truncated || len(recovered.Events) != traceCapacity {
		t.Fatalf("invalid cursor should start a recent window: %d events", len(recovered.Events))
	}
}

// TestResourceDevelopmentTrace 保留扩采星球与副产物降档原因，纯决策事件不覆盖当前施工阶段。
func TestResourceDevelopmentTrace(t *testing.T) {
	now := time.Unix(0, 0)
	task := Task{ID: 1}
	task.Observe(industryplan.Progress{Phase: "develop-resources", PlanetID: 101}, now)
	task.Observe(industryplan.Progress{Trace: &industryplan.ProgressTrace{Kind: "byproduct-scale-down", Reason: "仓储不足"}}, now)
	trace := task.TraceSince(0, now)
	if len(trace.Events) != 2 || trace.Events[0].PlanetID != 101 || trace.Events[0].Kind != "develop-resources" ||
		trace.Events[1].Reason != "仓储不足" || trace.Task.Progress.Phase != "develop-resources" {
		t.Fatalf("未保留施工阶段与原因：%+v", trace)
	}
}

// TestPlanningTraceKeepsFactoryTrialEndpoints 确认改派试排跨桥保留两个定位端与实际制造规格。
func TestPlanningTraceKeepsFactoryTrialEndpoints(t *testing.T) {
	now := time.Unix(100, 0)
	task := Task{ID: 42}
	task.SetState("running", now)
	start := task.TraceSince(0, now)
	task.Observe(industryplan.Progress{Phase: "repair", PlanetID: 1502,
		Trace: &industryplan.ProgressTrace{Kind: "factory-move-trial", ToPlanetID: 5706, ItemID: 1143, MachineCount: 32}}, now)
	delta := task.TraceSince(start.LastSequence, now)
	if len(delta.Events) != 1 {
		t.Fatalf("试排只应增加一条决策回执：%+v", delta.Events)
	}
	got := delta.Events[0]
	if got.Kind != "factory-move-trial" || got.PlanetID != 1502 || got.ToPlanetID != 5706 ||
		got.ItemID != 1143 || got.MachineCount != 32 {
		t.Fatalf("改派试排跨桥规格不符：%+v", got)
	}
}

func TestProcessTraceDoesNotResetPlanningPhase(t *testing.T) {
	now := time.Unix(100, 0)
	task := Task{ID: 42}
	task.SetState("running", now)
	task.Observe(industryplan.Progress{Phase: "blueprint", Completed: 2, Total: 5, WorkDone: 40, WorkTotal: 80}, now)
	before := task.TraceSince(0, now)
	task.Observe(industryplan.Progress{Trace: &industryplan.ProgressTrace{Kind: "process-fallback", Reason: "organic-joint-stalled"}}, now)
	delta := task.TraceSince(before.LastSequence, now)
	if delta.Task.Progress.Phase != "blueprint" || delta.Task.Progress.Completed != 2 ||
		delta.Task.Estimate == nil || *delta.Task.Estimate != *before.Task.Estimate || len(delta.Events) != 1 ||
		delta.Events[0].Reason != "organic-joint-stalled" {
		t.Fatalf("工艺回执不应改变当前任务计时或完成数：%+v", delta)
	}
}

// TestPlanningTraceConsolidationKeepsAcceptedGraph 核对试排不能换图，工地回执超出事件窗口后仍可恢复。
func TestPlanningTraceConsolidationKeepsAcceptedGraph(t *testing.T) {
	now := time.Unix(100, 0)
	task := Task{ID: 42}
	task.SetState("running", now)
	baseline := quant.Result{FlowGraph: &quant.FlowGraph{}}
	rejected := quant.Result{FlowGraph: &quant.FlowGraph{}}
	accepted := quant.Result{FlowGraph: &quant.FlowGraph{}}

	task.Observe(industryplan.Progress{Phase: "consolidate", Completed: 4, Total: 4,
		Trace: &industryplan.ProgressTrace{Kind: "consolidate-start", Quant: &baseline}}, now)
	task.Observe(industryplan.Progress{Phase: "consolidate", PlanetID: 32, Completed: 4, Total: 4,
		Trace: &industryplan.ProgressTrace{Kind: "consolidate-trial", Quant: &rejected}}, now)
	task.Observe(industryplan.Progress{Phase: "quant", Trace: &industryplan.ProgressTrace{Kind: "quant-ready", Quant: &rejected}}, now)
	trial := task.TraceSince(0, now)
	if trial.Graph == nil || !trial.Graph.Selected || trial.Graph.FlowGraph != baseline.FlowGraph ||
		trial.DevelopmentProgress == nil || trial.DevelopmentProgress.Kind != "consolidate-trial" ||
		trial.DevelopmentProgress.Completed != 4 || trial.DevelopmentProgress.PlanetID != 32 {
		t.Fatalf("试排不应替换已核验工地数和物料图：%+v", trial)
	}
	task.Observe(industryplan.Progress{Phase: "consolidate", PlanetID: 32, Completed: 3, Total: 4,
		Trace: &industryplan.ProgressTrace{Kind: "consolidate-accepted", Quant: &accepted}}, now)
	for range traceCapacity {
		task.Observe(industryplan.Progress{Phase: "blueprint", Trace: &industryplan.ProgressTrace{Kind: "site-checked"}}, now)
	}
	got := task.TraceSince(0, now)
	if !got.Truncated || got.Graph == nil || got.Graph.FlowGraph != accepted.FlowGraph ||
		got.DevelopmentProgress == nil || got.DevelopmentProgress.Kind != "consolidate-accepted" ||
		got.DevelopmentProgress.Completed != 3 || got.DevelopmentProgress.Total != 4 {
		t.Fatalf("已验工地应能跨事件窗口恢复：%+v", got)
	}
	if fresh := (new(Task)).TraceSince(0, now); fresh.DevelopmentProgress != nil {
		t.Fatalf("新任务不能继承工地进度：%+v", fresh)
	}
}
