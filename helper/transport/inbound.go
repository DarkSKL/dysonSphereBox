package transport

// 文件职责：核算物料去程尚未核销的整船订单。使用：收货工地、实体货槽与逐塔配对。边界：不借用最后一船过量发货或不同槽的零头。

import (
	"fmt"
	"math"
)

// WholeVesselCargo 职责：识别倍率折算后的整船件数。使用：船运规划、去程预订和实物货槽复核。
// 边界：只接受前后端都能精确表示的正整数。为两个输入的二进制转换和一次乘法保留两倍机器精度，
// 绝对误差最多为千万分之一件，不能把实际的小数载量按整船发运。
func WholeVesselCargo(value float64) (float64, bool) {
	whole := math.Round(value)
	if !(whole >= 1 && whole < 1<<53 && math.Abs(value-whole) <= min(1e-7, 2*0x1p-52*value)) {
		return 0, false
	}
	return whole, true
}

// InboundBatches 职责：将同源同目的同货航线的去程物量向上取整。使用：汇总每条航线后分别计算。边界：只接受正流量的有效派遣。
func InboundBatches(rate, outboundSeconds, cargo float64) (int, error) {
	cargo, ok := WholeVesselCargo(cargo)
	if !ok {
		return 0, fmt.Errorf("收货航线的单船载货件数必须是正整数")
	}
	batches := math.Ceil(rate * outboundSeconds / 60 / cargo)
	if !(rate > 0 && outboundSeconds > 0 && batches > 0 && batches < float64(math.MaxInt)) {
		return 0, fmt.Errorf("收货航线的速率、去程航时或整船预订量无效")
	}
	return int(batches), nil
}

// SlotBatches 职责：给出独立货槽能接收的完整船次。使用：估算及实物复核。边界：无效参数和装不下一船的槽均不贡献容量。
func SlotBatches(capacity int, cargo float64) int {
	cargo, ok := WholeVesselCargo(cargo)
	if !ok {
		return 0
	}
	batches := float64(capacity) / cargo
	if capacity <= 0 || !(batches >= 1 && batches < float64(math.MaxInt)) {
		return 0
	}
	return int(batches)
}
