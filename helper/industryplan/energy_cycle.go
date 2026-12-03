package industryplan

// 文件职责：记录一次燃料配平循环各星实际选中的机组，并提取持续存在且台数振荡的燃料电厂。

type fuelPlantRange struct {
	facility, low, high, samples int
}
type fuelPlantCycle struct {
	steps  int
	levels map[int64]fuelPlantRange
}

// observe 记录当次自动选中的燃料电厂。射线接收的透镜由戴森球共享配额单独结算。
func (loop *fuelPlantCycle) observe(planet int64, source PowerSource) {
	switch source.FacilityID {
	case 2204, 2210, 2211:
	default:
		return
	}
	level := loop.levels[planet]
	if level.samples == 0 {
		level.facility = source.FacilityID
		level.low = source.Count
	}
	if level.facility != source.FacilityID {
		level.facility = 0
	}
	level.low = min(level.low, source.Count)
	level.high = max(level.high, source.Count)
	level.samples++
	loop.levels[planet] = level
}

// floors 只为循环每一步都使用同一电厂且台数变化的星球保留较高台数。
func (loop *fuelPlantCycle) floors() map[resourceSite]int {
	result := map[resourceSite]int{}
	for id, r := range loop.levels {
		if r.facility != 0 && r.samples == loop.steps && r.high > r.low {
			result[resourceSite{planetID: id, itemID: r.facility}] = r.high
		}
	}
	return result
}
