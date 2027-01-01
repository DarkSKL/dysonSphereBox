package industryplan

// 文件职责：把跨星球规划的每分钟需求和净交付分别写成保守的整件数。
// 使用：玩家可见的文字、施工说明和命名。边界：不可用于分工、调度、验收或原始记录。

import (
	"math"
	"strconv"
)

// DemandText 将合计需求向上取整。极小正数仍需准备一件，不能吸附为零。
func DemandText(total float64) string {
	return displayQuantity(total, math.Ceil)
}

// DeliveryText 将可净交付总量向下取整。先合并原始产量，不能逐星截尾再相加。
func DeliveryText(total float64) string {
	return displayQuantity(total, math.Floor)
}

// displayQuantity 仅消除整数附近的二进制运算噪声，与前端的 8 倍机器精度及绝对上限一致。
func displayQuantity(value float64, round func(float64) float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return "—"
	}
	nearest := math.Round(value)
	if nearest != 0 && math.Abs(value-nearest) <= min(1e-7, 8*0x1p-52*value) {
		value = nearest
	}
	if value == 0 {
		return "0"
	}
	return strconv.FormatFloat(round(value), 'f', 0, 64)
}
