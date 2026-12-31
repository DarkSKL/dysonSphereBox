package industryplan

// 文件职责：按整星连续功率折算太阳能缓冲。使用：面板和电池共同报价。边界：不假定有外接电网。

import "math"

// solarBufferCount 同时覆盖最长黑夜、瞬时放电和日内充回三项要求，功率取本次允许接入的上限。
func solarBufferCount(mw float64, choice EnergyChoice) int {
	if mw <= 0 || choice.SolarDuty <= 0 || choice.SolarDuty >= 1 {
		return 0
	}
	night := mw * choice.NightSeconds / 540
	discharge := mw / 2.25
	charge := mw * (1 - choice.SolarDuty) / (choice.SolarDuty * 1.5)
	return int(math.Ceil(max(night, discharge, charge)))
}
