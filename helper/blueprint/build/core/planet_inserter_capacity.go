package build

// 文件职责：核验整星合并后变长的分拣器。使用：连接池、真实端点与动态盒通过后，编码前。
// 边界：只采用已知的单机毛流和原版分拣器能力。不会修改量化台数、等级、槽位和工序配方。

import (
	"context"
	"fmt"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
)

// planetArmMachine 职责：把一类实物机器和配方定位到工序。使用：相同配置跨模块复用单机毛流。边界：不合并不同机型。
type planetArmMachine struct {
	machine, recipe int16
}

// planetArmRates 职责：保存每台设备单层原料和产物的满载毛流。使用：同机型同配方取各货最大值。边界：出入量分别保留，不按净流抵扣。
type planetArmRates struct {
	inputs, outputs map[int]materialRate
}

// machineArmRates 职责：恢复受影响配方的逐机流量。使用：仅实际跨格增加时计算。边界：不从取整台数均分或从净交付量猜测回流。
func machineArmRates(rows []quant.Production, key planetArmMachine) (planetArmRates, error) {
	data, err := quant.LoadVanillaDataset("")
	if err != nil {
		return planetArmRates{}, err
	}
	rates := planetArmRates{inputs: map[int]materialRate{}, outputs: map[int]materialRate{}}
	for _, p := range rows {
		if p.MachineID != int(key.machine) || p.RecipeID != int(key.recipe) {
			continue
		}
		line, recipe, err := validatedProductionRecipe(data, p)
		if err != nil {
			return planetArmRates{}, err
		}
		inputs, outputs, err := machineInserterRates(line, recipe)
		if err != nil {
			return planetArmRates{}, err
		}
		for j, item := range recipe.Items {
			rates.inputs[item] = exact.Max(rates.inputs[item], inputs[j])
		}
		for j, item := range recipe.Results {
			rates.outputs[item] = exact.Max(rates.outputs[item], outputs[j])
		}
	}
	return rates, nil
}

// checkPlanetInserterSpans 职责：对实际跨距增加的机器端口重新验收。使用：整星终检与只读回查。边界：无证据的跨带、储物和燃料臂变长时不得认证。
// 逻辑流：1. 筛选变长实体 => 2. 按实际连接归集层数和并联臂 => 3. 按实际等级及跨度核算 => 4. 全部通过后独立写回。
func checkPlanetInserterSpans(ctx context.Context, records []blueprint.Building, spans map[int32]int32, rows []quant.Production, write bool) error {
	var longer []int
	for i := range records {
		arm := &records[i]
		if arm.ItemID < 2011 || arm.ItemID > 2014 {
			continue
		}
		reach := spans[arm.Index]
		if reach < 1 || reach > 3 || len(arm.Parameters) == 0 || arm.Parameters[0] < 1 || arm.Parameters[0] > 3 {
			return &blueprint.Error{Code: "GEN_E_INSERTER_CAPACITY", Message: fmt.Sprintf("分拣器 %d 缺少有效的跨度参数或实测值", arm.Index)}
		}
		if reach > arm.Parameters[0] {
			if len(rows) == 0 {
				return &blueprint.Error{Code: "GEN_E_INSERTER_CAPACITY", Message: fmt.Sprintf("分拣器 %d 从 %d 格变为 %d 格，缺少单机毛流，需重新核定运力", arm.Index, arm.Parameters[0], reach)}
			}
			longer = append(longer, i)
		}
	}
	if len(longer) == 0 {
		return ctx.Err()
	}
	// 装配后编号连续。只索引受影响设备的臂和上层研究站，避免按每个分拣器重扫全图。
	arms := map[int32][]int{}
	above := map[int32]int32{}
	for _, i := range longer {
		arm := &records[i]
		arms[arm.InputObjIdx], arms[arm.OutputObjIdx] = nil, nil
	}
	for i := range records {
		b := &records[i]
		if b.Index != int32(i) {
			return &blueprint.Error{Code: "GEN_E_INSERTER_CAPACITY", Message: "分拣器运力核验需要整星连续建筑编号"}
		}
		if b.ItemID >= 2011 && b.ItemID <= 2014 {
			for _, peer := range []int32{b.InputObjIdx, b.OutputObjIdx} {
				if _, ok := arms[peer]; ok {
					arms[peer] = append(arms[peer], i)
				}
			}
		} else if b.InputObjIdx >= 0 && b.InputFromSlot == 15 && b.InputToSlot == 14 && b.RecipeID > 0 {
			above[b.InputObjIdx] = b.Index
		}
	}
	cache := map[planetArmMachine]planetArmRates{}
	for _, i := range longer {
		if err := ctx.Err(); err != nil {
			return err
		}
		arm := &records[i]
		if arm.InputObjIdx < 0 || arm.OutputObjIdx < 0 || int(arm.InputObjIdx) >= len(records) || int(arm.OutputObjIdx) >= len(records) {
			return &blueprint.Error{Code: "GEN_E_INSERTER_CAPACITY", Message: fmt.Sprintf("分拣器 %d 缺少已知连接端", i)}
		}
		host, belt := &records[arm.OutputObjIdx], &records[arm.InputObjIdx]
		output := surfaceIsBelt(host.ItemID)
		if output {
			host, belt = belt, host
		}
		if host.RecipeID <= 0 || !surfaceIsBelt(belt.ItemID) {
			return &blueprint.Error{Code: "GEN_E_INSERTER_CAPACITY", Message: fmt.Sprintf("分拣器 %d 变长后缺少可独立核验的机器和供货带", i)}
		}
		key := planetArmMachine{host.ItemID, host.RecipeID}
		rates, ok := cache[key]
		if !ok {
			var err error
			rates, err = machineArmRates(rows, key)
			if err != nil {
				return err
			}
			cache[key] = rates
		}
		demand := rates.inputs
		if output {
			demand = rates.outputs
		}
		layers := 1
		for current := host.Index; ; {
			next, ok := above[current]
			if !ok {
				break
			}
			if layers >= len(records) || records[next].ItemID != host.ItemID || records[next].RecipeID != host.RecipeID {
				return &blueprint.Error{Code: "GEN_E_INSERTER_CAPACITY", Message: fmt.Sprintf("建筑 %d 的堆叠连接或配方不一致", host.Index)}
			}
			layers++
			current = next
		}
		// 未过滤的多原料入口不能按配方顺序猜测货物。按本方向最大的单货毛流复核，只合并能证明同货的并联臂。
		var required, capacity materialRate
		for item, rate := range demand {
			if arm.FilterID == 0 || int(arm.FilterID) == item {
				required = exact.Max(required, exact.Mul(rate, exact.Int(int64(layers))))
			}
		}
		if !exact.IsPositive(required) {
			return &blueprint.Error{Code: "GEN_E_INSERTER_CAPACITY", Message: fmt.Sprintf("分拣器 %d 无法对应配方 %d 的单机毛流", i, host.RecipeID)}
		}
		for _, j := range arms[host.Index] {
			peer := &records[j]
			end := peer.InputObjIdx
			if output {
				end = peer.OutputObjIdx
			}
			if end < 0 || int(end) >= len(records) || !surfaceIsBelt(records[end].ItemID) || peer.FilterID != arm.FilterID ||
				arm.FilterID == 0 && len(demand) > 1 && end != belt.Index {
				continue
			}
			rate, err := transport.InserterCapacityRat(int(peer.ItemID)-2010, int(spans[peer.Index]))
			if err != nil {
				return err
			}
			capacity = exact.Add(capacity, rate)
		}
		if exact.Cmp(capacity, required) < 0 {
			return &blueprint.Error{Code: "GEN_E_INSERTER_CAPACITY", Message: fmt.Sprintf("分拣器 %d 实测 %d 格，配方 %d 的 %d 层机器需 %.6g 件/分钟，同向同货臂仅能输送 %.6g 件/分钟", i, spans[arm.Index], host.RecipeID, layers, exact.Float64(required), exact.Float64(capacity))}
		}
	}
	if write {
		for _, i := range longer {
			b := &records[i]
			b.Parameters = slices.Clone(b.Parameters)
			b.Parameters[0] = spans[b.Index]
		}
	}
	return nil
}
