package industryplan

// 文件职责：把实测的单塔机位超额对应到同星制造块，优先尝试分塔。
// 使用：可选加工尚可降档的分散工地重验。边界：只改变分块候选，原合同及其完整核验保留。

import (
	"context"
	"errors"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// fleetBlockHint 职责：保存超限方向、预计单塔可承担量及相符的制造块。
// 使用：燃料重报价后按块身份寻找原工序。边界：不留存整星施工输入或图纸。
type fleetBlockHint struct {
	item         int
	peak, target float64          // 峰值按供正需负记录，目标为原塔按独占机位试算的绝对速率。
	blocks       []string         // 同配方同流量的块无法从塔号区分，均可尝试分塔。
	shared       []LocalFleetFlow // 共塔试拆须在重报价后仍能对应到同一工序的全部已测收发。
	measuredPort bool             // 主货有实际制造带口与本地周转量对应，允许在整块与保守预估之间试摆。
	rejected     []fleetSplitSize // 相邻退件中未能解围的一组试排尺寸，不能用于排除原合同。
}

// fleetSplitSize 职责：记录上次尝试的制造块和尺寸。使用：比较相邻两轮的试排建议。
// 边界：工序、设备数、一般航程分组或实测分组变化时仍允许尝试。
type fleetSplitSize struct {
	block                   string
	machines, normal, trial int
}

// fleetSplitFeedback 职责：在真实施工退件中携带下一次试摆提示。使用：补电后恢复拆分或排除重复建议。
// 边界：原错误类型和内容继续用于分工修复，提示不充当通过回执。
type fleetSplitFeedback struct {
	cause error
	next  *fleetBlockHint
}

// Error 保留真实施工诊断，不把候选分组写成实际能力。
func (f *fleetSplitFeedback) Error() string { return f.cause.Error() }

// Unwrap 供现有补电及运力分流流程识别原始退件。
func (f *fleetSplitFeedback) Unwrap() error { return f.cause }

// sharedFleetRate 职责：在单项没有超限时，估算同一整块收发等比例缩小后的可用速率。
// 使用：只接收真实共塔的双向带口。边界：排除中继、单项独立超额、重复槽和缺少主货证据的退件。
func (e *LocalFleetError) sharedFleetRate() (float64, float64) {
	available := float64(e.Capacity-1) - e.FixedLoad
	if len(e.TowerFlows) == 0 || e.RelayItem != 0 || e.Capacity <= 1 || e.Required <= e.Capacity ||
		!finite(e.FixedLoad) || e.FixedLoad < 0 || available <= 0 ||
		e.PeakInput < 0 || e.PeakOutput < 0 || (e.PeakInput > 0) == (e.PeakOutput > 0) {
		return 0, 0
	}
	peak := e.PeakOutput - e.PeakInput
	var load float64
	var matched, input, output bool
	for i, flow := range e.TowerFlows {
		if flow.ItemID <= 0 || !finite(flow.Rate) || flow.Rate == 0 ||
			!finite(flow.Load) || flow.Load <= 0 || flow.Load > float64(e.Capacity-1) {
			return 0, 0
		}
		for _, prior := range e.TowerFlows[:i] {
			if prior.ItemID == flow.ItemID {
				return 0, 0
			}
		}
		if flow.ItemID == e.ItemID {
			matched = flow.Rate == peak && flow.Load == e.PeakLoad
		}
		input = input || flow.Rate < 0
		output = output || flow.Rate > 0
		load += flow.Load
	}
	// 独立补给也会和单向带口争用机位。只有全部占机量可回算时才用剩余机位试拆。
	if !matched || e.FixedLoad == 0 && (!input || !output) || math.Ceil(load+e.FixedLoad)+1 != float64(e.Required) {
		return 0, 0
	}
	return peak, math.Abs(peak) * (available / load)
}

// matchesSharedFlows 职责：逐项比对同一制造块的带口净量。使用：首轮匹配及燃料重报价后的等比例复查。
// 边界：不同工序的收发不能相加，单项已有证据时仍沿用原规则。
func (h *fleetBlockHint) matchesSharedFlows(line quant.Production, scale float64) bool {
	for _, flow := range h.shared {
		rate := recipeItemRate(line.Outputs, flow.ItemID) - recipeItemRate(line.Inputs, flow.ItemID)
		expect := flow.Rate * scale
		if !finite(rate) || !finite(expect) || math.Abs(rate-expect) > quant.FlowTolerance(rate, expect) {
			return false
		}
	}
	return true
}

// measuredFleetBlock 职责：优先采用单货已超额的带口，其次核对共塔的整块收发。
// 使用：只匹配当时制造块的净流。边界：跳过中继、方向不明及不具备拆分能力的合同。
func measuredFleetBlock(site PlanetPlan, cause error) *fleetBlockHint {
	var feedback *fleetSplitFeedback
	if errors.As(cause, &feedback) {
		return feedback.next
	}
	var fleet *LocalFleetError
	if len(site.BlockIDs) == 0 || len(site.BlockIDs) != len(site.Plan.Productions) ||
		!errors.As(cause, &fleet) || fleet.RelayItem == fleet.ItemID {
		return nil
	}
	peak, target := fleet.peakRate()
	var shared []LocalFleetFlow
	if peak != 0 && fleet.FixedLoad > 0 && fleet.FixedLoad < float64(fleet.Capacity-1) {
		// 单货独立超额时只保留该货的缩放依据，另扣随塔保留的固定负荷。
		target *= (float64(fleet.Capacity-1) - fleet.FixedLoad) / float64(fleet.Capacity-1)
	}
	if peak == 0 {
		peak, target = fleet.sharedFleetRate()
		shared = fleet.TowerFlows
	}
	if peak == 0 || target <= 0 {
		return nil
	}
	// 提示跨重报价留存。退件中的共塔明细仍属于本次施工，不能随下一次实测一起改写。
	hint := &fleetBlockHint{item: fleet.ItemID, peak: peak, target: target, shared: slices.Clone(shared)}
	hint.measuredPort = fleet.RelayItem == 0 && slices.ContainsFunc(fleet.TowerFlows, func(flow LocalFleetFlow) bool {
		return flow.ItemID == fleet.ItemID && flow.Rate == peak && flow.Load == fleet.PeakLoad
	})
	for i, line := range site.Plan.Productions {
		rate := recipeItemRate(line.Outputs, hint.item) - recipeItemRate(line.Inputs, hint.item)
		if line.Capacity != nil && line.MachineCount > 1 && site.BlockIDs[i] != "" &&
			finite(rate) && math.Abs(rate-peak) <= quant.FlowTolerance(rate, peak) && hint.matchesSharedFlows(line, 1) {
			hint.blocks = append(hint.blocks, site.BlockIDs[i])
		}
	}
	if len(hint.blocks) == 0 {
		return nil
	}
	return hint
}

// fleetSplitKey 职责：隔离当前施工回调的拆分提示。使用：随本星核验上下文传递。边界：完整后备无提示。
type fleetSplitKey struct{}

// fleetSplitAttempt 职责：记录当前工位是否实际采用新尺寸。使用：决定是否需要恢复原图。边界：每次核验独享。
type fleetSplitAttempt struct {
	hint     *fleetBlockHint
	used     bool
	proposal []fleetSplitSize
}

// ApplyMeasuredFleetSplit 职责：对上轮仍超额的带口尝试更小的独立工区。
// 使用：在通常的机位预判后调用，sizes 为本次试摆私有映射。边界：只调整同块同向仍超目标的尺寸，保留原设备总数。
func ApplyMeasuredFleetSplit(ctx context.Context, site PlanetPlan, sizes map[int]int) map[int]int {
	trial, _ := ctx.Value(fleetSplitKey{}).(*fleetSplitAttempt)
	if trial == nil || len(site.BlockIDs) != len(site.Plan.Productions) {
		return sizes
	}
	hint := trial.hint
	var proposal []fleetSplitSize
	var indices []int
	for i, id := range site.BlockIDs {
		line := site.Plan.Productions[i]
		rate, ok := hint.matchedRate(id, line)
		if !ok {
			continue
		}
		n := line.MachineCount
		for n > 1 && math.Abs(rate)*float64(n) > hint.target*float64(line.MachineCount) {
			n = (n + 1) / 2
		}
		// 实接带口支持按实际航程尝试中间尺寸，避免最远航程的保守拆分额外占用塔位。
		if n >= line.MachineCount || sizes[i] == n || !hint.measuredPort && sizes[i] > 0 && sizes[i] < n {
			continue
		}
		proposal = append(proposal, fleetSplitSize{id, line.MachineCount, sizes[i], n})
		indices = append(indices, i)
	}
	if len(proposal) == 0 {
		return sizes
	}
	trial.proposal = proposal
	if slices.Equal(proposal, hint.rejected) {
		return sizes
	}
	if sizes == nil {
		sizes = make(map[int]int)
	}
	for i, size := range proposal {
		sizes[indices[i]] = size.trial
	}
	trial.used = true
	return sizes
}

// retryMeasuredFleetBlocks 职责：在同星合同重验时先试按实测机位分塔，再恢复原施工。
// 使用：工批独立核验，统计表在全部工位收回后才更新。边界：只有明确保存原合同后备时才先补电，取消不重试。
// 逻辑流：1. 按实测带口试拆 => 2. 仅实装缺电时原星试补 => 3. 其余失败恢复原图，保留重复无效尺寸。
func retryMeasuredFleetBlocks(validate Validator, checks map[int64]siteCheckStats) Validator {
	return func(ctx context.Context, site PlanetPlan) (PlanetActual, error) {
		hint := checks[site.PlanetID].fleetBlock
		if hint == nil || !site.CanRelocate || site.SinglePlanet || site.RetryFactoryTemplates {
			return validate(ctx, site)
		}
		if a, err, handled := hint.separateMeasuredFreight(ctx, site, validate); handled {
			return a, err
		}
		trial := &fleetSplitAttempt{hint: hint}
		actual, err := validate(context.WithValue(ctx, fleetSplitKey{}, trial), site)
		if ctx.Err() != nil || len(trial.proposal) == 0 || err == nil && verifyPorts(site, actual) == nil {
			return actual, err
		}
		if trial.used {
			// 派机已核验、只欠电的制造布局可交给原有补电分支。原合同由完整实测后备恢复。
			if power := measuredEarlyLoad(err); power != nil && site.Power != nil &&
				power.RequiredMW > site.Power.PowerMW+site.Power.ExternalGridMW+1e-6 && IsDeferredLayoutPower(err) {
				if review, _ := ctx.Value(measuredPowerReviewKey{}).(*measuredPowerReview); review != nil && review.deferred.Load() {
					return actual, &fleetSplitFeedback{cause: err, next: hint}
				}
			}
			actual, err = validate(ctx, site)
		}
		// 只排除相邻同星同向退件中的原样试拆。原尺寸照常完整核验，不缓存失败结论。
		if hint.measuredPort && ctx.Err() == nil && overCapacityLocalFleet(err) {
			if next := measuredFleetBlock(site, err); next != nil && next.item == hint.item && next.peak*hint.peak > 0 {
				next.rejected = trial.proposal
				return actual, &fleetSplitFeedback{cause: err, next: next}
			}
		}
		return actual, err
	}
}

// AccumulateFleetSplits 职责：合并同一次实装中不同制造布局的实测带口退件，供整星重新装配一次。
// 使用：在小工区与整块都可能超限时，按同一份工序合同记录需要试拆的行。
// 边界：不采纳推算的矿路、缺带口的货槽或取消回执。不修改原合同，不将建议尺寸作为运力证明。
func AccumulateFleetSplits(ctx context.Context, site PlanetPlan, cause error, sizes map[int]int) map[int]int {
	if cause == nil || ctx.Err() != nil || errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
		return sizes
	}
	hint := measuredFleetBlock(site, cause)
	if hint == nil || !hint.measuredPort {
		return sizes
	}
	trial := &fleetSplitAttempt{hint: hint}
	for index, count := range ApplyMeasuredFleetSplit(context.WithValue(ctx, fleetSplitKey{}, trial), site, nil) {
		if sizes == nil {
			sizes = make(map[int]int)
		}
		if prior := sizes[index]; prior == 0 || count < prior {
			sizes[index] = count
		}
	}
	return sizes
}
