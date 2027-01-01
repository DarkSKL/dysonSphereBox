package seed

// 文件职责：处理星图、筛选与运行参数。使用：桌面观测台调用。边界：使用原生口径，查询不写入档案。

import (
	"DysonSphereBox/constant/seed"
	"DysonSphereBox/helper/seed/audit"
	contract "DysonSphereBox/helper/seed/contract"
	"DysonSphereBox/helper/seed/engine"
	"DysonSphereBox/helper/seed/exchange"
	"errors"
	"runtime"
	"slices"
	"sync"
)

// Service 职责：持有活动任务与小型内存缓存。使用：桌面和 Agent 共用同一实例。边界：仅桌面扫描互斥，MCP 独立运行。
type Service struct {
	mu       sync.Mutex // 保护档案变更与活动任务指针
	closed   bool       // 退出后禁止启动
	active   *scanJob
	state    contract.SearchProgressEvent // 最近一次持久化的进度快照
	galaxies recent[contract.GalaxyRequest, *engine.GalaxyView]
	land     recent[contract.StarLandRequest, []float64]
	lists    recent[string, []int32] // 有界暂存列表，仅传递令牌
}

// recent 职责：维护小容量最近访问顺序。使用：按完整请求键读取不可变快照。边界：写入时逐出最久未访问项。
type recent[K comparable, V any] struct {
	mu    sync.Mutex
	order []K
	data  map[K]V
}

// get 职责：读取并提升缓存顺序。使用：重复检验或预览时调用。边界：未命中由调用者计算。
func (c *recent[K, V]) get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.data[key]
	if ok {
		i := slices.Index(c.order, key)
		c.order = append(slices.Delete(c.order, i, i+1), key)
	}
	return v, ok
}

// put 职责：插入缓存快照。使用：计算完成或导入后调用。边界：每类缓存独立淘汰。
func (c *recent[K, V]) put(key K, v V, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data == nil {
		c.data = make(map[K]V)
	}
	if i := slices.Index(c.order, key); i >= 0 {
		c.order = slices.Delete(c.order, i, i+1)
	}
	if len(c.order) >= n {
		delete(c.data, c.order[0])
		c.order = c.order[1:]
	}
	c.order = append(c.order, key)
	c.data[key] = v
}

// GetMeta 职责：返回引擎版本、参数和设备并发。使用：页面首次加载读取。边界：并发受本机与工作区上限约束。
func (s *Service) GetMeta() contract.MetaResponse {
	n := min(runtime.GOMAXPROCS(0), seed.MaxWorkers)
	r, c, h := seed.ResourceMultipliers(), seed.HiveInitialColonies(), seed.HiveMaxDensities()
	counts := make([]int, seed.MaxStarCount-seed.MinStarCount+1)
	for i := range counts {
		counts[i] = seed.MinStarCount + i
	}
	return contract.MetaResponse{Status: audit.Status(nil), Data: contract.Meta{
		EngineVersion: seed.EngineVersion, RuleVersion: seed.RuleVersion, ProtocolVersion: seed.ProtocolVersion,
		MaxConcurrency: n, DefaultConcurrency: min(12, n), PageSize: seed.PageSize, MaxSeed: seed.MaxSeed, MaxSeedListLength: seed.MaxSeedListLength,
		StarCounts: counts, ResourceMultipliers: r[:], HiveInitialColonies: c[:], HiveMaxDensities: h[:], DefaultParams: engine.DefaultGameDesc(),
		MaxRuleDepth: seed.MaxRuleDepth, MaxRuleLeaves: seed.MaxRuleLeaves, MaxRuleNodes: seed.MaxRuleNodes, MaxSearchGroups: seed.MaxRuleLeaves,
	}}
}

// GenerateGalaxy 职责：获取完整星系。使用：主观测台切换种子时调用。边界：缓存八份，适建面积按恒星另取。
func (s *Service) GenerateGalaxy(req contract.GalaxyRequest) contract.GalaxyResponse {
	if req.ResourceMode == "" {
		req.ResourceMode = engine.ResourceActual
	}
	result, ok := s.galaxies.get(req)
	var err error
	if !ok {
		result, err = engine.GenerateGalaxy(req.Seed, req.Params, req.ResourceMode)
		if err == nil {
			s.galaxies.put(req, result, 8)
		}
	}
	return contract.GalaxyResponse{Status: audit.Status(err), Data: result}
}

// GetStarLandPercents 职责：查询目标恒星各行星的适建百分比。使用：检验台选星后调用。边界：缓存十六份，不生成其他星球高度。
func (s *Service) GetStarLandPercents(req contract.StarLandRequest) contract.StarLandResponse {
	lands, ok := s.land.get(req)
	var err error
	if !ok {
		lands, err = engine.ComputeStarLandPercents(req.Seed, req.Params, req.StarIndex)
		if err == nil {
			s.land.put(req, lands, 16)
		}
	}
	return contract.StarLandResponse{Status: audit.Status(err), Data: contract.StarLand{StarIndex: req.StarIndex, LandPercents: slices.Clone(lands)}}
}

// FilterGalaxy 职责：筛选当前星系。使用：页面传入展示单位草稿或单组条件。边界：不写入档案或调用星图投影。
func (s *Service) FilterGalaxy(req contract.FilterGalaxyRequest) contract.FilterGalaxyResponse {
	var rule engine.Rule
	var err error
	switch {
	case req.RuleDraft != nil && req.ConditionGroups != nil:
		err = errors.New("只能传入一种筛选规则")
	case req.RuleDraft != nil:
		rule, err = exchange.Draft(req.RuleDraft)
	default:
		rule, err = exchange.CompileGroups("star", req.ConditionGroups)
	}
	var mask uint64
	if err == nil {
		var plan *engine.Plan
		plan, err = engine.Compile(rule)
		if err == nil {
			mask, err = plan.Match(new(engine.GalaxyWorkspace), req.Seed, req.Params)
		}
	}
	return contract.FilterGalaxyResponse{Status: audit.Status(err), Data: contract.FilterGalaxy{Seed: req.Seed, Params: req.Params, Indexes: engine.Indexes(mask), EngineVersion: seed.EngineVersion, RuleVersion: seed.RuleVersion}}
}
