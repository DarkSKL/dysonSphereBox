package scanner

// 文件职责：定义扫描源、回调和连续水位线。使用：供页面与 MCP 后端调度共用。边界：没有运行时或持久层依赖。

import (
	"DysonSphereBox/constant/seed"
	"DysonSphereBox/helper/seed/engine"
	"runtime"
	"time"
)

// Status 职责：表示终态或运行状态。使用：进度回调和最终返回值共用。边界：暂停与取消分开处理。
type Status string

// 状态 职责：枚举扫描生命周期。使用：供调用方判断是否继续。边界：不存储进程信息。
const (
	// Running 职责：计算中。使用：进度通知与恢复判断。边界：水位线始终指向下一未提交位置。
	Running = Status("running")
	// Paused 职责：已暂停。使用：进度通知与恢复判断。边界：水位线始终指向下一未提交位置。
	Paused = Status("paused")
	// Cancelled 职责：已取消。使用：进度通知与恢复判断。边界：水位线始终指向下一未提交位置。
	Cancelled = Status("cancelled")
	// Completed 职责：已扫描完成。使用：进度通知与恢复判断。边界：水位线始终指向下一未提交位置。
	Completed = Status("completed")
	// Limited 职责：已达命中限额。使用：进度通知与恢复判断。边界：水位线始终指向下一未提交位置。
	Limited = Status("limited")
	// Failed 职责：校验或提交失败。使用：进度通知与恢复判断。边界：水位线始终指向下一未提交位置。
	Failed = Status("failed")
)

// Source 职责：定义闭区间或升序列表。使用：两种模式的游标都是从零开始的偏移量。边界：扫描期间不得修改列表。
type Source struct {
	// Start 连续区间首个种子。
	Start int32 `json:"start"`
	// End 连续区间末个种子。
	End int32 `json:"end"`
	// Seeds 非空时选择列表模式。
	Seeds []int32 `json:"seeds,omitempty"`
}

// Hit 职责：保存一个命中种子。使用：随连续水位线批量提交。边界：同一批种子有序且唯一。
type Hit struct {
	// Position 来源内的零基偏移。
	Position int64 `json:"position"`
	// Seed 命中的种子。
	Seed int32 `json:"seed"`
	// Indexes 恒星索引，星系规则成功时为零号位。
	Indexes []int `json:"indexes"`
}

// Commit 职责：描述可原子保存的连续批次。使用：回调内同时保存命中与水位线。边界：回调报错则不推进。
type Commit struct {
	// Position 首个尚未提交的偏移。
	Position int64 `json:"position"`
	// NextPosition 批次末尾的下一偏移。
	NextPosition int64 `json:"nextPosition"`
	// Hits 此区间内的全部命中。
	Hits []Hit `json:"hits"`
}

// Progress 职责：报告从起点累计的连续扫描进度。使用：回调可保留独立的速率切片。边界：不包括乱序待提交的批次。
type Progress struct {
	// Status 当前状态。
	Status Status `json:"status"`
	// NextPosition 下一未提交偏移。
	NextPosition int64 `json:"nextPosition"`
	// Total 源总长度。
	Total int64 `json:"total"`
	// HitCount 本次运行已确认的命中数。
	HitCount int64 `json:"hitCount"`
	// SeedsPerSecond 平滑速率。
	SeedsPerSecond float64 `json:"seedsPerSecond"`
	// Rates 最近二十四个非空速率样本。
	Rates []float64 `json:"rates"`
	// ETASeconds 剩余秒数，未知为负一。
	ETASeconds float64 `json:"etaSeconds"`
}

// Options 职责：指定调度与回调行为。使用：调用 Scan 前构造。边界：回调串行执行且可以保留输入。
type Options struct {
	Source           Source             // 输入源，列表模式下允许同时指定一致的首尾边界。
	Params           engine.GameDesc    // 生成参数。
	Plan             *engine.Plan       // 共享的只读规则计划。
	Position         int64              // 恢复时传入上次确认的下一偏移。
	Workers          int                // 零使用当前可用并发度。
	BatchSize        int                // 零按规则阶段和任务总量自动分批。
	StopAfterHits    int64              // 本次最多确认的命中数，零为不限。
	Pause            <-chan struct{}    // 由调用方关闭或发出一次信号以请求暂停。
	ProgressInterval time.Duration      // 进度通知间隔，零使用默认值。
	OnCommit         func(Commit) error // 按顺序持久化，每批至多一次，返回错误终止。
	OnProgress       func(Progress)     // 按间隔通知，额外发送起始和终态。
}

// key 职责：将偏移映射为种子。使用：工作协程和提交者共用。边界：要求位置已校验。
func (s Source) key(pos int64) int32 {
	if s.Seeds != nil {
		return s.Seeds[pos]
	}
	return s.Start + int32(pos)
}

// validate 职责：检查输入源。使用：准备任务前调用。边界：列表必须去重且严格升序。
func (s Source) validate() (int64, error) {
	if s.Seeds == nil {
		if s.Start < 0 || s.Start > s.End || s.End > seed.MaxSeed {
			return 0, inputError("range")
		}
		return int64(s.End-s.Start) + 1, nil
	}
	if len(s.Seeds) == 0 || len(s.Seeds) > seed.MaxSeedListLength {
		return 0, inputError("seeds")
	}
	for i, k := range s.Seeds {
		if k < 0 || k > seed.MaxSeed || i > 0 && k <= s.Seeds[i-1] {
			return 0, inputError("seeds")
		}
	}
	if (s.Start != 0 || s.End != 0) && (s.Start != s.Seeds[0] || s.End != s.Seeds[len(s.Seeds)-1]) {
		return 0, inputError("range")
	}
	return int64(len(s.Seeds)), nil
}

// inputError 职责：标明非法扫描字段。使用：仅校验阶段使用。边界：不改变水位线。
func inputError(stage string) error {
	return &engine.ValidationError{Code: "INVALID_SCAN", Stage: stage, Message: "扫描参数无效"}
}

// prepare 职责：确定并发数和批次大小。使用：按计算阶段自适应。边界：小范围任务缩小批次以利用多核。
func (o *Options) prepare() (int64, error) {
	if err := o.Plan.Validate(o.Params); err != nil {
		return 0, err
	}
	total, err := o.Source.validate()
	if err != nil {
		return 0, err
	}
	if o.Position < 0 || o.Position > total {
		return 0, inputError("position")
	}
	if o.Workers < 0 || o.Workers > seed.MaxWorkers {
		return 0, inputError("workers")
	}
	if o.BatchSize < 0 || o.BatchSize > seed.MaxBatch {
		return 0, inputError("batchSize")
	}
	if o.StopAfterHits < 0 {
		return 0, inputError("stopAfterHits")
	}
	if o.ProgressInterval < 0 {
		return 0, inputError("progressInterval")
	}
	if o.ProgressInterval == 0 {
		o.ProgressInterval = seed.ProgressMillis * time.Millisecond
	}
	if o.Workers == seed.DefaultWorkers {
		o.Workers = min(runtime.GOMAXPROCS(0), seed.MaxWorkers)
	}
	remaining := int(total - o.Position)
	if o.BatchSize == 0 {
		size := [6]int{seed.CheapBatch, seed.CheapBatch, seed.PlanetBatch, seed.PlanetBatch, seed.EstimateBatch, seed.ActualBatch}[o.Plan.Stage()]
		o.BatchSize = min(size, max(1, remaining/(o.Workers*4)))
		if o.StopAfterHits > 0 {
			o.BatchSize = min(o.BatchSize, max(1, int(min(o.StopAfterHits, int64(size)))))
		}
	}
	o.Workers = min(o.Workers, (remaining+o.BatchSize-1)/o.BatchSize)
	return total, nil
}
