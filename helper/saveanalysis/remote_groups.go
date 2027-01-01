package saveanalysis

// blueprintRemoteGroupBits 限制新站仅使用原版两个非负 Int32 参数能独立还原的组位。
const blueprintRemoteGroupBits uint64 = 0x7FFFFFFF7FFFFFFF

// PendingStationSlot 只记录预建站的配对条件。PrebuildID 为星球内的正预建号，Index 为原始零基货槽号。
type PendingStationSlot struct {
	PlanetID, PrebuildID, ItemID int64
	Index                        int
	LocalLogic, RemoteLogic      int64
}

// PendingStationSlots 按快照中厂区的实际归属返回预建槽副本，不将尚未建成的站加入物品和库存查询。
func (s *Snapshot) PendingStationSlots() []PendingStationSlot {
	var slots []PendingStationSlot
	if s == nil {
		return nil
	}
	for id, surface := range s.surfaces {
		if surface == nil || id <= 0 {
			continue
		}
		for _, slot := range surface.pendingStationSlots {
			slot.PlanetID = id
			slots = append(slots, slot)
		}
	}
	return slots
}

// readPrebuildParameters 职责：消费预建参数并登记物流塔货槽和远程组位；使用：读取已校验长度的预建记录。
// 边界：非标准长度的远程站保守停用自动分组，截断仍由读取器报错。
func (r *reader) readPrebuildParameters(id, itemID, count int64) {
	stellar := itemID == 2104 || itemID == 2105
	if r.surface == nil || count == 0 || !stellar && itemID != 2103 {
		r.skip(count * 4)
		return
	}
	if count != 2048 && stellar {
		r.surface.pendingRemoteGroups |= blueprintRemoteGroupBits
	}
	// ApplyPrebuildParametersToEntity 只要求参数区至少 2048 字，扩展布局仍有相同的货槽前缀。
	if count < 2048 {
		r.skip(count * 4)
		return
	}
	// 采集器及大型矿机的实际货种取决于现场资源，不能按普通塔的槽数和货种推断。
	slots := 0
	switch itemID {
	case 2103:
		slots = 4
	case 2104:
		slots = 5
	}
	// 每槽六个整数。原版同时校验两个方向，非法时略过整槽。容量为零不能排除配对。
	for i := 0; i < slots; i++ {
		item, local, remote := r.number(4, true), r.number(4, true), r.number(4, true)
		r.skip(3 * 4)
		if item <= 0 || local < 0 || local > 2 || remote < 0 || remote > 2 {
			continue
		}
		if !stellar {
			remote = 0
		}
		r.surface.pendingStationSlots = append(r.surface.pendingStationSlots, PendingStationSlot{
			PrebuildID: id, ItemID: item, Index: i, LocalLogic: local, RemoteLogic: remote,
		})
	}
	if !stellar {
		r.skip((count - int64(slots)*6) * 4)
		return
	}
	const groupIndex = 332
	r.skip((groupIndex - int64(slots)*6) * 4)
	low, high := r.number(4, true), r.number(4, true)
	r.skip((count - groupIndex - 2) * 4)
	// 原版 ApplyPrebuildParametersToEntity 仅在至少一字为正时写入。
	// 低字按有符号 Int32 扩展到 Int64，负低字会使高 32 位全部置位。
	if low > 0 || high > 0 {
		r.surface.pendingRemoteGroups |= uint64(low | high<<32)
	}
}

// FreeRemoteGroups 职责：列出全档尚未占用的蓝图组位；使用：规划星际塔分组；边界：合并已建与预建塔，无有效快照返回零。
func (s *Snapshot) FreeRemoteGroups() uint64 {
	if s == nil || s.digest == "" {
		return 0
	}
	var occupied uint64
	for _, station := range s.stations {
		occupied |= station.remoteGroupMask
	}
	for _, surface := range s.surfaces {
		if surface != nil {
			occupied |= surface.pendingRemoteGroups
		}
	}
	return blueprintRemoteGroupBits &^ occupied
}

// FreeRemoteGroup 职责：选择本档最低可用组位；使用：单组规划；边界：无可用位或无有效快照返回零。
func (s *Snapshot) FreeRemoteGroup() uint64 {
	free := s.FreeRemoteGroups()
	return free & -free
}

// RemoteAstroRules 职责：报告物品在两颗星球之间可能匹配的原版天体航线与禁运；使用：已配置航线的干扰诊断；边界：匹配星球对和恒星对，原版键无方向，有禁运时实际先拒绝。
func (s *Snapshot) RemoteAstroRules(fromPlanetID, toPlanetID, itemID int64) (routed, banned bool) {
	if s == nil || fromPlanetID <= 0 || toPlanetID <= 0 || itemID <= 0 || fromPlanetID == toPlanetID {
		return false, false
	}
	key := astroRouteKey(fromPlanetID, toPlanetID, itemID)
	stars := astroRouteKey(fromPlanetID/100*100, toPlanetID/100*100, itemID)
	return s.astroRoutes[key] || s.astroRoutes[stars], s.astroBans[key] || s.astroBans[stars]
}

// astroRouteKey 职责：按原版天体行程编码折叠方向；使用：查询只读规则；边界：参数是原版天体和物品编号。
func astroRouteKey(from, to, item int64) uint64 {
	return uint64(min(from, to)) | uint64(max(from, to))<<22 | uint64(item)<<44
}
