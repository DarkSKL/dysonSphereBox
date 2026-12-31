package industryworkspace

import (
	"time"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

// 合并工地会在一次轮询间隔内连续给出数百次迁移试排。整项任务只持有一个有界环形缓冲。
const traceCapacity = 1024

// TraceEvent 是实际规划或状态回执。用时不含暂停，计数只属于当前工批或调查。
type TraceEvent struct {
	Sequence        int64   `json:"sequence"`
	ElapsedMS       int64   `json:"elapsedMs"`
	Kind            string  `json:"kind"`
	PlanetID        int64   `json:"planetId,omitempty"`
	Completed       int     `json:"completed,omitempty"`
	Total           int     `json:"total,omitempty"`
	Reason          string  `json:"reason,omitempty"`
	ExpansionFactor float64 `json:"expansionFactor,omitempty"`
	ItemID          int     `json:"itemId,omitempty"`
	DroneBudget     int     `json:"droneBudget,omitempty"`
	DroneCapacity   int     `json:"droneCapacity,omitempty"`
	ToPlanetID      int64   `json:"toPlanetId,omitempty"`
	MachineCount    int     `json:"machineCount,omitempty"`
}

// TraceGraph 是关系图所用的规范物料关系，不附加统计、建筑或蓝图。
type TraceGraph struct {
	FlowGraph   *quant.FlowGraph   `json:"flowGraph"`
	Productions []quant.Production `json:"productions"`
	Selected    bool               `json:"selected"`
}

// Trace 是一次轮询所需的任务状态和增量。快照或选中方案变化时才附加图。
type Trace struct {
	Task                Task         `json:"task"`
	LastSequence        int64        `json:"lastSequence"`
	Truncated           bool         `json:"truncated"`
	Events              []TraceEvent `json:"events"`
	Graph               *TraceGraph  `json:"graph,omitempty"`
	DevelopmentProgress *TraceEvent  `json:"developmentProgress,omitempty"`
}

type taskTrace struct {
	events              [traceCapacity]TraceEvent
	sequence            int64
	graphSequence       int64
	graph               *TraceGraph
	developmentProgress *TraceEvent
}

func (t *Task) recordTrace(event TraceEvent, now time.Time) {
	if t.trace == nil {
		t.trace = &taskTrace{}
	}
	t.trace.sequence++
	event.Sequence = t.trace.sequence
	event.ElapsedMS = t.elapsed(now).Milliseconds()
	t.trace.events[(event.Sequence-1)%traceCapacity] = event
	switch event.Kind {
	case "consolidate-start", "consolidate-trial", "consolidate-accepted", "consolidate-finished":
		t.trace.developmentProgress = &event
	}
}

func (t *Task) observeTrace(p industryplan.Progress, now time.Time) {
	e := TraceEvent{PlanetID: p.PlanetID, Completed: p.Completed, Total: p.Total}
	if p.Trace != nil {
		e.Kind, e.Reason, e.ExpansionFactor = p.Trace.Kind, p.Trace.Reason, p.Trace.ExpansionFactor
		e.ItemID, e.DroneBudget, e.DroneCapacity = p.Trace.ItemID, p.Trace.DroneBudget, p.Trace.DroneCapacity
		e.ToPlanetID, e.MachineCount = p.Trace.ToPlanetID, p.Trace.MachineCount
	} else {
		switch p.Phase {
		case "quant", "resources", "verified", "packaging":
			e.Kind = p.Phase
		default:
			return // 不为制造模块的落位计数分配事件。
		}
	}
	t.recordTrace(e, now)
	if p.Trace != nil && p.Trace.Quant != nil {
		switch p.Trace.Kind {
		case "consolidate-start", "consolidate-accepted", "consolidate-finished":
			t.updateTraceGraph(*p.Trace.Quant, true)
		case "consolidate-trial":
			// 试排图不能覆盖当前已核验方案。
		default:
			if t.trace.developmentProgress == nil {
				t.updateTraceGraph(*p.Trace.Quant, false)
			}
		}
	}
}

// FinishTrace 发布与最终报告一致的物料图；配方回退后仍受阻的订单保留未核验标记。
func (t *Task) FinishTrace(plan industryplan.Result) {
	t.updateTraceGraph(plan.Plan, plan.Verified)
}

func (t *Task) updateTraceGraph(plan quant.Result, selected bool) {
	if plan.FlowGraph == nil {
		return
	}
	t.trace.graph = &TraceGraph{FlowGraph: plan.FlowGraph, Productions: plan.Productions, Selected: selected}
	t.trace.graphSequence = t.trace.sequence
}

// TraceSince 复制已经发布的事件。调用方在任务锁内取快照，返回后可安全跨桥编码。
func (t *Task) TraceSince(after int64, now time.Time) Trace {
	result := Trace{Task: t.Snapshot(now), Events: []TraceEvent{}}
	if t.trace == nil {
		return result
	}
	trace := t.trace
	result.LastSequence = trace.sequence
	result.DevelopmentProgress = trace.developmentProgress
	if after < 0 || after > trace.sequence {
		after = 0
	}
	first := max(0, trace.sequence-traceCapacity)
	result.Truncated = after < first
	result.Events = make([]TraceEvent, 0, trace.sequence-max(after, first))
	if trace.graphSequence > after {
		result.Graph = trace.graph
	}
	for seq := max(after, first) + 1; seq <= trace.sequence; seq++ {
		result.Events = append(result.Events, trace.events[(seq-1)%traceCapacity])
	}
	return result
}
