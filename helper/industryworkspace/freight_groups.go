package industryworkspace

// 文件职责：把已核定的部分手动站对换成原版站组，独立检查实际会匹配的货槽。
// 使用：逐槽分流通过后、写入施工图之前。边界：不改货单、塔参数、配船和天体规则。

import (
	"cmp"
	"context"
	"fmt"
	"slices"
)

// stationGroupBits 只允许原版蓝图中两个有符号整数均为非负数。
const stationGroupBits uint64 = 0x7fffffff7fffffff

// stationGroupMaxRows 和 stationGroupMaxPairs 限制可选优化的图规模。超出预算保留手动站对，不以抽样代替逐槽检查。
const (
	stationGroupMaxRows  = 100000
	stationGroupMaxPairs = 2000000
)

// stationGroupPart 职责：保存必须使用相同优先级的站对；使用：整批试配或回退；边界：配船塔整体分配，纯收货塔的不同货槽可独立选择。
type stationGroupPart struct {
	edges   [][2]int
	senders int
	blocked bool
}

// proposeStationGroups 职责：从空闲位中选择逐塔组掩码；使用：仅在空组指定航线模式下尝试；边界：无解或超预算的分量仍用手动站对。
// 逻辑流：1. 收集实物站对 => 2. 枚举不允许开放的槽对 => 3. 按派船和收货优先级合并分量 => 4. 整批试配。
func (m *freightManifest) proposeStationGroups(ctx context.Context, free uint64) (map[*freightTower]uint64, error) {
	return m.matchStationGroups(ctx, free, false)
}

// matchStationGroups 使用同一份逐塔冲突规则。完整覆盖模式不允许有任何手工站对。
func (m *freightManifest) matchStationGroups(ctx context.Context, free uint64, complete bool) (map[*freightTower]uint64, error) {
	return m.assignStationGroups(ctx, free, complete, nil)
}

// assignStationGroups 按原始槽对生成冲突图。补试时只记录未覆盖的货物，绝不提交试配中的残缺组位。
func (m *freightManifest) assignStationGroups(ctx context.Context, free uint64, complete bool, gap *stationGroupGap) (map[*freightTower]uint64, error) {
	free &= stationGroupBits
	if m == nil {
		return nil, fmt.Errorf("站组规划缺少逐塔清单")
	}
	if ctx.Err() != nil || free == 0 || len(m.rows) == 0 || len(m.rows) > stationGroupMaxRows {
		return nil, ctx.Err()
	}
	var towers []*freightTower
	index := map[*freightTower]int{}
	allowed := make(map[[2]*freightSlot]bool, len(m.rows))
	blocked := make(map[towerLink]bool, len(m.rows))
	for i, r := range m.rows {
		if i%512 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		a, b := r.from, r.to
		if a == nil || b == nil || a.tower == nil || b.tower == nil || a.tower.id == b.tower.id ||
			a.tower.ships <= 0 || a.remote != 1 || b.remote != 2 || a.item <= 0 || a.item != b.item ||
			a.tower.slot(a.item) != a || b.tower.slot(b.item) != b || !(r.share > shareNoise) {
			return nil, fmt.Errorf("第 %d 条站组候选缺少已配船的实体供需槽", i+1)
		}
		allowed[[2]*freightSlot{a, b}] = true
		blocked[freightLink(a.tower, b.tower)] = false
		for _, t := range [2]*freightTower{a.tower, b.tower} {
			if t.group != 0 || t.priority != 4 || t.auto != 0 || t.ships < 0 {
				return nil, fmt.Errorf("星球 %d 第 %d 张塔 #%d 不符合空组指定航线条件", t.id, t.sheet, t.index)
			}
			if _, ok := index[t]; !ok {
				index[t] = len(towers)
				towers = append(towers, t)
			}
		}
	}
	slices.SortStableFunc(towers, func(a, b *freightTower) int {
		return cmp.Or(cmp.Compare(a.id, b.id), cmp.Compare(a.sheet, b.sheet), cmp.Compare(a.index, b.index))
	})
	needs := map[int][]*freightSlot{}
	for i, t := range towers {
		index[t] = i
		for j := range t.slots {
			s := &t.slots[j]
			if s.remote != 0 && s.item > 0 && s.tower != t {
				return nil, fmt.Errorf("物品 %d 的远程槽未绑定实体塔", s.item)
			}
			if s.remote == 2 && s.item > 0 {
				needs[s.item] = append(needs[s.item], s)
			}
		}
	}
	// 禁运可能被玩家取消。即便是反向货物、未分配的槽，也不能靠禁运掩盖同组误配。
	conflicts := make([][]int, len(towers))
	comparisons := 0
	for i, t := range towers {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for j := range t.slots {
			s := &t.slots[j]
			if s.remote != 1 || s.item <= 0 {
				continue
			}
			comparisons += len(needs[s.item])
			if comparisons > stationGroupMaxPairs {
				return nil, ctx.Err()
			}
			for _, d := range needs[s.item] {
				if t.id == d.tower.id || allowed[[2]*freightSlot{s, d}] {
					continue
				}
				k := index[d.tower]
				link := freightLink(t, d.tower)
				if _, ok := blocked[link]; ok {
					blocked[link] = true
				}
				conflicts[i] = append(conflicts[i], k)
				conflicts[k] = append(conflicts[k], i)
			}
		}
	}
	var masks []uint64
	if complete {
		for _, bad := range blocked {
			if bad {
				return nil, nil
			}
		}
		for i, row := range conflicts {
			slices.Sort(row)
			conflicts[i] = slices.Compact(row)
		}
		if len(m.groups) > 0 {
			masks = repairStationMasks(ctx, m.rows, free, index, conflicts, m.groups)
		}
		if masks == nil {
			masks = m.coverStationRoutes(ctx, free, index, conflicts, gap)
		}
	} else {
		masks = m.chooseStationGroups(ctx, free, index, conflicts, blocked)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	assigned := map[*freightTower]uint64{}
	for i, mask := range masks {
		if mask != 0 {
			assigned[towers[i]] = mask
		}
	}
	return assigned, ctx.Err()
}

// checkStationGroups 职责：从原始施工塔、货单和提交的掩码独立还原配对；使用：写入前验收；边界：不读取试配图、冲突表或禁运规则，不替代原有运力验收。
// 逻辑流：1. 检查可写位及实体 => 2. 按货单核对优先级 => 3. 从全部同组货槽反查未授权的连接。
func (m *freightManifest) checkStationGroups(ctx context.Context, free uint64, assigned map[*freightTower]uint64) error {
	if ctx.Err() != nil || len(assigned) == 0 {
		return ctx.Err()
	}
	if m == nil || len(m.rows) > stationGroupMaxRows || len(assigned) > 2*len(m.rows) {
		return fmt.Errorf("逐塔清单缺失或站组规模超限")
	}
	for t, mask := range assigned {
		if t == nil || mask == 0 || mask&^(free&stationGroupBits) != 0 {
			return fmt.Errorf("站组包含未知塔、空掩码或不可用组位 %#x", mask)
		}
	}
	present := map[*freightTower]bool{}
	var supplies []*freightSlot
	demands := map[int][]*freightSlot{}
	for id, list := range m.towers {
		for _, t := range list {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if t == nil || t.id != id || present[t] {
				return fmt.Errorf("星球 %d 的站组塔记录缺失或重复", id)
			}
			present[t] = true
			for i := range t.slots {
				s := &t.slots[i]
				if s.item <= 0 || s.remote == 0 {
					continue
				}
				if s.tower != t || t.group != 0 || t.priority != 4 || t.auto != 0 || t.ships < 0 || (s.remote != 1 && s.remote != 2) {
					return fmt.Errorf("星球 %d 第 %d 张塔 #%d 的原始远程槽或指定航线设置不符", id, t.sheet, t.index)
				}
				if assigned[t] == 0 {
					continue
				}
				if s.remote == 1 {
					supplies = append(supplies, s)
				} else {
					demands[s.item] = append(demands[s.item], s)
				}
			}
		}
	}
	proven := map[[2]*freightSlot]bool{}
	used := map[*freightTower]uint64{}
	mode := map[*freightSlot]bool{}
	fleetMode := map[*freightTower]bool{}
	for i, r := range m.rows {
		if i%512 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		s, d := r.from, r.to
		if s == nil || d == nil || !present[s.tower] || !present[d.tower] || s.tower.ships <= 0 ||
			s.tower.id == d.tower.id || s.remote != 1 || d.remote != 2 || s.item <= 0 || d.item != s.item ||
			s.tower.slot(s.item) != s || d.tower.slot(d.item) != d || !(r.share > shareNoise) ||
			r.lane == nil || r.lane.key != (laneKey{s.tower.id, d.tower.id, s.item}) {
			return fmt.Errorf("第 %d 条站组航线与原始实体槽或派船合同不符", i+1)
		}
		shared := assigned[s.tower] & assigned[d.tower]
		// 组位按整塔相交，同一物理站对的全部方向天然同模式。两端各自的每个货槽也只能对应一种方式。
		for _, slot := range [2]*freightSlot{s, d} {
			if t := slot.tower; t.ships > 0 {
				if auto, ok := fleetMode[t]; ok && auto != (shared != 0) {
					return fmt.Errorf("星球 %d 第 %d 张配船塔 #%d 的同一船队混用了手动站对和站组", t.id, t.sheet, t.index)
				}
				fleetMode[t] = shared != 0
			}
			if auto, ok := mode[slot]; ok && auto != (shared != 0) {
				return fmt.Errorf("星球 %d 第 %d 张塔 #%d 第 %d 槽物品 %d 混用了手动站对和站组", slot.tower.id, slot.tower.sheet, slot.tower.index, slot.number, slot.item)
			}
			mode[slot] = shared != 0
		}
		if shared != 0 {
			proven[[2]*freightSlot{s, d}] = true
			used[s.tower] |= shared
			used[d.tower] |= shared
		}
	}
	for t, mask := range assigned {
		if used[t] != mask {
			return fmt.Errorf("星球 %d 塔 #%d 存在未被逐槽航线使用的站组位", t.id, t.index)
		}
	}
	checks := 0
	for _, s := range supplies {
		for _, d := range demands[s.item] {
			checks++
			if checks > stationGroupMaxPairs {
				return fmt.Errorf("站组逐槽复核超出规模上限")
			}
			if checks%512 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if s.tower.id != d.tower.id && assigned[s.tower]&assigned[d.tower] != 0 && !proven[[2]*freightSlot{s, d}] {
				return fmt.Errorf("站组额外开放星球 %d 塔 #%d 至星球 %d 塔 #%d 的物品 %d", s.tower.id, s.tower.index, d.tower.id, d.tower.index, s.item)
			}
		}
	}
	return ctx.Err()
}
