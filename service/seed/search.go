package seed

// 文件职责：协调唯一的桌面扫描与持久化。使用：启动、暂停、取消和退出共用。边界：MCP 独立于桌面扫描。

import (
	"DysonSphereBox/constant/seed"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/seed/audit"
	contract "DysonSphereBox/helper/seed/contract"
	"DysonSphereBox/helper/seed/engine"
	"DysonSphereBox/helper/seed/exchange"
	"DysonSphereBox/helper/seed/scanner"
	"DysonSphereBox/helper/seed/store"
	model "DysonSphereBox/model/seed"
	"context"
	"errors"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"sync"
	"time"
)

// scanJob 职责：保存扫描生命周期和待写入前缀。使用：单个汇聚协程拥有档案与缓冲。边界：停止请求只触发信号。
type scanJob struct {
	profile model.Profile // 最后成功落盘的档案
	options scanner.Options
	pause   chan struct{} // 主动暂停或退出
	once    sync.Once
	cancel  context.CancelFunc
	done    chan struct{}
	pending scanner.Commit // 仅在扫描汇聚回调串行访问
	flushed time.Time
	err     error // 首个持久化失败，关闭 done 后对外可见
	final   contract.SearchProgressEvent
}

// requestPause 职责：请求排空连续结果。使用：退出及页面暂停使用。边界：可重复调用。
func (j *scanJob) requestPause() { j.once.Do(func() { close(j.pause) }) }

// resume 职责：从已确认偏移恢复。使用：启动器持有服务锁。边界：不允许继续旧版本、已取消或完成的档案。
func (s *Service) resume(req contract.StartSearchRequest) (p model.Profile, plan *engine.Plan, values []int32, err error) {
	p, err = store.GetProfile(req.ProfileID)
	if err != nil {
		return
	}
	if p.Cancelled || p.NextPosition >= p.TotalCount || p.EngineVersion != seed.EngineVersion || p.RuleVersion != seed.RuleVersion {
		err = errors.New("该档案已完成、已取消或版本不兼容，请新建搜索")
		return
	}
	v, err := store.Project(p)
	if err != nil {
		return
	}
	if v.Plan.HasSeedList {
		values, err = store.GetSeeds(p.ID)
		if err != nil {
			return
		}
	}
	var total int64
	plan, total, err = exchange.ValidatePlan(v.Plan, values)
	if err != nil {
		return
	}
	if total != p.TotalCount || p.NextPosition < 0 {
		err = errors.New("档案进度与来源不一致")
		return
	}
	if req.Concurrency != 0 {
		p.Concurrency = req.Concurrency
	}
	if p.Concurrency < 1 || p.Concurrency > s.GetMeta().Data.MaxConcurrency {
		err = errors.New("请选择当前设备可用的并发数量")
	}
	return
}

// StartSearch 职责：新建或恢复桌面任务。使用：扫描面板调用。边界：一个服务实例同时只运行一个桌面任务。
// 逻辑流：互斥检查，校验并保存计划，发布运行水位，启动原生工作协程。
func (s *Service) StartSearch(req contract.StartSearchRequest) contract.SearchStateResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	var p model.Profile
	var plan *engine.Plan
	var values []int32
	var err error
	switch {
	case s.closed:
		err = errors.New("应用正在退出")
	case s.active != nil:
		err = errors.New("已有扫描任务，请先暂停或取消")
	case req.Resume:
		if req.ProfileID == "" || req.SeedListToken != "" || req.Plan != nil {
			err = errors.New("续扫仅使用已保存的档案")
		} else {
			p, plan, values, err = s.resume(req)
		}
	case req.Plan == nil || req.ProfileID != "":
		err = errors.New("新建搜索需要提供完整计划")
	default:
		p, plan, values, err = s.save(contract.SaveProfileRequest{Name: req.Name, Plan: *req.Plan, Concurrency: req.Concurrency, SeedListToken: req.SeedListToken, SourceProfileID: req.SourceProfileID})
	}
	var dto contract.ProfileDTO
	if err == nil {
		p.Status = "running"
		p.LastError = ""
		dto, err = store.Project(p)
		if err == nil {
			err = store.UpdateProfile(&p)
		}
	}
	if err != nil {
		return contract.SearchStateResponse{Status: audit.RecordFailure("startSearch", err)}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &scanJob{profile: p, cancel: cancel, pause: make(chan struct{}), done: make(chan struct{}), flushed: time.Now(), pending: scanner.Commit{Position: p.NextPosition, NextPosition: p.NextPosition}}
	j.options = scanner.Options{Plan: plan, Params: dto.Plan.Params, Source: scanner.Source{Start: dto.Plan.Start, End: dto.Plan.End, Seeds: values}, Position: p.NextPosition, Workers: p.Concurrency, Pause: j.pause}
	s.active = j
	s.state = j.snapshot(scanner.Progress{}, false)
	go s.run(ctx, j)
	return contract.SearchStateResponse{Status: audit.Status(nil), Data: s.state}
}

// flush 职责：按时间或数量落盘。使用：由汇聚者串行调用。边界：失败后不再写入后续批次。
func (j *scanJob) flush(force bool) error {
	b := &j.pending
	if j.err != nil || b.Position == b.NextPosition || !force && len(b.Hits) < 256 && time.Since(j.flushed) < 400*time.Millisecond {
		return j.err
	}
	if j.err = store.CommitScanBatch(&j.profile, *b, "running"); j.err != nil {
		j.cancel()
		return j.err
	}
	j.flushed = time.Now()
	b.Position = b.NextPosition
	clear(b.Hits)
	b.Hits = b.Hits[:0]
	return nil
}

// snapshot 职责：组装扫描进度。使用：按已确认档案填充水位。边界：速率来自调度器，未知剩余时间为空。
func (j *scanJob) snapshot(p scanner.Progress, done bool) contract.SearchProgressEvent {
	a := &j.profile
	event := contract.SearchProgressEvent{ProfileID: a.ID, Mode: a.Mode, Status: a.Status, NextPosition: a.NextPosition, Total: a.TotalCount, TotalHits: a.TotalHits, ScanRate: p.SeedsPerSecond, RateHistory: append([]float64{}, p.Rates...), Done: done, Error: a.LastError}
	if p.SeedsPerSecond > 0 || a.NextPosition == a.TotalCount {
		eta := p.ETASeconds
		event.ETASeconds = &eta
	}
	return event
}

// emit 职责：发布状态事件。使用：仅运行中的桌面上下文使用。边界：测试和无界面调用静默跳过。
func (s *Service) emit(e contract.SearchProgressEvent) {
	ctx := core.GLOBAL.RuntimeContext
	if ctx != nil && ctx.Err() == nil && ctx.Value("events") != nil {
		runtime.EventsEmit(ctx, seed.SearchProgressEvent, e)
	}
}

// run 职责：运行有序扫描并持久化进度。使用：由唯一活动任务调用。边界：所有终态等待最后一次提交。
// 逻辑流：收集连续批次，定时落盘并推送快照，停止后强制提交尾批，写入终态并释放活动槽。
func (s *Service) run(ctx context.Context, j *scanJob) {
	defer j.cancel()
	j.options.OnCommit = func(c scanner.Commit) error {
		if j.err != nil {
			return j.err
		}
		if j.profile.Mode == "galaxy" {
			for i := range c.Hits {
				c.Hits[i].Indexes = []int{}
			}
		}
		j.pending.NextPosition = c.NextPosition
		j.pending.Hits = append(j.pending.Hits, c.Hits...)
		return j.flush(false)
	}
	j.options.OnProgress = func(p scanner.Progress) {
		if p.Status != scanner.Running || j.flush(false) != nil {
			return
		}
		event := j.snapshot(p, false)
		s.mu.Lock()
		s.state = event
		s.mu.Unlock()
		s.emit(event)
	}
	p, err := scanner.Scan(ctx, j.options)
	if failure := j.flush(true); failure != nil {
		err = failure
	}
	j.profile.Status = string(p.Status)
	j.profile.Cancelled = p.Status == scanner.Cancelled
	if err != nil && !errors.Is(err, context.Canceled) {
		j.profile.Status = "failed"
		j.profile.LastError = err.Error()
		j.err = err
	}
	if saveErr := store.UpdateProfile(&j.profile); saveErr != nil {
		j.err = saveErr
		j.profile.Status = "failed"
		j.profile.LastError = saveErr.Error()
	}
	if j.err != nil {
		audit.RecordFailure("commit", j.err)
	}
	j.final = j.snapshot(p, true)
	s.mu.Lock()
	s.state = j.final
	s.active = nil
	close(j.done)
	s.mu.Unlock()
	s.emit(j.final)
}

// stop 职责：停止并等待尾批确认。使用：暂停或取消时调用。边界：等待期间释放互斥锁。
func (s *Service) stop(cancel bool) contract.SearchStateResponse {
	s.mu.Lock()
	j := s.active
	if j == nil {
		v := s.state
		s.mu.Unlock()
		return contract.SearchStateResponse{Status: audit.Status(nil), Data: v}
	}
	if cancel {
		j.cancel()
	} else {
		j.requestPause()
	}
	s.mu.Unlock()
	<-j.done
	return contract.SearchStateResponse{Status: audit.Status(j.err), Data: j.final}
}

// PauseSearch 职责：暂停并保存扫描进度。使用：页面暂停按钮调用。边界：允许从确认位置恢复。
func (s *Service) PauseSearch() contract.SearchStateResponse { return s.stop(false) }

// CancelSearch 职责：取消扫描并保留已有命中。使用：页面取消按钮调用。边界：已取消档案不能直接恢复。
func (s *Service) CancelSearch() contract.SearchStateResponse { return s.stop(true) }

// GetSearchState 职责：获取最近扫描快照。使用：页面进入或重新激活时调用。边界：无任务时返回空编号。
func (s *Service) GetSearchState() contract.SearchStateResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	return contract.SearchStateResponse{Status: audit.Status(nil), Data: s.state}
}
