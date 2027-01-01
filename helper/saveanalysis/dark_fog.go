package saveanalysis

// 文件职责：保留黑雾掉落所需的存档事实。
// 使用：向规划器提供资格和筛选；边界：不推算击杀频率或实际回收速率。

// darkFogFacts 职责：保存原版掉落相关状态；使用：解码器到只读快照；边界：不等同于产出预算。
type darkFogFacts struct {
	combatEnabled bool
	dropScale     float32
	unlockedItems map[int64]bool
	globalBans    map[int64]bool
	localSettings map[uint64]bool
}

// DarkFogCombatEnabled 职责：报告黑雾玩法是否启用；使用：规划资格判断；边界：和平模式或无快照返回假。
func (s *Snapshot) DarkFogCombatEnabled() bool {
	return s != nil && s.darkFog.combatEnabled
}

// DarkFogDropAllowed 职责：判断当前掉落筛选是否允许；使用：按星球和物品查询；边界：不检查等级、科技或回收能力。
func (s *Snapshot) DarkFogDropAllowed(planetID, itemID int64) bool {
	if s == nil {
		return false
	}
	key := uint64(planetID)<<32 | uint64(uint32(itemID))
	if allowed, hasOverride := s.darkFog.localSettings[key]; hasOverride {
		return allowed
	}
	return !s.darkFog.globalBans[itemID]
}

// DarkFogDropScale 职责：返回历史保存的掉落科技倍率；使用：掉落详情参考；边界：未叠加资源倍率，不是产率。
func (s *Snapshot) DarkFogDropScale() float32 {
	if s == nil {
		return 0
	}
	return s.darkFog.dropScale
}

// DarkFogDropItemUnlocked 职责：查询历史中已显式解锁的掉落；使用：掉落资格判断；边界：未命中仍可能由物品原型和配方解锁。
func (s *Snapshot) DarkFogDropItemUnlocked(itemID int64) bool {
	return s != nil && s.darkFog.unlockedItems[itemID]
}

// readDarkFogLocalSettings 职责：读取星球覆盖；使用：GamePrefsData v22；边界：旧档无覆盖，零禁用，非零允许。
func (r *reader) readDarkFogLocalSettings() {
	n := r.length(r.number(4, true))
	if n > 0 {
		r.darkFog.localSettings = make(map[uint64]bool)
		for i := int64(0); i < n; i++ {
			key := uint64(r.number(8, false))
			r.darkFog.localSettings[key] = r.number(4, true) != 0
		}
	}
}
