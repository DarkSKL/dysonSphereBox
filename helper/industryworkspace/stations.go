package industryworkspace

// 文件职责：复核施工会放开的物流配对。使用：逐星排除旧塔和其他货物干扰。
// 边界：只读存档，玩家负责处理冲突并按表建立站对。

import (
	"cmp"
	"fmt"
	"slices"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis"
)

// stationSlotSnapshot 提供旧站配对检查所需的只读数据，预建货槽与已建物品历史分别查询。
type stationSlotSnapshot interface {
	Item(id, seconds int64) (saveanalysis.ItemDetail, error)
	PendingStationSlots() []saveanalysis.PendingStationSlot
	RemoteAstroRules(fromPlanetID, toPlanetID, itemID int64) (routed, banned bool)
}

// existingSlots 职责：查找本地或已开通天体航线上的相反旧货槽。使用：按最终角色提示旧塔隔离。
// 边界：正数是已建站号，负数是取反后的预建号，二者都只在星球内有效。
func existingSlots(snapshot stationSlotSnapshot, planetID int64, modes map[int]uint8, ports []industryplan.Port, towers ...*freightTower) []ExistingSlot {
	var matches []ExistingSlot
	remote := map[int]uint8{}
	items := map[int]bool{}
	for item := range modes {
		items[item] = true
	}
	// 分图中可能出现中继和共塔补给。按真实角色核对天体航线，不假设已有站组可以屏蔽它。
	for _, t := range towers {
		for _, s := range t.slots {
			if s.item > 0 && (s.remote == 1 || s.remote == 2) {
				remote[s.item] |= uint8(s.remote)
				items[s.item] = true
			}
		}
	}
	for _, p := range ports {
		switch p.Kind {
		case "export":
			remote[p.ItemID] |= 1
		case "import":
			remote[p.ItemID] |= 2
		default:
			continue
		}
		items[p.ItemID] = true
	}
	match := func(item int, peer, station int64, index int, localLogic, remoteLogic int64) {
		other := peer != planetID
		mode, logic := modes[item], localLogic
		if other {
			mode, logic = remote[item], remoteLogic
		}
		if !(logic == 1 && mode&2 != 0 || logic == 2 && mode&1 != 0) {
			return
		}
		if other {
			routed, banned := snapshot.RemoteAstroRules(planetID, peer, int64(item))
			if !routed || banned {
				return
			}
		}
		matches = append(matches, ExistingSlot{ItemID: item, PlanetID: peer, StationID: station, Slot: index + 1, Logic: logic, Remote: other})
	}
	for item := range items {
		records, err := snapshot.Item(int64(item), 60)
		if err != nil {
			continue
		}
		for _, p := range records.Planets {
			for _, slot := range p.Slots {
				if slot.StationID > 0 && (p.PlanetID == planetID || slot.Stellar) {
					match(item, p.PlanetID, slot.StationID, slot.Index, slot.LocalLogic, slot.RemoteLogic)
				}
			}
		}
	}
	// 物品可能只在预建记录中出现，不能依赖 Item 查询成功或有历史。
	for _, slot := range snapshot.PendingStationSlots() {
		if slot.PrebuildID > 0 && items[int(slot.ItemID)] {
			match(int(slot.ItemID), slot.PlanetID, -slot.PrebuildID, slot.Index, slot.LocalLogic, slot.RemoteLogic)
		}
	}
	slices.SortFunc(matches, func(a, b ExistingSlot) int {
		if a.PlanetID != b.PlanetID {
			return cmp.Compare(a.PlanetID, b.PlanetID)
		}
		if a.StationID != b.StationID {
			return cmp.Compare(a.StationID, b.StationID)
		}
		return cmp.Compare(a.Slot, b.Slot)
	})
	return matches
}

// checkFreightRules 职责：核对站对、站组和旧天体航线会放开的额外货物。使用：最终配对后的整单复查。
// 边界：旧航线可由玩家撤销。必须建立的站对若还会开放表外运输则不能作为有效的隔离方案。
func (b *Bundle) checkFreightRules(contracts map[laneKey]bool) error {
	m := b.freight
	type pair struct{ a, b *freightTower }
	active := map[pair]bool{}
	assigned := map[[2]*freightSlot]bool{}
	for _, row := range m.rows {
		a, c := row.from.tower, row.to.tower
		active[pair{a, c}], active[pair{c, a}] = true, true
		assigned[[2]*freightSlot{row.from, row.to}] = true
	}
	targets := map[int][]*freightSlot{}
	for _, site := range b.Report.Planets {
		for _, t := range m.towers[site.ID] {
			for i := range t.slots {
				s := &t.slots[i]
				if s.item > 0 && s.remote == 2 {
					targets[s.item] = append(targets[s.item], s)
				}
			}
		}
	}
	seen := map[laneKey]bool{}
	for _, site := range b.Report.Planets {
		for _, t := range m.towers[site.ID] {
			for i := range t.slots {
				s := &t.slots[i]
				if s.item <= 0 || s.remote != 1 {
					continue
				}
				for _, d := range targets[s.item] {
					u := d.tower
					if t.id == u.id {
						continue
					}
					k := laneKey{t.id, u.id, s.item}
					routed, banned := b.snapshot.RemoteAstroRules(t.id, u.id, int64(s.item))
					if banned {
						if assigned[[2]*freightSlot{s, d}] {
							return fmt.Errorf("存档禁止星球 %d 至 %d 运输物品 %d", t.id, u.id, s.item)
						}
						continue
					}
					// 旧天体航线即使只覆盖表内站对，也会改变调度优先级和同槽锁。
					if routed && !seen[k] {
						seen[k] = true
						m.conflicts = append(m.conflicts, fmt.Sprintf("撤销星球 %d 和 %d 之间物品 %d 的旧天体航线，包括覆盖这两颗星的恒星航线。", t.id, u.id, s.item))
					}
					if assigned[[2]*freightSlot{s, d}] {
						continue
					}
					if active[pair{t, u}] && b.Report.RemoteGroup == 0 {
						return fmt.Errorf("星球 %d 第 %d 张塔 #%d 与星球 %d 第 %d 张塔 #%d 间还会开放未分配的物品 %d", t.id, t.sheet, t.index, u.id, u.sheet, u.index, s.item)
					}
					if t.group&u.group != 0 {
						return fmt.Errorf("共用站组会开放星球 %d 至 %d 的表外物品 %d", t.id, u.id, s.item)
					}
				}
			}
		}
	}
	return nil
}
