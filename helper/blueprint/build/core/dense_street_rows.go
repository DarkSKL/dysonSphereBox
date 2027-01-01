package build

// 文件职责：逐组折排机器并验证带间距。使用：密铺候选按每排容量组数构建街道。边界：只有实际几何验证成功才能接续下一组。

import (
	"context"
	"fmt"
	"math"
	"sort"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// buildDenseStreetRows 职责：按指定容量段数折排连续街道；使用：矩形候选比较；边界：折排间距来自实际机器盒，不使用普通区块外包尺寸。
func (b *builder) buildDenseStreetRows(ctx context.Context, p productionLine, r quant.Recipe, counts []int, perStreet int) (*denseStreet, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = context.WithValue(ctx, denseCollisionKey{}, true)
	foldClearance := .04
	if value, ok := ctx.Value(denseStreetFoldClearanceKey{}).(float64); ok {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < .04 || value > 1 {
			return nil, &blueprint.Error{Code: "GEN_E_DENSITY_STREET_SCOPE", Message: "街道折排净空候选超出已声明范围"}
		}
		foldClearance = value
	}
	if b.policy == nil || b.policy.density != densityDense || !referenceLowRecipe(p, r) || !referenceSingleArmsSufficient(p, r, b.setting.InserterLv) || len(counts) < 1 || p.MachineCount < 2 || perStreet < 1 || perStreet > len(counts) {
		return nil, &blueprint.Error{Code: "GEN_E_DENSITY_STREET_SCOPE", Message: "附件街道需要有效参考容量组、至少两台实际机器，并满足所选分拣器的真实能力"}
	}
	ratesIn, ratesOut, err := machineInserterRates(p, r)
	if err != nil {
		return nil, err
	}
	capacity, err := transport.BeltCapacityRat(b.setting.BeltLv)
	if err != nil {
		return nil, err
	}
	total := 0
	for group, count := range counts {
		if count < 1 || count > 10000 {
			return nil, &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: "街道容量组机器数无效"}
		}
		total += count
		for _, rates := range [][]materialRate{ratesIn, ratesOut} {
			for _, rate := range rates {
				if exact.Cmp(exact.Mul(rate, exact.Int(int64(count))), capacity) > 0 {
					return nil, &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: fmt.Sprintf("街道容量组%d的%.3f/min超过单带%.3f/min", group, exact.Float64(exact.Mul(rate, exact.Int(int64(count)))), exact.Float64(capacity))}
				}
			}
		}
	}
	if total != p.MachineCount {
		return nil, &blueprint.Error{Code: "GEN_E_PLAN_STALE", Message: "街道容量组机器总数与可信计划不一致"}
	}
	work, err := b.newCandidateBuilder()
	if err != nil {
		return nil, err
	}
	// 使用本地副本仅固定参考街道的带方向与附属设施策略，不回查全局注册表，避免生产分派的包初始化环。
	localAdapter := *work.policy
	localAdapter.lineAssembly = lineAssemblyCapabilities{reverseOutputRows: true, writeInputParameters: true}
	work.policy = &localAdapter
	disabled := false
	work.setting.NeedPower = &disabled
	work.owner, work.generationCtx, work.preview = b.owner, ctx, nil
	work.logistics = &LogisticsSummary{}
	work.denseSpatial = true
	pitch, err := referenceLineSpacing(p.MachineType, b.setting.extraSpace(p.MachineType))
	if err != nil {
		return nil, err
	}
	// 两台只读形状探针给出当前模板的两排相位，不把探针实体加入返回库存。
	probe, err := work.newCandidateBuilder()
	if err != nil {
		return nil, err
	}
	probe.owner, probe.generationCtx, probe.denseSpatial = work.owner, ctx, true
	probeLine, err := probe.buildReferenceLowLine(p, r, 2, 1, 0, true)
	if err != nil {
		return nil, err
	}
	basis := vector{probeLine.machines[1].a.x - probeLine.machines[0].a.x, probeLine.machines[1].a.y - probeLine.machines[0].a.y, 0}
	street := &denseStreet{groups: make([]*line, len(counts))}
	order := make([]int, len(counts))
	for i := range order {
		order[i] = i
	}
	// 偶数组先完整填列，奇数组随后交替旋转补齐另一排；容量组身份与台数不变。
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]]%2 < counts[order[j]]%2 })
	if b.policy.mode == 1 && (p.MachineType == 1 || p.MachineType == 2) && probe.usesCapacityPairedTracks(p, r) {
		pairedPitch, err := capacityPairedTrackPitch(p.MachineType, work.setting.extraSpace(p.MachineType))
		if err != nil {
			return nil, err
		}
		if !denseStreetParityFits(counts, order, perStreet, pitch, pairedPitch, probeLine.machines[0].a.x, probeLine.machines[1].a.x) {
			return nil, denseStreetParityError()
		}
	}
	rowCounts := [2]int{}
	extraX := 0.
	baseY := 0.
	for number, group := range order {
		if err := work.checkGeneration("机器街道容量段"); err != nil {
			return nil, err
		}
		l, err := work.buildReferenceLowLine(p, r, counts[group], 1, 0, true)
		if err != nil {
			return nil, err
		}
		for _, entity := range l.all {
			if surfaceIsBelt(entity.record.ItemID) {
				street.beltNodesBefore++
			}
		}
		modules, err := work.detachDenseStreetAccessories(l, group)
		if err != nil {
			return nil, err
		}
		street.accessories = append(street.accessories, modules...)
		if err := work.trimDenseStreetTracks(l); err != nil {
			return nil, fmt.Errorf("街道容量组%d：%w", group, err)
		}
		for _, module := range modules {
			rows := l.inputs
			if !module.input {
				rows = l.outputRows()
			}
			module.core = append([]*placed(nil), rows[module.index]...)
		}
		if number > 0 && number%perStreet == 0 {
			current := map[*placed]bool{}
			for _, entity := range l.all {
				current[entity] = true
			}
			previous := []*placed{}
			for _, entity := range work.all {
				if !current[entity] {
					previous = append(previous, entity)
				}
			}
			_, previousHigh, err := denseStreetMachineYBounds(previous)
			if err != nil {
				return nil, err
			}
			currentLow, _, err := denseStreetMachineYBounds(l.all)
			if err != nil {
				return nil, err
			}
			baseY = previousHigh - currentLow + foldClearance
			rowCounts, extraX = [2]int{}, 0
		}
		rotated := rowCounts[0] > rowCounts[1]
		if rotated {
			rotatePlacedQuarter(l.all, 2)
			shift(l.all, 0, basis.y, 0)
		}
		minimumX := [2]float64{math.Inf(1), math.Inf(1)}
		added := [2]int{}
		for _, machine := range l.machines {
			row := 0
			if math.Abs(machine.a.y-basis.y) < math.Abs(machine.a.y) {
				row = 1
			}
			minimumX[row] = math.Min(minimumX[row], machine.a.x)
			added[row]++
		}
		moveX := math.Inf(1)
		for row := 0; row < 2; row++ {
			if added[row] == 0 {
				continue
			}
			target := float64(rowCounts[row])*pitch + extraX
			if row == 1 {
				target += basis.x
			}
			shiftX := target - minimumX[row]
			if math.IsInf(moveX, 1) {
				moveX = shiftX
			} else if math.Abs(moveX-shiftX) > 1e-5 {
				return nil, denseStreetParityError()
			}
		}
		shift(l.all, moveX, baseY, 0)
		phases := []float64{0, .1, -.1, .2, -.2, .3, -.3, .4, -.4, .5, -.5}
		currentGap, currentPhase := 0., 0.
		var accepted bool
		var lastError error
		seam := denseStreetSeam{group: group, rotated: rotated, street: number / perStreet, baseY: baseY}
		// 每次接缝试探只平移本段的带节点；固定段的世界位置和桶可直接复用。
		fixedNodes := newDenseStreetNodeIndex(work.all, l.all)
		// 先保留已验收的小接缝；短容量组无解时，再搜索一个机器周期，仍保留全部采样节点与真实臂姿态。
		for pass := 0; pass < 2 && !accepted; pass++ {
			steps := 20
			if pass == 1 {
				steps = int(math.Ceil(pitch / .05))
				phases = append(phases, .6, -.6, .7, -.7, .8, -.8, .9, -.9, 1, -1)
			}
			for step := 0; step <= steps && !accepted; step++ {
				gap := math.Min(float64(step)*.05, pitch)
				if len(street.seams) == 0 && step > 0 {
					break
				}
				shift(l.all, gap-currentGap, 0, 0)
				currentGap = gap
				for _, phase := range phases {
					if pass == 1 && gap <= 1 && math.Abs(phase) <= .5 {
						continue
					}
					if err := work.checkGeneration("街道断口与独立节点相位"); err != nil {
						return nil, err
					}
					shiftDenseStreetBelts(l, phase-currentPhase)
					currentPhase = phase
					lastError = fixedNodes.checkSeparation(l.all)
					if lastError != nil {
						continue
					}
					lastError = work.validateDenseStreetCore(ctx)
					if lastError == nil {
						accepted = true
						seam.gap = gap
						break
					}
				}
			}
		}
		if !accepted {
			return nil, &blueprint.Error{Code: "GEN_E_DENSITY_STREET_SEAM", Message: fmt.Sprintf("容量组%d在紧凑接缝及一个机器周期、±1格带相位的扩展搜索内未通过；保留必要采样节点，末次错误：%v", group, lastError)}
		}
		street.groups[group] = l
		street.seams = append(street.seams, seam)
		rowCounts[0] += added[0]
		rowCounts[1] += added[1]
		extraX += seam.gap
		for input, rows := range [][][]*placed{l.inputs, l.outputs} {
			items, rates := r.Items, ratesIn
			if input == 1 {
				items, rates = r.Results, ratesOut
			}
			for i, row := range rows {
				street.ports = append(street.ports, denseStreetPort{group: group, item: items[i], input: input == 0, head: row[0], inner: row[1], requiredRate: exact.Mul(rates[i], exact.Int(int64(counts[group]))), capacity: capacity})
			}
		}
	}
	street.all = append([]*placed(nil), work.all...)
	street.streetCount = (len(counts) + perStreet - 1) / perStreet
	for _, entity := range street.all {
		entity.productionRate = nil
		if surfaceIsBelt(entity.record.ItemID) {
			street.beltNodesAfter++
		}
	}
	for _, l := range street.groups {
		if err := validateLineMachineInserters(l, work.setting); err != nil {
			return nil, err
		}
		if err := work.annotateLineProductionRates(l); err != nil {
			return nil, err
		}
	}
	for _, check := range work.logistics.Checks {
		if check.RuleID == "reference-local-spacing" {
			street.checks = append(street.checks, check)
		}
	}
	return street, nil
}
