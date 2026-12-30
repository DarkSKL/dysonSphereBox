package build

// 文件职责：在真实原生纬度内以最小端点改动修正参考分拣器。
// 使用：高纬补电前；边界：机器与带路固定，货物取放位置不变，仍核验真实跨度、角度及动态盒。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
)

// nativeInserterTrial 职责：仅保存一根臂试算时会变化的端点，以及排序使用的位移平方。
// 使用：原生槽位校正完成后枚举。边界：连接、槽号、俯仰和参数始终来自本臂同一份原始记录。
type nativeInserterTrial struct {
	nativeInserterEndpoints
	distance float64
}

// rankNativeInserterTrials 职责：按候选带端相对初始位置的位移做一次稳定排序。
// 使用：每个候选只计算一次原距离表达式。边界：先做单精度坐标相减，等距候选保持枚举次序。
func rankNativeInserterTrials(trials []nativeInserterTrial, base nativeInserterTrial, output bool) {
	for i := range trials {
		p, q := trials[i].first, base.first
		if output {
			p, q = trials[i].second, base.second
		}
		trials[i].distance = math.Pow(float64(p.X-q.X), 2) + math.Pow(float64(p.Y-q.Y), 2) + math.Pow(float64(p.Z-q.Z), 2)
	}
	sort.SliceStable(trials, func(i, j int) bool { return trials[i].distance < trials[j].distance })
}

// fitNativeInserterEndpoints 职责：为每根参考臂选择最小可建端点修正；使用：原生候选；边界：不扩大碰撞容差、不提升设备能力，整厂校验失败由调用方回滚。
func (b *builder) fitNativeInserterEndpoints(ctx context.Context, encoding *surfaceEncoding, records []blueprint.Building) (int, error) {
	ctx = withNativeInserterSurfaceCache(ctx, encoding)
	domains, partial, err := b.collectNativeInserterDomains(ctx, encoding, records, true)
	if err != nil {
		return 0, err
	}
	if partial {
		// 完整域来自现有缓存或正常枚举，也须取其排序后的首选，所有动态盒共同核验。
		rankNativeInserterDomains(records, domains)
		fits, err := nativeInserterPreferredFits(ctx, domains)
		if err != nil {
			return 0, err
		}
		if fits {
			return b.applyNativeInserterChoices(records, domains, make([]int, len(domains))), nil
		}
		// 任一首选冲突便恢复所有臂的完整候选和原有排序，避免先处理的臂占用其它臂的唯一解。
		domains, _, err = b.collectNativeInserterDomains(ctx, encoding, records, false)
		if err != nil {
			return 0, err
		}
	}
	return b.chooseNativeInserterEndpoints(ctx, records, domains)
}

// nativeInserterSeed 职责：按完整域相同的边界、真实跨度和动态盒规则预检最小位移候选。
// 使用：一端接带且另一端的槽位已经固定。边界：不改坐标、参数或碰撞阈值，任何不确定情况仍走逐项枚举。
func nativeInserterSeed(ctx context.Context, encoding *surfaceEncoding, local [3]blueprint.Building, maxX, maxY float32, spans map[int32]int32) (nativeInserterChoice, bool) {
	arm := &local[0]
	if len(arm.Parameters) == 0 {
		return nativeInserterChoice{}, false
	}
	for _, p := range [2]blueprint.Point{arm.LocalOffset, arm.LocalOffset2} {
		if !(p.X >= 0 && p.Y >= 0 && p.X <= maxX && p.Y <= maxY) {
			return nativeInserterChoice{}, false
		}
	}
	delete(spans, arm.Index)
	boxes, err := encoding.surfaceInserterBoxesMeasured(ctx, local[:], spans)
	span, valid := spans[arm.Index]
	if err != nil || !valid || span > arm.Parameters[0] {
		return nativeInserterChoice{}, false
	}
	return nativeInserterChoice{endpoints: nativeInserterEndpoints{arm.LocalOffset, arm.LocalOffset2, arm.Yaw, arm.Yaw2}, span: span, boxes: boxes}, true
}

// collectNativeInserterDomains 职责：为每根臂构造待联合校验的候选域，报告是否有域仅含首选。
// 使用：首轮优先验证已达到代价下界的几何，完整轮恢复全部变体。边界：不提交记录，只有完整域可共享。
// 逻辑流：1. 按原型固定槽口 => 2. 预检首选或枚举端点 => 3. 测量动态盒和真实跨度 => 4. 只缓存完整域。
func (b *builder) collectNativeInserterDomains(ctx context.Context, encoding *surfaceEncoding, records []blueprint.Building, tryPreferred bool) ([]nativeInserterDomain, bool, error) {
	partial := false

	cache := nativeInserterCacheFromContext(ctx, encoding)
	totalArms := 0
	for _, arm := range b.all {
		if arm.record.ItemID >= 2011 && arm.record.ItemID <= 2014 {
			totalArms++
		}
	}
	progress := newNativeInserterProgress(ctx, "native-inserter-domains", "正在校验分拣器端点候选", totalArms)
	world, err := encoding.surfaceWorldPositions(records)
	if err != nil {
		return nil, false, err
	}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return nil, false, err
	}
	indices := make(map[int32]int, len(records))
	for i, r := range records {
		indices[r.Index] = i
	}
	domains := make([]nativeInserterDomain, 0, totalArms)
	maxX, maxY := encoding.entityBounds()
	var candidates []nativeInserterTrial
	var choices []nativeInserterChoice
	heights := []float32{0, -.01, .01, -.02, .02, -.04, .04, -.08, .08, -.12, .12, -.16, .16, -.24, .24, -.32, .32}
	if !encoding.rootCoordinates {
		heights = heights[:9]
	}
	seen := make(map[nativeInserterEndpoints]bool)
	spans := make(map[int32]int32, 1)
	memo := nativeDomainMemoFrom(ctx, encoding)
	domainCalls, domainHits := 0, 0
	defer func() {
		if domainCalls > 0 {
			recordCandidatePlans(ctx, "native-inserter-domain", domainCalls, domainCalls-domainHits, 0)
		}
	}()
	for i, arm := range b.all {
		if arm.record.ItemID < 2011 || arm.record.ItemID > 2014 {
			continue
		}
		progress.report(len(domains), false)
		r := records[i]

		input, ok1 := indices[r.InputObjIdx]
		output, ok2 := indices[r.OutputObjIdx]
		if !ok1 || !ok2 {
			return nil, false, fmt.Errorf("分拣器%d缺少原生连接宿主", r.Index)
		}
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		short := b.usesRadialFlyStorageArm(arm)
		var memoKey nativeInserterDomainKey
		cacheable := false
		memoBounds := nativeInserterDomainBounds{x: maxX, y: maxY}
		if memo != nil {
			memoKey, cacheable = makeNativeInserterDomainKey(encoding, r, records[input], records[output], arm.densityCargo.enabled, short)
			if cacheable {
				domainCalls++
				if choices := memo.load(memoKey, maxX, maxY); choices != nil {
					domainHits++
					domains = append(domains, nativeInserterDomain{index: i, choices: choices})
					continue
				}
			}
		}
		if encoding.rootCoordinates {
			// 跨子环记录直接使用真实机器槽位，避免游戏再把旧切平面端点的横向误差加到带端。
			for end, host := range []int{input, output} {
				if surfaceIsBelt(records[host].ItemID) || records[host].ItemID == 2101 {
					continue
				}
				slot := int(r.InputFromSlot)
				point := &r.LocalOffset
				if end == 1 {
					slot = int(r.OutputToSlot)
					point = &r.LocalOffset2
				}
				slotPose, valid, err := catalog.InserterSlot(records[host].ItemID, records[host].ModelIndex, slot)
				if err != nil {
					return nil, false, err
				}
				if !valid {
					return nil, false, fmt.Errorf("分拣器%d缺少原生机器槽位", r.Index)
				}
				base, err := encoding.recordPose(world[host], records[host].Yaw, 0, 0)
				if err != nil {
					return nil, false, err
				}
				port := surfaceSlotPose(base, slotPose, end == 1)
				local := nativeSingleAreaPoint(encoding, port.position, float64(point.X))
				*point = blueprint.Point{X: float32(local.x), Y: float32(local.y), Z: float32((math.Sqrt(port.position.Dot(port.position)) - 200.2) / 1.3333333)}
			}
		}
		seed := nativeInserterTrial{nativeInserterEndpoints: nativeInserterEndpoints{r.LocalOffset, r.LocalOffset2, r.Yaw, r.Yaw2}}
		candidates = append(candidates[:0], seed)
		inputBelt, outputBelt := surfaceIsBelt(records[input].ItemID), surfaceIsBelt(records[output].ItemID)
		// 真实槽已固定，后续只可能调整带端或朝向。原带端位移为零、跨度不增加时，
		// 该候选一定是原稳定排序的首项。不得把单个首项写进完整候选域缓存。
		if tryPreferred && inputBelt != outputBelt {
			if preferred, ok := nativeInserterSeed(ctx, encoding, [3]blueprint.Building{r, records[input], records[output]}, maxX, maxY, spans); ok {
				partial = true
				domains = append(domains, nativeInserterDomain{index: i, choices: []nativeInserterChoice{preferred}})
				continue
			}
		}
		if encoding.rootCoordinates && inputBelt && outputBelt {
			candidate, err := cache.nativeBeltEndHeading(r, true, true)
			if err != nil {
				return nil, false, err
			}
			aligned := seed
			aligned.yaw, aligned.yaw2 = candidate.Yaw, candidate.Yaw2
			candidates = append(candidates, aligned)
		}
		// 普通机器长臂保留实际带节点及货物offset，只调整动画带端在本格内的纵向落点。
		// 端口校正、跨度和真实货物链随后完整复验，不能把改变span当作增加能力。
		if !arm.densityCargo.enabled && (records[input].RecipeID > 0 && surfaceIsBelt(records[output].ItemID) || records[output].RecipeID > 0 && surfaceIsBelt(records[input].ItemID)) {
			isOutput := records[input].RecipeID > 0
			p, q := r.LocalOffset, r.LocalOffset2
			if isOutput {
				p, q = q, p
			}
			dx, dy := float64(q.X-p.X), float64(q.Y-p.Y)
			length := math.Hypot(dx, dy)
			if length > 0 {
				for _, step := range []float64{.025, -.025, .05, -.05, .1, -.1, .2, -.2, .3, -.3, .4, -.4, .5, -.5} {
					candidate := seed
					endpoint := &candidate.first
					if isOutput {
						endpoint = &candidate.second
					}
					endpoint.X += float32(dx / length * step)
					endpoint.Y += float32(dy / length * step)
					candidates = append(candidates, candidate)
				}
			}
		}
		if arm.densityCargo.enabled || encoding.rootCoordinates && inputBelt != outputBelt {
			outputToBelt := surfaceIsBelt(records[output].ItemID)
			host, slot, endpoint := output, int(r.OutputToSlot), r.LocalOffset
			if outputToBelt {
				host, slot, endpoint = input, int(r.InputFromSlot), r.LocalOffset2
			}
			slotPose, valid, err := catalog.InserterSlot(records[host].ItemID, records[host].ModelIndex, slot)
			if err != nil {
				return nil, false, err
			}
			if !valid {
				return nil, false, fmt.Errorf("分拣器%d槽位无效", r.Index)
			}
			base, err := encoding.recordPose(world[host], records[host].Yaw, 0, 0)
			if err != nil {
				return nil, false, err
			}
			port := surfaceSlotPose(base, slotPose, !outputToBelt)
			north, err := encoding.recordPose(world[host], 0, 0, 0)
			if err != nil {
				return nil, false, err
			}
			point := nativeSingleAreaPoint(encoding, port.position, float64(endpoint.X))
			delta := blueprint.Point{}
			if math.Abs(port.axes[2].Dot(north.axes[2])) >= math.Abs(port.axes[2].Dot(north.axes[0])) {
				delta.X = float32(point.x) - endpoint.X
			} else {
				delta.Y = float32(point.y) - endpoint.Y
			}
			fractions := []float32{0, .1, .25, .5, .75, 1}
			if short {
				// 配送箱必须抓放到既有带节点，原生姿态只可在该带端的径向上调整。
				fractions = fractions[:1]
			}
			for _, fraction := range fractions {
				for _, dz := range heights {
					candidate := seed
					p := &candidate.first
					if outputToBelt {
						p = &candidate.second
					}
					p.X += delta.X * fraction
					p.Y += delta.Y * fraction
					p.Z += dz
					if cacheable {
						memoBounds.observe(*p)
					}
					if p.X < 0 || p.Y < 0 || p.X > maxX || p.Y > maxY {
						continue
					}
					candidates = append(candidates, candidate)
				}
			}
			rankNativeInserterTrials(candidates, seed, outputToBelt)
		}
		var last error
		// 临时选择表由同一轮枚举串行复用，结束时只复制实际有效的候选，排序仍由各臂独占。
		choices = choices[:0]
		clear(seen)
		local := [3]blueprint.Building{r, records[input], records[output]}
		inspect := func(candidate blueprint.Building) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			inside := true
			for _, point := range []blueprint.Point{candidate.LocalOffset, candidate.LocalOffset2} {
				if cacheable {
					memoBounds.observe(point)
				}
				inside = inside && point.X >= 0 && point.Y >= 0 && point.X <= maxX && point.Y <= maxY
			}
			if !inside {
				last = &blueprint.Error{Code: "GEN_E_SURFACE_CAPACITY", Message: "分拣器端点修正超出所选原生区域"}
				return nil
			}
			// 同一臂的候选仅端点与朝向不同；已通过检查的相同输入沿用原首个候选。
			key := nativeInserterEndpoints{candidate.LocalOffset, candidate.LocalOffset2, candidate.Yaw, candidate.Yaw2}
			if seen[key] {
				return nil
			}
			delete(spans, candidate.Index)
			local[0] = candidate
			boxes, err := encoding.surfaceInserterBoxesMeasured(ctx, local[:], spans)
			if err != nil {
				last = err
				return nil
			}
			if len(candidate.Parameters) == 0 {
				last = fmt.Errorf("分拣器%d缺少跨度参数", candidate.Index)
				return nil
			}
			choices = append(choices, nativeInserterChoice{endpoints: key, span: spans[candidate.Index], boxes: boxes})
			seen[key] = true
			return nil
		}
		inspectVariants := func(trial nativeInserterTrial) error {
			candidate := r
			candidate.LocalOffset, candidate.LocalOffset2 = trial.first, trial.second
			candidate.Yaw, candidate.Yaw2 = trial.yaw, trial.yaw2
			if err := inspect(candidate); err != nil {
				return err
			}
			if encoding.rootCoordinates && inputBelt != outputBelt {
				aligned, err := cache.nativeBeltEndHeading(candidate, inputBelt, outputBelt)
				if err != nil {
					return err
				}
				return inspect(aligned)
			}
			return nil
		}
		for _, candidate := range candidates {
			if err := inspectVariants(candidate); err != nil {
				return nil, false, err
			}
		}
		if len(choices) == 0 && encoding.rootCoordinates && (inputBelt != outputBelt) {
			second := surfaceIsBelt(records[output].ItemID)
			yaw := r.Yaw
			if second {
				yaw = r.Yaw2
			}
			angle := float64(yaw) * math.Pi / 180
			for _, step := range []float64{.05, -.05, .1, -.1, .2, -.2, .35, -.35, .5, -.5} {
				for _, candidate := range candidates {
					p := &candidate.first
					if second {
						p = &candidate.second
					}
					p.X += float32(math.Sin(angle) * step)
					p.Y += float32(math.Cos(angle) * step)
					if err := inspectVariants(candidate); err != nil {
						return nil, false, err
					}
				}
				if len(choices) > 0 {
					break
				}
			}
		}
		if len(choices) == 0 {
			return nil, false, fmt.Errorf("原生端口 %d（宿主 %d→%d，端点 %v→%v，格距 %.3f）：%w", r.Index, records[input].ItemID, records[output].ItemID, r.LocalOffset, r.LocalOffset2, arm.nativeUnitScale, last)
		}
		if cacheable && ctx.Err() == nil {
			memo.store(memoKey, choices, memoBounds)
		}
		domains = append(domains, nativeInserterDomain{index: i, choices: slices.Clone(choices)})
	}
	progress.report(totalArms, true)
	return domains, partial, nil
}
