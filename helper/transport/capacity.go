package transport

// 文件职责：以精确有理数统一原版基础传送带每分钟额定容量；使用：所有蓝图模式、预检、统计和诊断；边界：不推测科技、堆叠或 Mod 倍率，不静默升级等级。

import (
	"fmt"
	"math/big"

	"DysonSphereBox/utils/exact"
)

// BeltCapacityRat 职责：以精确有理数返回选定等级单条独立带的每分钟额定容量；使用：蓝图物流规划、拆路和容量核验唯一权威入口；边界：仅接受等级 1..3，精确值为 360/1、720/1、1800/1 件每分钟。
func BeltCapacityRat(level int) (*big.Rat, error) {
	switch level {
	case 1:
		return exact.Int(360), nil
	case 2:
		return exact.Int(720), nil
	case 3:
		return exact.Int(1800), nil
	default:
		return nil, fmt.Errorf("传送带等级 %d 无效，支持 1 到 3", level)
	}
}

// BeltCapacityPerMinute 职责：返回选定等级单条独立带容量的兼容浮点投影；使用：历史接口与最终 DTO 兼容边界；边界：内部业务比较请使用 BeltCapacityRat。
func BeltCapacityPerMinute(level int) (float64, error) {
	capRat, err := BeltCapacityRat(level)
	if err != nil {
		return 0, err
	}
	return exact.Float64(capRat), nil
}
