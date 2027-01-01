package industryplan

// 文件职责：在同一订单的副产物试算间传递矿区实测修复。
// 使用：多星分工首次派工前。边界：旧限量仅改变试算顺序，不充当新合同的可行性或降档证据。

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// byproductSources 只记录矿区预检通过时的分配约束。使用：下一档优先重算。
// 边界：不携带上一档的制造分工、燃料、电力或运输限制。
type byproductSources struct {
	center   int64
	limits   map[resourceSite]float64
	excluded map[resourceSite]bool
	steps    []sourceLimitStep
}

// sourceLimitStep 职责：记录预检首错和实际采用的限量。使用：新档按顺序分段重算。
// 边界：零值表示该次无可接矿量，不能据此判定其他分工的矿区不可用。
type sourceLimitStep struct {
	key       resourceSite
	available float64
}

// recordSourceStep 职责：仅记录实际入选的单矿口限量。使用：首批预检通过前。
// 边界：合并退件、非矿源修复与旧档限量不作为按顺序退回的证据。
func (t *byproductTrial) recordSourceStep(p assignment, id int64, cause error) {
	if t == nil || t.last || t.passedSources != nil || p.retainedWorksites {
		return
	}
	var source *SourcePlacementError
	if !errors.As(cause, &source) || source.ItemID <= 0 || !finite(source.AvailableRatePerMinute) || source.AvailableRatePerMinute < 0 {
		return
	}
	key := resourceSite{id, source.ItemID}
	if source.AvailableRatePerMinute == 0 && p.excludedSources[key] ||
		source.AvailableRatePerMinute > 0 && !p.excludedSources[key] && p.sourceLimits[key] == source.AvailableRatePerMinute {
		t.sourceSteps = append(t.sourceSteps, sourceLimitStep{key, source.AvailableRatePerMinute})
	}
}

// constraints 职责：按本轮记录还原到指定退件之前。使用：核对记录完整性和分段预检。
// 边界：各次报价独立持有映射，新需求不沿用旧制造分工或运力记录。
func (s *byproductSources) constraints(n int) (map[resourceSite]float64, map[resourceSite]bool) {
	limits := make(map[resourceSite]float64)
	excluded := make(map[resourceSite]bool)
	for _, step := range s.steps[:n] {
		if step.available == 0 {
			excluded[step.key] = true
		} else {
			limits[step.key] = step.available
		}
	}
	return limits, excluded
}

// rememberSources 在采集预检首次通过时复制已修复的矿口；首次分工无需修复时不再采纳后续运力分流的限量。
func (t *byproductTrial) rememberSources(p assignment) {
	if t == nil || t.last || t.passedSources != nil || p.retainedWorksites {
		return
	}
	s := &byproductSources{center: p.center, limits: maps.Clone(p.sourceLimits), excluded: maps.Clone(p.excludedSources), steps: t.sourceSteps}
	if limits, excluded := s.constraints(len(s.steps)); !maps.Equal(limits, s.limits) || !maps.Equal(excluded, s.excluded) {
		s.steps = nil
	}
	t.sourceSteps = nil
	t.passedSources = s
}

// surveySourceReplay 职责：在本档试算的矿量和供电上重新勘查。使用：完整重放和分段核对共用。
// 边界：不签发施工回执；调用方须另按完整分工验证。
func surveySourceReplay(ctx context.Context, world World, p assignment, next Result) (int64, error) {
	sites := slices.Clone(next.Planets)
	for i := range sites {
		sites[i].CanRelocate = p.fullSearch[sites[i].PlanetID] == quickFactorySearch
	}
	return surveySourceSites(ctx, sites, world)
}

// matches 职责：用新需求核对下一矿口的真实缺口。使用：重算各段后仅比较原顺序首错。
// 边界：实接量发生变化、需求已降至上限内、其它工地先退件或预检通过时，不继续追加旧限制。
func (step sourceLimitStep) matches(ctx context.Context, world World, p assignment, book Result) bool {
	var required float64
	for _, site := range book.Planets {
		if site.PlanetID == step.key.planetID {
			for _, mine := range site.Mines {
				if mine.ItemID == step.key.itemID {
					required += mine.RatePerMinute
				}
			}
		}
	}
	if !finite(required) || required <= step.available+quant.FlowTolerance(required, step.available) {
		return false
	}
	id, err := surveySourceReplay(ctx, world, p, book)
	var source *SourcePlacementError
	return ctx.Err() == nil && id == step.key.planetID && errors.As(err, &source) && source.ItemID == step.key.itemID &&
		source.AvailableRatePerMinute == step.available
}

// replaySources 在同一交付中心复用已复核的矿口前缀，最后一段按本档缺口重算。
// 使用：当前档已完成普通初选。边界：限矿可能改变选星，失败的试探不污染原分工及已选勘查范围。
func (t *byproductTrial) replaySources(ctx context.Context, current evaluated, world World, planets map[int64]Planet,
	price func(assignment, map[int64]Planet) Result) (evaluated, bool) {
	// 末档运力退件不再触发 shouldRetune，无法及时退回同档原分工。直接按新需求选矿，
	// 相同矿区仍由施工层复用实测回执，避免旧限量改变后续的分厂和供电。
	if t == nil || t.last || t.priorSources == nil || current.single || world.CheckSourceSites == nil || ctx.Err() != nil {
		return evaluated{}, false
	}
	prior := t.priorSources
	// 普通逐站修复如果缺少完整顺序，不能把分段核对静默降为整包照搬。批量勘查另有整批凭证。
	if ordered, _ := ctx.Value(orderedSourceSurveyKey{}).(bool); ordered && len(prior.steps) == 0 {
		return evaluated{}, false
	}
	p := current.policy
	if prior.center != p.center || len(prior.limits)+len(prior.excluded) == 0 ||
		len(p.excludedSources)+len(p.sourceLimits) != 0 || p.retainedWorksites {
		return evaluated{}, false
	}
	acceptable := func(next Result) bool {
		return ctx.Err() == nil && len(next.Planets) >= 2 && (next.Status == "ready" || next.Status == "conditional") &&
			rank(next.Status) <= rank(current.result.Status) && retainsByproductOutput(current.result.Plan, next.Plan)
	}
	// 每段只核对边界，分段长度取平方根以平衡询价次数和需要恢复的尾段。
	// 中间报价仅作为同档修复的起点，不作为任何工地通过预检的证明。
	known := maps.Clone(planets)
	if n := len(prior.steps); n > 0 && !BatchSourceSurvey(ctx) {
		if !prior.steps[0].matches(ctx, world, p, current.result) {
			return evaluated{}, false
		}
		width := int(math.Ceil(math.Sqrt(float64(n))))
		for i := width; i < n; i += width {
			trial := p
			trial.sourceLimits, trial.excludedSources = prior.constraints(i)
			quote := price(trial, known)
			if !acceptable(quote) || !prior.steps[i].matches(ctx, world, trial, quote) {
				return evaluated{}, false
			}
			if i+width >= n {
				// 尾段决定缺矿后的补采和分厂。已知本档下一处真实缺口时直接在此继续，
				// 避免先对整套旧限量做一次长时间施工，运力受阻后再重走同样的前缀。
				if trial.searchFingerprint(quote) == current.policy.searchFingerprint(current.result) {
					return evaluated{}, false
				}
				maps.Copy(planets, known)
				t.sourceSteps = slices.Clone(prior.steps[:i])
				return evaluated{result: quote, policy: trial}, true
			}
		}
	}
	p.sourceLimits, p.excludedSources = maps.Clone(prior.limits), maps.Clone(prior.excluded)
	next := price(p, known)
	if !acceptable(next) || p.searchFingerprint(next) == current.policy.searchFingerprint(current.result) {
		return evaluated{}, false
	}
	if _, err := surveySourceReplay(ctx, world, p, next); err != nil || ctx.Err() != nil {
		return evaluated{}, false
	}
	maps.Copy(planets, known)
	return evaluated{result: next, policy: p}, true
}

// sourceTrialKey 只在整批预检回收后记录可复用的矿区，局部供电和缺料退件不能提前授权。
type sourceTrialKey struct{}

// preferCurrentSources 换档后先保留已经接得上的矿区。仅在本档原分工刚通过勘查、
// 新的制造分组再次造成实际缺矿时推迟该分组。推迟的分组仍保留在待验队列中。
func preferCurrentSources(ctx context.Context, world World, candidate evaluated) (int64, bool) {
	id, err := surveySourceReplay(ctx, world, candidate.policy, candidate.result)
	var short *SourcePlacementError
	return id, ctx.Err() == nil && errors.As(err, &short)
}
