package scanner

// 文件职责：按连续偏移提交已完成批次。使用：调度器单协程持有。边界：回调失败或命中限额后不再接受后续批次。

import (
	"DysonSphereBox/constant/seed"
	"DysonSphereBox/helper/seed/engine"
	"slices"
	"time"
)

// batch 职责：保存一个并行任务完成的位图。使用：工作协程写，提交者读。边界：提交后归还缓冲。
type batch struct {
	pos   int64
	masks []uint64 // 只覆盖已算完的前缀
}

// watermark 职责：维护唯一提交位置与速率统计。使用：仅由结果汇聚协程调用。边界：不会暴露乱序进度。
type watermark struct {
	o              *Options
	progress       Progress
	pending        map[int64]batch
	sampleTime     time.Time
	samplePosition int64
}

// commit 职责：裁切命中上限并原子递交。使用：只处理起点等于当前游标的批次。边界：回调错误不推进。
func (m *watermark) commit(b batch) error {
	c := Commit{Position: b.pos, NextPosition: b.pos + int64(len(b.masks))}
	count := int64(0)
	for i, mask := range b.masks {
		if mask == 0 {
			continue
		}
		pos := b.pos + int64(i)
		count++
		if m.o.OnCommit != nil {
			c.Hits = append(c.Hits, Hit{Position: pos, Seed: m.o.Source.key(pos), Indexes: engine.Indexes(mask)})
		}
		if limit := m.o.StopAfterHits; limit > 0 && m.progress.HitCount+count == limit {
			c.NextPosition = pos + 1
			break
		}
	}
	if m.o.OnCommit != nil {
		if err := m.o.OnCommit(c); err != nil {
			return err
		}
	}
	m.progress.NextPosition = c.NextPosition
	m.progress.HitCount += count
	if m.progress.NextPosition == m.progress.Total {
		m.progress.Status = Completed
	} else if m.o.StopAfterHits > 0 && m.progress.HitCount == m.o.StopAfterHits {
		m.progress.Status = Limited
	}
	return nil
}

// accept 职责：缓存乱序结果并推进连续水位。使用：汇聚者收到结果后调用。边界：遇到缺口、失败或限额立即停止。
func (m *watermark) accept(b batch, free chan<- []uint64) error {
	m.pending[b.pos] = b
	for m.progress.Status == Running {
		next, ok := m.pending[m.progress.NextPosition]
		if !ok {
			break
		}
		delete(m.pending, next.pos)
		if err := m.commit(next); err != nil {
			return err
		}
		free <- next.masks[:cap(next.masks)]
	}
	return nil
}

// report 职责：平滑速率并报告进度。使用：定时器与终态共用。边界：未取得样本时剩余时间为负一。
func (m *watermark) report(now time.Time) {
	p := &m.progress
	if elapsed := now.Sub(m.sampleTime).Seconds(); elapsed > 0 && p.NextPosition > m.samplePosition {
		rate := float64(p.NextPosition-m.samplePosition) / elapsed
		if p.SeedsPerSecond == 0 {
			p.SeedsPerSecond = rate
		} else {
			p.SeedsPerSecond += .25 * (rate - p.SeedsPerSecond)
		}
		if len(p.Rates) == seed.SpeedPoints {
			copy(p.Rates, p.Rates[1:])
			p.Rates = p.Rates[:seed.SpeedPoints-1]
		}
		p.Rates = append(p.Rates, p.SeedsPerSecond)
		m.sampleTime = now
		m.samplePosition = p.NextPosition
	}
	p.ETASeconds = -1
	if p.NextPosition == p.Total {
		p.ETASeconds = 0
	} else if p.SeedsPerSecond > 0 {
		p.ETASeconds = float64(p.Total-p.NextPosition) / p.SeedsPerSecond
	}
	if m.o.OnProgress != nil {
		snapshot := *p
		snapshot.Rates = slices.Clone(p.Rates)
		m.o.OnProgress(snapshot)
	}
}
