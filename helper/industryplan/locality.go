package industryplan

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

// LayoutMetrics 记录一次规划所有扩产轮次的实际布局调用、回执复用及分工修正耗时。
type LayoutMetrics struct {
	Rebuilds      int              `json:"rebuilds"`
	Reuses        int              `json:"reuses"`
	RebuildMillis int64            `json:"rebuildMillis"`
	RepairMillis  int64            `json:"repairMillis"`
	StageMillis   map[string]int64 `json:"stageMillis,omitempty"`
	Adjustments   map[string]int   `json:"adjustments,omitempty"`
}

// recordAdjustment 将一次退回分工的原因计入玩家能理解的统计，原始错误只供诊断。
func (m *LayoutMetrics) recordAdjustment(err error) {
	label := "收发站或其他施工条件需要调整"
	var power *PowerLoadError
	var mine *SourcePlacementError
	var factory *FactoryPlacementError
	var fleet *LocalFleetError
	switch {
	case errors.As(err, &power):
		label = "实装负荷需要增配电源与燃料"
		if power.AvailableMW != nil {
			label = "本星可建电源不足以承担原分工"
		}
	case errors.As(err, &mine):
		label = "可接驳矿点达不到原定采速"
	case errors.As(err, &factory):
		label = "当前选区未找到整段制造的可用落点"
	case errors.As(err, &fleet):
		label = "当前本地配送的无人机位预算超限"
	}
	if m.Adjustments == nil {
		m.Adjustments = make(map[string]int)
	}
	m.Adjustments[label]++
}

type layoutTimingKey struct{}

type layoutTiming struct {
	LayoutMetrics
	stageMu sync.Mutex // 并行施工时累计各星的工序用时，墙钟时间在工作区入口独立计量。
	rebuild time.Duration
	repair  time.Duration
	stages  map[string]time.Duration
}

// WithLayoutMetrics 为一个串行规划任务建立计时器；调用方在 Plan 返回后读取结果。
func WithLayoutMetrics(ctx context.Context) (context.Context, *LayoutMetrics) {
	timing := &layoutTiming{stages: make(map[string]time.Duration)}
	timing.StageMillis = make(map[string]int64)
	return context.WithValue(ctx, layoutTimingKey{}, timing), &timing.LayoutMetrics
}

// NewLayoutStageTimer 累计本星各道施工工序的有效用时，失败重试也计入。传入空阶段结束本星计时。
func NewLayoutStageTimer(ctx context.Context) func(string) {
	timing, _ := ctx.Value(layoutTimingKey{}).(*layoutTiming)
	if timing == nil {
		return func(string) {}
	}
	clock := search.ActiveTimer(ctx)
	var current string
	var start time.Duration
	return func(next string) {
		now := clock()
		if current != "" {
			timing.stageMu.Lock()
			timing.stages[current] += now - start
			timing.StageMillis[current] = timing.stages[current].Milliseconds()
			timing.stageMu.Unlock()
		}
		current, start = next, now
	}
}

type verifiedLayoutsKey struct{}

type siteCheckStats struct {
	failures int
	elapsed  time.Duration
	// lastSuccess 是最近一次完成整星实摆的工时，不累计命中缓存或失败候选的时间。
	lastSuccess time.Duration
	// lastFleetFailure 只记录完整实摆确认机位超限的单次工时，用于安排后续分流工地的并行复核。
	lastFleetFailure time.Duration
	// interruptedFleet 只标记因同批另一笔退件而中止的首验工地。收到本星完整回执后清除。
	interruptedFleet bool
	// hadMeasuredShortfall 仅用于换档时选取供电首批，不跨合同复用负荷值。
	hadMeasuredShortfall bool
	// powerStops 仅计连续因别处欠电而中止的试排，不能用作本星负荷或运力证据。
	powerStops int
	// sourceStop 仅供下一批复核识别同时被矿源退件打断的工地，不保存中止时的负荷值。
	sourceStop *SourcePlacementError
	// unplacedFactory 记录最近一次实摆的制造落位失败。下一次完成的实摆覆盖它，中止不改变记录。
	unplacedFactory bool
	// fleetAfterRebuild 仅标记未曾通过的厂区从落位失败转为实装机位退件的这一轮。
	fleetAfterRebuild bool
	// powerFailures 职责：保留最近两份矿源星实装缺电回执；使用：同一任务内交替修复；边界：每次按完整施工输入匹配。
	powerFailures [2]siteLayoutFailure
	// deferredFleet 仅供有完整后备的首轮调整分工，不能让后备跳过原图的其它矿路和制造形状。
	deferredFleet [4]*siteLayoutFailure
	// fleetBlock 保存上轮实测超额且能对应到制造块的单货峰值，只为本星推荐拆分尺寸。
	fleetBlock *fleetBlockHint
}

// siteLayoutFailure 职责：绑定实装退件与实际传入的合同；使用：逐星重复核验；边界：不能作为成功回执发布。
type siteLayoutFailure struct {
	input PlanetPlan
	err   error
}

func (s siteCheckStats) failureRate() float64 {
	return float64(s.failures) / (1 + s.elapsed.Seconds())
}

type siteCheckStatsKey struct{}

type verifiedLayout struct {
	site   PlanetPlan
	actual PlanetActual
}

// preferCandidate 比较含异星采矿或交付的方案，按玩家所选偏好排列同样可行的分工。
func preferCandidate(a, b Result, preference string) bool {
	if x, y := rank(a.Status), rank(b.Status); x != y {
		return x < y
	}
	if preference == "" || preference == "construction" {
		if len(a.Planets) != len(b.Planets) {
			return len(a.Planets) < len(b.Planets)
		}
		manufacturing := func(r Result) int {
			count := 0
			for _, site := range r.Planets {
				if site.Plan.MachineCount > 0 {
					count++
				}
			}
			return count
		}
		if first, second := manufacturing(a), manufacturing(b); first != second {
			return first < second
		}
	}
	return a.Score < b.Score
}

// singlePlanetResources 仅以必要条件筛选候选；矿物主题提供种类，精算后才比较可供速率。
func singlePlanetResources(req Request, base quant.Result, site Planet, surveyed bool) bool {
	if !enabled(req.EnableMining, true) {
		return true
	}
	for _, raw := range base.RawInputs {
		if slices.Contains(base.ExternalInputItemIDs, raw.ItemID) || raw.ItemID == 1208 && req.Dyson.Mode != "" {
			continue
		}
		capacity, found := 0.0, false
		for _, resource := range site.Resources {
			if resource.ItemID != raw.ItemID || resource.Kind == "orbital" {
				continue
			}
			found = true
			rate, _, _ := resourceCapacity(req, resource, raw.RatePerMinute)
			capacity += rate
		}
		if !found && (surveyed || len(site.Resources) > 0) ||
			surveyed && raw.RatePerMinute-capacity > quant.FlowTolerance(raw.RatePerMinute, capacity) {
			return false
		}
	}
	return true
}

// singlePlanetRequest 将能源与接收设施限定到本星；固定的异星交付或充电不能被改成自动选址。
func singlePlanetRequest(req Request, base quant.Result, id int64) (Request, bool) {
	for index, target := range req.Quant.Targets {
		if to := req.deliveryPlanet(index, target.ItemID); to != 0 && to != id {
			return req, false
		}
	}
	choice := req.energyChoice(id)
	if req.EnablePower && choice.Mode == "fixed" && choice.FacilityID == 2209 {
		return req, false
	}
	if enabled(req.EnableStorage, true) && !req.EnablePower && len(base.Leftovers) > 0 && req.StoragePlanetID != 0 && req.StoragePlanetID != id {
		return req, false
	}
	local := expansionReferences(req, map[int64]bool{id: true})
	status, _ := photonPrecondition(local, base)
	return local, status == ""
}

// singlePlanetDelivery 检查本星合同是否结清，保留玩家明确允许的来料、供能与副产处理条件。
func singlePlanetDelivery(req Request, item Result, id int64) bool {
	if item.Status != "ready" && item.Status != "conditional" || len(item.Planets) != 1 || item.Planets[0].PlanetID != id || len(item.Routes) != 0 {
		return false
	}
	if !respectsExplicitStorage(req, item) {
		return false
	}
	for _, external := range item.External {
		switch external.Kind {
		case "declared-input", "grid-power", "solar-conditions", "charging-peak", "surplus-removal":
		case "fuel-input":
			if req.EnableFuel {
				return false
			}
		case "mining-disabled":
			if enabled(req.EnableMining, true) {
				return false
			}
		default:
			return false
		}
	}
	return true
}
