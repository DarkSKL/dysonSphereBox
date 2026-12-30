package build

// 文件职责：裁剪机器街道的传送带并验证原型净空。使用：密铺带对接和货物采样。边界：保留分拣器、机器及其真实货物端点。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/blueprint/density"
)

// trimDenseStreetTracks 职责：以货物采样证明必要范围后移除独立地面坡道；使用：街道组的局部准备；边界：不删机器/臂，不以删除货物目标换取几何成功。
func (b *builder) trimDenseStreetTracks(l *line) error {
	removed := map[*placed]bool{}
	goals := map[*placed]vector{}
	for _, arm := range l.all {
		if arm.densityCargo.enabled {
			target, err := denseCargoLocalTarget(arm)
			if err != nil {
				return err
			}
			goals[arm] = target
		}
	}
	for side, rows := range [][][]*placed{l.inputs, l.outputs} {
		for index, track := range rows {
			height := .125
			if side == 1 {
				height = .5
			}
			if index > 0 {
				height = .3125
			}
			flat := []*placed{}
			members := map[*placed]bool{}
			for _, node := range track {
				members[node] = true
				if math.Abs(node.a.z-height) < 1e-6 {
					flat = append(flat, node)
				}
			}
			arms := []*placed{}
			for _, arm := range l.all {
				anchor := arm.input
				if side == 1 {
					anchor = arm.output
				}
				if arm.densityCargo.enabled && arm.densityCargo.output == (side == 1) && members[anchor] {
					arms = append(arms, arm)
				}
			}
			if len(flat) < 2 || len(arms) == 0 {
				return &blueprint.Error{Code: "GEN_E_DENSITY_STREET_CARGO", Message: "街道低轨没有足够的实际机器采样"}
			}
			low, high := len(flat)-1, 0
			for _, arm := range arms {
				at, best := 0, math.Inf(1)
				for i, node := range flat {
					distance := math.Abs(node.a.x - goals[arm].x)
					if distance < best {
						at, best = i, distance
					}
				}
				low, high = min(low, at), max(high, at)
			}
			var kept []*placed
			var bindings map[*placed]int
			for halo := 1; halo <= 3; halo++ {
				candidate := flat[max(0, low-halo):min(len(flat), high+halo+1)]
				found, err := denseStreetTrackBindings(candidate, arms, goals, side == 1)
				if err == nil {
					kept, bindings = candidate, found
					break
				}
			}
			if len(kept) == 0 {
				return &blueprint.Error{Code: "GEN_E_DENSITY_STREET_CARGO", Message: "移除地面坡道后没有覆盖全部真实货物目标的低轨"}
			}
			alive := map[*placed]bool{}
			for _, node := range kept {
				alive[node] = true
			}
			for _, node := range track {
				if !alive[node] {
					removed[node] = true
				}
			}
			for _, node := range kept {
				if node.output != nil && !alive[node.output] {
					node.output = nil
					node.record.OutputToSlot = 0
				}
			}
			for _, arm := range arms {
				anchor := kept[bindings[arm]]
				if side == 1 {
					arm.output = anchor
				} else {
					arm.input = anchor
				}
				coater := arm.densityCargo.coater
				setDenseCargoTarget(arm, anchor, kept, goals[arm], side == 1)
				arm.densityCargo.coater = coater
			}
			if side == 0 {
				l.inputs[index] = append([]*placed(nil), kept...)
			} else {
				l.outputs[index] = append([]*placed(nil), kept...)
			}
		}
	}
	keep := func(entities []*placed) []*placed {
		out := make([]*placed, 0, len(entities))
		for _, entity := range entities {
			if !removed[entity] {
				out = append(out, entity)
			}
		}
		return out
	}
	l.all = keep(l.all)
	b.all = keep(b.all)
	l.output = l.outputs[0]
	for _, entity := range l.all {
		entity.productionRate = nil
	}
	return b.annotateLineProductionRates(l)
}

// denseStreetTrackBindings 职责：证明候选低轨的自然带头/带尾保护区不会吞掉取放目标；使用：最小裁剪窗口选择；边界：只绑定当前物料段。
func denseStreetTrackBindings(track, arms []*placed, goals map[*placed]vector, output bool) (map[*placed]int, error) {
	records := make([]blueprint.Building, len(track))
	world := make([]density.CargoPoint, len(track))
	allowed := make([]int32, len(track))
	for i, node := range track {
		next := i + 1
		if output {
			next = i - 1
		}
		records[i] = node.record
		records[i].Index = int32(i)
		records[i].InputObjIdx = -1
		records[i].OutputObjIdx = -1
		if next >= 0 && next < len(track) {
			records[i].OutputObjIdx = int32(next)
		}
		world[i] = density.CargoPoint{node.a.x * planarGridLength, node.a.z*1.3333333 + .2, node.a.y * planarGridLength}
		allowed[i] = int32(i)
	}
	up := density.CargoPoint{0, 1, 0}
	sampler, err := density.NewCargoSampler(records, world, density.CargoOptions{PlanarUp: &up})
	if err != nil {
		return nil, err
	}
	result := map[*placed]int{}
	for _, arm := range arms {
		target := goals[arm]
		binding, err := sampler.Nearest(allowed, density.CargoPoint{target.x * planarGridLength, target.z*1.3333333 + .2, target.y * planarGridLength}, referenceCargoTolerance)
		if err != nil {
			return nil, err
		}
		result[arm] = int(binding.AnchorIndex)
	}
	return result, nil
}

// shiftDenseStreetBelts 职责：只移动本段带节点并保持绝对货物目标不动；使用：相邻容量段节点避合并；边界：不移动机器/臂，不共享节点。
func shiftDenseStreetBelts(l *line, dx float64) {
	for _, entity := range l.all {
		if surfaceIsBelt(entity.record.ItemID) {
			entity.a.x += dx
			entity.b.x += dx
		}
	}
	for _, arm := range l.all {
		if arm.densityCargo.enabled {
			arm.densityCargo.relative.x -= dx
		}
	}
}

// validateDenseStreetCore 职责：运行最终出口同源的静态、动态、带长和货物采样检查；使用：每个接续候选；边界：没有外围路线与供电，不宣称完整工厂验收。
func (b *builder) validateDenseStreetCore(ctx context.Context) error {
	records, _, _, err := b.records()
	if err != nil {
		return err
	}
	encoding := newPlanarRuleEncoding()
	if err = b.rebindDetachedStreetCargo(ctx, records); err != nil {
		return err
	}
	// 货物重绑完成后，所有本地规则读取同一次平面投影。
	restore, err := encoding.beginPositionSnapshot(records)
	if err != nil {
		return err
	}
	defer restore()
	if err = encoding.validateBeltDistancesContext(ctx, records); err != nil {
		return err
	}
	if err = encoding.validateStaticColliders(ctx, records); err != nil {
		return err
	}
	return encoding.validateDynamicFacilities(ctx, records)
}

// denseStreetMachineYBounds 职责：取得真实机器建造盒的切平面南北范围；使用：街道折排；边界：不使用传送带空尾或普通footprint估计机器外形。
func denseStreetMachineYBounds(all []*placed) (float64, float64, error) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return 0, 0, err
	}
	encoding := newPlanarRuleEncoding()
	low, high := math.Inf(1), math.Inf(-1)
	for _, entity := range all {
		if entity.record.RecipeID <= 0 {
			continue
		}
		shapes, err := catalog.Shapes(entity.record.ItemID, entity.record.ModelIndex)
		if err != nil {
			return 0, 0, err
		}
		for _, shape := range shapes {
			box, err := encoding.colliderBox(vector{entity.a.x * planarGridLength, entity.a.z*1.3333333 + .2, entity.a.y * planarGridLength}, entity.record.Yaw, shape)
			if err != nil {
				return 0, 0, err
			}
			a, c := box.Bounds()
			low, high = math.Min(low, a[2]/planarGridLength), math.Max(high, c[2]/planarGridLength)
		}
	}
	if math.IsInf(low, 0) || math.IsInf(high, 0) {
		return 0, 0, &blueprint.Error{Code: "GEN_E_DENSITY_STREET_SCOPE", Message: "街道缺少真实生产机器"}
	}
	return low, high, nil
}
