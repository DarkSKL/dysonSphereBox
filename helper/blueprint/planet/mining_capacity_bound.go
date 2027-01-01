package planet

// 文件职责：从一次已穷尽的固矿施工提取同一确定布局的失败区间。
// 使用：来源预检使用原施工前缀读取；边界：这不是星球物理容量上界，不跨矿种、技术、前序布局或出带回退。

import (
	"errors"
	"math"
	"slices"

	"DysonSphereBox/helper/industryplan"
)

// SurveyShortfalls 返回本次完整矿区合同的其它局部不足。仅规划试排可使用，不代表矿星总采速。
func (e *Error) SurveyShortfalls() []industryplan.SourcePlacementLimit {
	return slices.Clone(e.surveyShortfalls)
}

// MiningFailureRange 保存确定性矿机序列的耗尽回执。使用：同一存档与施工前缀；边界：低需求仍可能选择不同位姿。
type MiningFailureRange struct {
	issue Error
}

// MiningFailureRangeFromError 提取真实采集阶段的复用证据；若近塔后备在其他矿种耗尽，返回 nil。
func MiningFailureRangeFromError(err error) *MiningFailureRange {
	var issue *Error
	if errors.As(err, &issue) {
		return issue.miningRange
	}
	return nil
}

// MineIndex 返回原失败矿种在有序施工合同中的位置。使用：前缀鉴别；边界：须先核对当前矿种契约。
func (r *MiningFailureRange) MineIndex() int {
	return r.issue.mineIndex
}

// Failure 重放同一施工前缀上确定的缺矿结果。使用：当前请求只改变失败矿量或后序合同；边界：有机会早停时返回 nil。
func (r *MiningFailureRange) Failure(requested float64) *Error {
	available := r.issue.AvailableRatePerMinute
	if !(requested > available+2e-6 && requested <= 1<<32) {
		return nil
	}
	issue := r.issue
	issue.Message = exhaustedMineMessage(issue.coveredMinePoints, requested-available)
	return &issue
}

// exhaustedMiningRange 证明当前设备每次净增量为整数，且请求的二进制步长可精确表示扣减。
// 边界：每个已选矿机在本次失败运行均未满足余量。新需求超过已接总量时，任何一步都不能以需求提前结束，
// 仍按原满带或最大速率选位；两个塔距回退都在同一矿序耗尽时，对较高的已接总量作同样判断即可。
func exhaustedMiningRange(issue *Error, mine industryplan.Mine) *MiningFailureRange {
	if mine.FacilityID != 2301 && mine.FacilityID != 2316 {
		return nil
	}
	speed, setting := mine.SpeedMultiplier, mine.FacilityMultiplier
	if speed == 0 {
		speed = 1
	}
	if setting == 0 {
		setting = 1
	}
	rate := industryplan.SolidMiningRate(mine.FacilityID, speed, setting)
	available := issue.AvailableRatePerMinute
	if !(rate >= 1 && rate <= 1<<32 && rate == math.Trunc(rate) &&
		available >= 0 && available == math.Trunc(available) && mine.RatePerMinute > available+2e-6 && mine.RatePerMinute <= 1<<32) {
		return nil
	}
	failure := *issue
	failure.surveyShortfalls = nil // 额外矿种的联合证据只能用于完全相同的矿序及速率。
	return &MiningFailureRange{issue: failure}
}
