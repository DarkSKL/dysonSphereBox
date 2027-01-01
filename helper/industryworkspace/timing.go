package industryworkspace

// 文件职责：按本机有效计算时间与实际分工估算布局剩余时间；使用：任务轮询；边界：布局重排和扩产可改变预估范围。

import (
	"math"
	"time"

	"DysonSphereBox/helper/industryplan"
)

// TimeEstimate 是当前目标或本轮扩产的预计剩余计算时间，单位为秒。
type TimeEstimate struct {
	MinSeconds int64 `json:"minSeconds"`
	MaxSeconds int64 `json:"maxSeconds"`
}

// NewTask 固定该笔订单的单目标。不从随后可改的表单或其它存档补写。
func NewTask(id int64, planning industryplan.Request) Task {
	t := Task{ID: id}
	if planning.DevelopFully && len(planning.Quant.Targets) == 1 {
		target := planning.Quant.Targets[0]
		t.expansion.Target = &target
	}
	return t
}

// SetState 只累计运行时长。暂停与恢复使用同一个计时器，切换页面不影响计时。
func (t *Task) SetState(state string, now time.Time) {
	if t.State == state {
		return
	}
	if !t.activeSince.IsZero() {
		t.activeTime += now.Sub(t.activeSince)
		t.activeSince = time.Time{}
	}
	if state == "running" {
		t.activeSince = now
	}
	if state != "running" && state != "paused" {
		t.expansion.TrialFactor = 0
	}
	t.State = state
	t.recordTrace(TraceEvent{Kind: state}, now)
}

func (t *Task) elapsed(now time.Time) time.Duration {
	if t.activeSince.IsZero() {
		return t.activeTime
	}
	return t.activeTime + now.Sub(t.activeSince)
}

// Observe 更新当前分工的剩余工作量。反复核验同一前缀只累计花费的时间，不重复计算完成量。
func (t *Task) Observe(p industryplan.Progress, now time.Time) {
	if p.Trace != nil {
		switch p.Trace.Kind {
		case "expand":
			t.expansion.TrialFactor = p.Trace.ExpansionFactor
		case "expansion-verified":
			t.expansion.VerifiedFactor = p.Trace.ExpansionFactor
			t.expansion.TrialFactor = 0
		case "expansion-trial-ended":
			t.expansion.TrialFactor = 0
			return // 只清试排读数，与已有的失败、回退或核验回执不重复。
		}
	}
	if p.Phase == "packaging" {
		t.expansion.TrialFactor = 0
	}
	t.observeTrace(p, now)
	if p.Phase == "" && p.Trace != nil {
		return // 决策回执只进时间线，不覆盖当前阶段及施工进度。
	}
	p.Trace = nil
	if p.Phase == "blueprint" && (t.Progress.Phase != p.Phase || t.Progress.Total != p.Total || t.Progress.Completed != p.Completed) {
		t.siteProgressAt = t.elapsed(now)
	}
	t.Progress = p
	if p.Phase == "expand" {
		t.Expanding = true
		t.roundStart = t.elapsed(now)
		t.workDone, t.workTotal, t.furthest = 0, 0, 0
	}
	if p.WorkTotal > 0 {
		t.workTotal = p.WorkTotal
		t.simpleLayout = p.SimpleLayout
		t.workDone = min(p.WorkDone, p.WorkTotal)
		t.furthest = max(t.furthest, t.workDone)
	}
}

// Snapshot 给页面当前时刻的估时。首次按设备规模粗估，之后按本轮实际进展修正。
func (t Task) Snapshot(now time.Time) Task {
	elapsed := t.elapsed(now)
	if t.expansion.VerifiedFactor > 0 || t.expansion.TrialFactor > 0 {
		t.Expansion = &t.expansion
	}
	t.ElapsedSeconds = int64(elapsed / time.Second)
	t.Estimate = nil
	if t.workTotal == 0 || t.State != "running" && t.State != "paused" {
		return t
	}
	switch t.Progress.Phase {
	case "repair", "verified", "packaging":
		// 重排和终检没有本批制造的剩余工作量，不能用上个工批的速率倒计时。
		return t
	case "blueprint":
		remainingSites := t.Progress.Total - t.Progress.Completed
		if t.Progress.Total > 0 && t.workTotal-t.workDone <= max(0, remainingSites) {
			// 设备计数耗尽并不等于完工。待查的整星仍可能有供电、机器容量和物流校验。
			return t
		}
	}
	// 一个标准块作为初始样本权重。真存档 2000 白矩阵的 9390 个工作单位约耗时 2850 秒，单进单出的短线约每单位 0.15 秒。
	const priorMachines = 32
	prior := .30
	if t.simpleLayout {
		prior = .15
	}
	seconds := (elapsed - t.roundStart).Seconds()
	secondsPerUnit := math.Max(prior, seconds/priorMachines)
	if t.furthest > 0 {
		secondsPerUnit = (seconds + priorMachines*prior) / (float64(t.furthest) + priorMachines)
	}
	secondsLeft := float64(max(1, t.workTotal-t.workDone)) * secondsPerUnit
	estimate := &TimeEstimate{
		MinSeconds: max(1, int64(math.Ceil(secondsLeft/2))),
		MaxSeconds: max(1, int64(math.Ceil(secondsLeft*2))),
	}
	if t.Progress.Phase == "blueprint" && t.Progress.Completed > 0 &&
		t.Progress.Total-t.Progress.Completed == 1 &&
		(elapsed-t.siteProgressAt).Seconds() >= float64(estimate.MaxSeconds) {
		// 最后一星已超过本批均速给出的上限。未取得整星回执前，机器计数不能重新承诺几秒完工。
		return t
	}
	t.Estimate = estimate
	return t
}
