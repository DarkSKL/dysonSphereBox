package planet

// 职责：协调同规格制造模板的生成，并保存选档期间可复用的高成本形状。
// 使用：直属整星工区的主搜索和预取共用执行协调。边界：落位游标、选区提示、失败和惰性备用形状不跨任务。

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/quant"
)

// TemplateMetrics 职责：记录模板执行协调的数据；使用：生成任务结束时采样；边界：不计星面试摆。
type TemplateMetrics struct {
	Requests                 int64 `json:"requests"`                 // Requests 包括需要进入生成协调的前台请求和预取。
	Hits                     int64 `json:"hits"`                     // Hits 为进入协调后找到的同任务模板数。
	Waits                    int64 `json:"waits"`                    // Waits 为发现同键正在生成的次数。
	Starts                   int64 `json:"starts"`                   // Starts 为实际开始模板生成的次数。
	SessionHits              int64 `json:"sessionHits"`              // SessionHits 为从同一选档的先前订单获得的形状数。
	PlacementHits            int64 `json:"placementHits"`            // PlacementHits 为已核验工区装配的复用次数。
	PlacementMisses          int64 `json:"placementMisses"`          // PlacementMisses 为允许复用但未命中的装配次数。
	PlacementPrefixesReused  int64 `json:"placementPrefixesReused"`  // PlacementPrefixesReused 为已终检的制造前缀复放次数。
	PlacementBlocksReused    int64 `json:"placementBlocksReused"`    // PlacementBlocksReused 为复用的制造工序行数，含直连组合内部工序。
	PlacementObjectsReused   int64 `json:"placementObjectsReused"`   // PlacementObjectsReused 为复用的制造建筑实体数。
	PlacementFallbacks       int64 `json:"placementFallbacks"`       // PlacementFallbacks 为复用后的独立落位重试次数。
	PlacementKeyMillis       int64 `json:"placementKeyMillis"`       // PlacementKeyMillis 为构造工区匹配键的累计毫秒数。
	PlacementPeakBytes       int64 `json:"placementPeakBytes"`       // PlacementPeakBytes 为各装配缓存估算峰值之和。
	PlacementCapacityRejects int64 `json:"placementCapacityRejects"` // PlacementCapacityRejects 为整星制造工地因任务缓存总量而拒绝暂存。
	OffAnchorProofHits       int64 `json:"offAnchorProofHits"`       // OffAnchorProofHits 为复用静态原版校验、仍复核当前占地的次数。
}

// 模板协调的上下文键分别绑定任务执行与选档缓存的生命周期；两者互不替代。
type templateJobsKey struct{}
type templateSessionKey struct{}

// templateBuildKey 职责：区分模板执行条件；使用：调用点传入完整搜索档；边界：短窗不得替代完整选优。
type templateBuildKey struct {
	shape   string
	workers int
	mode    string
}

// templateJobs 职责：登记进行中的请求和观测计数；使用：每个任务建立一次；边界：结束后不持有星面数据。
type templateJobs struct {
	active                               sync.Map
	requests, hits, waits, starts, saved atomic.Int64
	placements                           manufacturingPlacementCache
	directPlacements                     placedDirectCache
	offAnchorProofs                      offAnchorProofs
	fuelProofs                           fuelBatchProofs
	placementHits, placementMisses       atomic.Int64
	placementBlocks, placementObjects    atomic.Int64
	placementPrefixes                    atomic.Int64
	placementFallbacks, placementKeyNS   atomic.Int64
}

// templateFlight 职责：通知等待者一次同键生成已经结束；使用：写入结果后关闭 done；边界：临时失败由前台重新决定。
type templateFlight struct {
	done      chan struct{}
	template  moduleTemplate
	transient bool
}

// TemplateSession 职责：保留选档期间可安全共享的纯形状；使用：由服务随存档实例创建与释放；边界：不保留带惰性后备的形状。
type TemplateSession struct {
	shores  liquidShoreCache
	mu      sync.Mutex
	entries map[templateBuildKey]*list.Element
	order   list.List
	bytes   int
}

// templateSessionEntry 职责：记录可淘汰的成功模板；使用：按照最近调用顺序管理；边界：成本为包含实体参数的保守工作量估计。
type templateSessionEntry struct {
	key      templateBuildKey
	template moduleTemplate
	bytes    int
}

// NewTemplateSession 职责：提供同档多单共享的有界缓存；使用：每次接受新存档时创建；边界：调用者拥有其生命周期。
func NewTemplateSession() *TemplateSession {
	return &TemplateSession{entries: make(map[templateBuildKey]*list.Element)}
}

// WithTemplateSession 职责：把当前选档缓存传入生成任务；使用：任务创建后调用；边界：nil 表示只在任务内复用。
func WithTemplateSession(ctx context.Context, session *TemplateSession) context.Context {
	return context.WithValue(ctx, templateSessionKey{}, session)
}

// TemplateCacheMetrics 职责：读取任务级协调计数；使用：生成返回后或主动采样时调用；边界：无任务上下文时返回零值。
func TemplateCacheMetrics(ctx context.Context) TemplateMetrics {
	jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs)
	if jobs == nil {
		return TemplateMetrics{}
	}
	return TemplateMetrics{
		Requests: jobs.requests.Load(), Hits: jobs.hits.Load(), Waits: jobs.waits.Load(), Starts: jobs.starts.Load(), SessionHits: jobs.saved.Load(),
		PlacementHits: jobs.placementHits.Load(), PlacementMisses: jobs.placementMisses.Load(),
		PlacementPrefixesReused: jobs.placementPrefixes.Load(),
		PlacementBlocksReused:   jobs.placementBlocks.Load(), PlacementObjectsReused: jobs.placementObjects.Load(), PlacementFallbacks: jobs.placementFallbacks.Load(),
		PlacementKeyMillis: jobs.placementKeyNS.Load() / 1_000_000, PlacementPeakBytes: jobs.placements.peakBytes() + jobs.directPlacements.peakBytes(),
		PlacementCapacityRejects: jobs.placements.capacityRejects(),
		OffAnchorProofHits:       jobs.offAnchorProofs.hits.Load(),
	}
}

// load 职责：取用同一个规范输入的成功形状；使用：任务内缓存未命中时读取；边界：仅调整淘汰次序。
func (s *TemplateSession) load(key templateBuildKey) (moduleTemplate, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, found := s.entries[key]
	if !found {
		return moduleTemplate{}, false
	}
	s.order.MoveToFront(entry)
	return entry.Value.(templateSessionEntry).template, true
}

// store 职责：保留严格解码的成功形状；使用：标准模板生成成功后调用；边界：实体、参数及键约按 32 MiB 限额，且最多 128 项。
func (s *TemplateSession) store(key templateBuildKey, template moduleTemplate) {
	if template.err != nil || template.alternative != nil || len(template.document.Buildings) == 0 {
		return
	}
	const limit = 32 << 20
	bytes := 2048 + len(key.shape)*2 + len(template.document.Buildings)*512
	for _, building := range template.document.Buildings {
		bytes += len(building.Parameters) * 4
	}
	if bytes > limit {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.entries[key]; old != nil {
		s.order.MoveToFront(old)
		return
	}
	for s.bytes+bytes > limit || s.order.Len() >= 128 {
		old := s.order.Remove(s.order.Back()).(templateSessionEntry)
		delete(s.entries, old.key)
		s.bytes -= old.bytes
	}
	s.entries[key] = s.order.PushFront(templateSessionEntry{key, template, bytes})
	s.bytes += bytes
}

// transientTemplateFailure 职责：判断不能固化的生成中断；使用：前台重试与选档缓存；边界：前台自己的试摆时窗仅能记在试摆键上。
func transientTemplateFailure(err error, timed bool) bool {
	var failure *blueprint.Error
	return errors.Is(err, context.Canceled) || !timed && errors.Is(err, context.DeadlineExceeded) ||
		errors.As(err, &failure) && (failure.Code == "GEN_E_WORKFLOW" || failure.Code == "GEN_E_GLOBAL_CANDIDATE_BUDGET")
}

// noteTemplateHit 职责：统计调用方直接取得当前任务的模板；使用：跳过生成协调前；边界：一次读取计作一次请求。
func noteTemplateHit(ctx context.Context) {
	if jobs, ok := ctx.Value(templateJobsKey{}).(*templateJobs); ok {
		jobs.requests.Add(1)
		jobs.hits.Add(1)
	}
}

// buildTemplateOnce 职责：同任务同执行条件只派发一次纯生成；使用：主线程与预取共享；边界：等待者响应自己的取消，受限预算保留原生成机会。
// 逻辑流：检查缓存和运行记录 => 等待同条件生成或登记执行 => 发布可复用结果并通知等待者。
func buildTemplateOnce(ctx context.Context, templates *sync.Map, key templateBuildKey, successKey string, speculative bool, build func() moduleTemplate) (moduleTemplate, bool) {
	jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs)
	timed := key.mode == "direct" || key.mode == "independent-timed"
	sessionKey := key
	if key.mode == "direct-fast" {
		// 快试的正形状与正常直连共享；负结果的身份不变。
		sessionKey = templateBuildKey{successKey, key.workers, "direct"}
	}
	if jobs == nil || buildcore.CandidateBudgetLimited(ctx) {
		template := build()
		if ctx.Err() == nil {
			if template.err == nil {
				templates.Store(successKey, template)
			} else if !speculative && !transientTemplateFailure(template.err, timed) {
				templates.Store(key.shape, template)
			}
		}
		return template, true
	}
	jobs.requests.Add(1)
	for {
		if err := ctx.Err(); err != nil {
			return moduleTemplate{err: err}, false
		}
		if successKey != key.shape {
			if cached, ok := templates.Load(successKey); ok && cached.(moduleTemplate).err == nil {
				jobs.hits.Add(1)
				return cached.(moduleTemplate), false
			}
		}
		if cached, ok := templates.Load(key.shape); ok {
			jobs.hits.Add(1)
			return cached.(moduleTemplate), false
		}
		session, _ := ctx.Value(templateSessionKey{}).(*TemplateSession)
		if session != nil {
			if cached, ok := session.load(sessionKey); ok {
				jobs.saved.Add(1)
				templates.Store(successKey, cached)
				return cached, false
			}
		}
		flight := &templateFlight{done: make(chan struct{})}
		if running, joined := jobs.active.LoadOrStore(key, flight); joined {
			jobs.waits.Add(1)
			flight = running.(*templateFlight)
			select {
			case <-ctx.Done():
				return moduleTemplate{err: ctx.Err()}, false
			case <-flight.done:
				if err := ctx.Err(); err != nil {
					return moduleTemplate{err: err}, false
				}
				if !flight.transient || speculative {
					return flight.template, false
				}
				continue
			}
		}
		if cached, ok := templates.Load(key.shape); ok {
			jobs.hits.Add(1)
			flight.template = cached.(moduleTemplate)
		} else {
			jobs.starts.Add(1)
			flight.template = build()
			flight.transient = ctx.Err() != nil || transientTemplateFailure(flight.template.err, timed) || speculative && flight.template.err != nil
			if !flight.transient {
				if flight.template.err == nil {
					templates.Store(successKey, flight.template)
					if session != nil {
						session.store(sessionKey, flight.template)
					}
				} else {
					templates.Store(key.shape, flight.template)
				}
			}
		}
		jobs.active.Delete(key)
		close(flight.done)
		return flight.template, true
	}
}

// cachedIndependentTemplate 职责：为独立块与独立批次统一生成键；使用：给出实际执行槽位和时间窗；边界：限时失败仅影响当前调用。
func cachedIndependentTemplate(ctx context.Context, templates *sync.Map, key, successKey string, options ProductionOptions, material quant.Result, workers int, region build.DensityLatitudeOption, timed, speculative bool) moduleTemplate {
	mode := "independent"
	if timed {
		mode = "independent-timed"
	}
	template, _ := buildTemplateOnce(ctx, templates, templateBuildKey{key, workers, mode}, successKey, speculative, func() moduleTemplate {
		template, err := generateIndependentTemplate(ctx, options, material, workers, region, timed)
		template.err = err
		return template
	})
	return template
}
