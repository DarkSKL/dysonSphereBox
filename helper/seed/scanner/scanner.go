package scanner

// 文件职责：多核认领种子批次并有序提交。使用：页面与 MCP 共用同步入口。边界：调用方拥有上下文和持久层。

import (
	"DysonSphereBox/helper/seed/engine"
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Scan 职责：执行可恢复的闭区间或有序列表扫描。使用：从 Position 开始，由 OnCommit 保存批次。边界：取消返回上下文错误，暂停正常返回。
// 逻辑流：校验输入，建立有界缓冲，原子认领并行计算，按序提交，停止时收齐全部工作协程并报告连续水位。
func Scan(ctx context.Context, o Options) (Progress, error) {
	total, err := o.prepare()
	if err != nil {
		return Progress{Status: Failed, NextPosition: o.Position}, err
	}
	now := time.Now()
	m := watermark{o: &o, progress: Progress{Status: Running, NextPosition: o.Position, Total: total}, pending: make(map[int64]batch), sampleTime: now, samplePosition: o.Position}
	m.report(now)
	if ctx.Err() != nil {
		m.progress.Status = Cancelled
		err = ctx.Err()
	} else if o.Position == total {
		m.progress.Status = Completed
	} else {
		select {
		case <-o.Pause:
			m.progress.Status = Paused
		default:
			err = m.run(ctx)
		}
	}
	m.report(time.Now())
	return m.progress, err
}

// run 职责：汇聚并行计算结果。使用：由 Scan 在参数校验后调用。边界：在途位图上限为并发度两倍，缺口阻塞时自动背压。
func (m *watermark) run(parent context.Context) error {
	o := m.o
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var cursor atomic.Int64
	cursor.Store(o.Position)
	window := 2 * o.Workers
	free := make(chan []uint64, window)
	for range window {
		free <- make([]uint64, o.BatchSize)
	}
	results := make(chan batch, window)
	var wg sync.WaitGroup
	total := m.progress.Total
	for range o.Workers {
		wg.Go(func() { o.worker(ctx, &cursor, total, free, results) })
	}
	go func() { wg.Wait(); close(results) }()
	ticker := time.NewTicker(o.ProgressInterval)
	defer ticker.Stop()
	pause, done := o.Pause, parent.Done()
	paused := false
	var failure error
	for {
		select {
		case <-pause:
			paused = true
			pause = nil
			cancel()
		case <-done:
			done = nil
			cancel()
		case <-ticker.C:
			if m.progress.Status == Running {
				m.report(time.Now())
			}
		case b, ok := <-results:
			if !ok {
				if failure != nil {
					return failure
				}
				if m.progress.Status == Running {
					if parent.Err() != nil {
						m.progress.Status = Cancelled
						return parent.Err()
					}
					if paused {
						m.progress.Status = Paused
					} else {
						m.progress.Status = Failed
						return inputError("watermark")
					}
				}
				return nil
			}
			if m.progress.Status != Running {
				continue
			}
			if err := m.accept(b, free); err != nil {
				failure = err
				m.progress.Status = Failed
			}
			if m.progress.Status != Running {
				cancel()
			}
		}
	}
}

// workspaces 职责：复用短任务之间的冷数据和私有高度缓存。使用：每个工作协程借用一次。边界：工作区只有在该协程退出后才会归还，命中仅传递独立位图。
var workspaces = sync.Pool{New: func() any { return new(engine.GalaxyWorkspace) }}

// worker 职责：原子认领并执行连续批次。使用：每个协程独占工作区。边界：停止时仅发送已算完的非空前缀。
func (o *Options) worker(ctx context.Context, cursor *atomic.Int64, total int64, free <-chan []uint64, results chan<- batch) {
	w := workspaces.Get().(*engine.GalaxyWorkspace)
	defer workspaces.Put(w)
	size := int64(o.BatchSize)
	for {
		var buf []uint64
		select {
		case <-ctx.Done():
			return
		case buf = <-free:
		}
		pos := cursor.Add(size) - size
		if pos >= total {
			return
		}
		count := int(min(total-pos, size))
		n := 0
		for n < count {
			select {
			case <-ctx.Done():
				if n > 0 {
					results <- batch{pos, buf[:n]}
				}
				return
			default:
			}
			// 参数、种子范围及计划已由 prepare 一次性校验。
			buf[n], _ = o.Plan.Match(w, o.Source.key(pos+int64(n)), o.Params)
			n++
		}
		results <- batch{pos, buf[:n]}
	}
}
