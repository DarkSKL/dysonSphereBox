package industryworkspace

// 文件职责：验证布局重排与暂停对玩家看到的预计时间的影响；使用：任务状态回归。

import (
	"testing"
	"time"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

func TestSmallSingleRecipeTimeEstimate(t *testing.T) {
	start := time.Unix(100, 0)
	var task Task
	task.SetState("running", start)
	task.Observe(industryplan.Progress{Phase: "blueprint", WorkTotal: 23, SimpleLayout: true}, start)
	// 真实铁块 600/min、23 个工作单位在本机约三秒完成，初次范围应覆盖秒级短线。
	initial := task.Snapshot(start).Estimate
	if initial == nil || initial.MinSeconds > 3 || initial.MaxSeconds < 3 || initial.MaxSeconds >= 12 {
		t.Fatalf("短线首次估时不符：%+v", initial)
	}
	if later := task.Snapshot(start.Add(time.Minute)).Estimate; later.MinSeconds <= initial.MinSeconds {
		t.Fatalf("首轮长时间没有进展时估算应随实际耗时修正：%+v", later)
	}
}

func TestExpansionReadoutSurvivesTimelineOverflowAndTaskLifecycle(t *testing.T) {
	now := time.Unix(100, 0)
	req := industryplan.Request{DevelopFully: true, Quant: quant.Request{Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 10000}}}}
	task := NewTask(12, req)
	req.Quant.Targets[0].RatePerMinute = 20000 // 运行中的订单快照不读取后续输入。
	task.SetState("running", now)
	makeProgress := func(phase, kind string, factor float64) industryplan.Progress {
		return industryplan.Progress{Phase: phase, Trace: &industryplan.ProgressTrace{Kind: kind, ExpansionFactor: factor}}
	}
	task.Observe(makeProgress("", "expansion-verified", 1.46625), now)
	task.Observe(makeProgress("expand", "expand", 1.52625), now)
	for i := range traceCapacity + 1 {
		task.Observe(industryplan.Progress{Phase: "blueprint", Completed: i, Total: 200,
			Trace: &industryplan.ProgressTrace{Kind: "site-checked"}}, now)
	}
	task.Observe(makeProgress("", "process-verified", 1.52625), now)
	task.Observe(industryplan.Progress{Phase: "verified"}, now)
	snapshot := task.TraceSince(0, now)
	grade := snapshot.Task.Expansion
	if !snapshot.Truncated || grade == nil || grade.VerifiedFactor != 1.46625 ||
		grade.TrialFactor != 1.52625 || grade.Target == nil || grade.Target.RatePerMinute != 10000 ||
		grade.Target.ItemID != 6006 {
		t.Fatalf("工艺或逐星回执覆盖了整案读数：%+v", grade)
	}
	task.SetState("paused", now)
	if paused := task.Snapshot(now.Add(time.Minute)); paused.Expansion.TrialFactor != grade.TrialFactor {
		t.Fatal("暂停应保留此档")
	}
	task.SetState("running", now)
	task.Observe(makeProgress("", "expansion-trial-ended", 0), now)
	if ended := task.Snapshot(now); ended.Expansion.TrialFactor != 0 ||
		ended.Expansion.VerifiedFactor != grade.VerifiedFactor || grade.TrialFactor == 0 {
		t.Fatal("失败回退应只清试排档，且不应改写更早的快照")
	}
	task.Observe(makeProgress("expand", "expand", 1.48), now)
	task.Observe(makeProgress("", "expansion-verified", 1.48), now)
	task.Observe(makeProgress("expand", "expand", 1.5), now)
	task.SetState("cancelled", now)
	if ended := task.Snapshot(now); ended.Expansion.TrialFactor != 0 || ended.Expansion.VerifiedFactor != 1.48 {
		t.Fatal("取消不能还在试排，也不能伪增已验档")
	}
	if newOrder := NewTask(13, req).Snapshot(now); newOrder.Expansion != nil {
		t.Fatal("另一任务不能继承前一个任务的档位")
	}
	req.Quant.Targets = append(req.Quant.Targets, quant.Target{ItemID: 6001, RatePerMinute: 300})
	multi := NewTask(14, req)
	multi.Observe(makeProgress("", "expansion-verified", 1), now)
	if got := multi.Snapshot(now).Expansion; got == nil || got.Target != nil || got.VerifiedFactor != 1 {
		t.Fatalf("多个目标应仅给共同倍率：%+v", got)
	}
}

func TestPlanningTimeTracksActiveWork(t *testing.T) {
	start := time.Unix(100, 0)
	later := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	var task Task
	task.SetState("running", start)
	if got := task.Snapshot(start); got.Estimate != nil {
		t.Fatal("量化前还不知道建设规模")
	}
	task.Observe(industryplan.Progress{Phase: "quant", WorkTotal: 130}, start)
	initial := task.Snapshot(start)
	if initial.Estimate == nil || initial.Estimate.MinSeconds <= 0 || initial.Estimate.MaxSeconds <= initial.Estimate.MinSeconds {
		t.Fatalf("量化后应立即给出初估：%+v", initial.Estimate)
	}
	p := industryplan.Progress{Phase: "blueprint", WorkTotal: 130, WorkDone: 65}
	task.Observe(p, later(130))
	measured := task.Snapshot(later(130))
	if measured.Estimate == nil || measured.Estimate.MinSeconds <= 33 || measured.Estimate.MaxSeconds <= initial.Estimate.MaxSeconds {
		t.Fatalf("实际速度低于初估时应按本机进度上调剩余用时：%+v", measured.Estimate)
	}
	task.SetState("paused", later(130))
	paused := task.Snapshot(later(730))
	if paused.ElapsedSeconds != 130 || *paused.Estimate != *measured.Estimate {
		t.Fatalf("暂停期间计时或估时发生变化：%+v", paused)
	}
	task.SetState("running", later(730))
	task.Observe(p, later(750))
	repeated := task.Snapshot(later(750))
	if repeated.ElapsedSeconds != 150 || repeated.Estimate.MinSeconds < measured.Estimate.MinSeconds {
		t.Fatalf("重核相同前缀时重复计算了进展：%+v", repeated)
	}
	task.Observe(industryplan.Progress{Phase: "expand"}, later(750))
	task.Observe(industryplan.Progress{Phase: "quant", WorkTotal: 130}, later(751))
	expansion := task.Snapshot(later(751))
	if !expansion.Expanding || *expansion.Estimate != *initial.Estimate || expansion.ElapsedSeconds != 151 {
		t.Fatalf("扩产应重新估当前轮次，并保留总用时：%+v", expansion)
	}
	task.SetState("cancelling", later(751))
	task.SetState("cancelled", later(755))
	if got := task.Snapshot(later(760)); got.Estimate != nil || got.ElapsedSeconds != 151 {
		t.Fatalf("结束后仍显示剩余时间或继续计时：%+v", got)
	}
}

func TestPlanningTimeDoesNotCountDownUnmeasuredVerification(t *testing.T) {
	start := time.Unix(100, 0)
	var task Task
	task.SetState("running", start)
	progress := industryplan.Progress{Phase: "blueprint", Completed: 180, Total: 185, WorkDone: 34130, WorkTotal: 34135}
	elapsed := start.Add(300 * time.Second)
	task.Observe(progress, elapsed)
	if got := task.Snapshot(elapsed); got.Estimate != nil || got.ElapsedSeconds != 300 || got.Progress.Completed != 180 {
		t.Fatalf("设备接近完工时未核验的五颗星被倒计为几秒：%+v", got)
	}
	for _, phase := range []string{"repair", "verified", "packaging"} {
		task.Observe(industryplan.Progress{Phase: phase}, elapsed)
		if got := task.Snapshot(elapsed); got.Estimate != nil {
			t.Fatalf("%s 仍显示上一施工批的估时：%+v", phase, got)
		}
	}
}

// TestPlanningTimeHidesOverdueLastSite 模拟原档 167/168 停在 1502、设备计数仍在更新的长尾。
func TestPlanningTimeHidesOverdueLastSite(t *testing.T) {
	start := time.Unix(100, 0)
	at := func(sec int) time.Time { return start.Add(time.Duration(sec) * time.Second) }
	var task Task
	task.SetState("running", start)
	p := industryplan.Progress{Phase: "blueprint", Completed: 167, Total: 168, PlanetID: 1502, WorkDone: 29550, WorkTotal: 30000}
	task.Observe(p, at(115))
	first := task.Snapshot(at(115))
	if first.Estimate == nil || first.Estimate.MaxSeconds != 4 {
		t.Fatalf("刚剩最后一星时应保留正常估时：%+v", first.Estimate)
	}
	task.SetState("paused", at(116))
	if got := task.Snapshot(at(176)); got.Estimate == nil || got.ElapsedSeconds != 116 {
		t.Fatalf("暂停不应耗掉最后一星的估算窗口：%+v", got)
	}
	task.SetState("running", at(176))
	if got := task.Snapshot(at(181)); got.Estimate != nil || got.ElapsedSeconds != 121 ||
		got.Progress.Completed != 167 || got.Progress.PlanetID != 1502 {
		t.Fatalf("超过窗口后应保留现场与真实用时，移除预测：%+v", got)
	}
	p.WorkDone = 29912
	task.Observe(p, at(191))
	if got := task.Snapshot(at(235)); got.Estimate != nil || got.ElapsedSeconds != 175 {
		t.Fatalf("更新剩余设备数不能让长尾重现 1 秒估时：%+v", got)
	}
	p.Completed = 2
	p.WorkDone = 500
	task.Observe(p, at(236))
	if got := task.Snapshot(at(236)); got.Estimate == nil {
		t.Fatal("重新派发多个工地后应恢复正常估时")
	}
}
