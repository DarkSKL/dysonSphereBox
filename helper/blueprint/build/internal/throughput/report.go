package throughput

// 文件职责：隔离成图余量复核与调整候选的准入范围。使用：只读评估最终实物。
// 边界：不借存量补足产能，回流需先启动。喷涂、未知原型及不能建立完整有向连接的图均不作保证。

import (
	"context"
	"math/big"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// evaluationOptions 职责：区分拟变动、已变动复核与成品报告。使用：每次创建独立的运输网络。边界：仅三处公开入口构造，报告不进入择优。
type evaluationOptions struct {
	// suggest 职责：允许加入替代设备弧。使用：仅用于未调档的原图。边界：不改变既有建筑。
	suggest bool
	// before 职责：标明已完成的分拣器改动。使用：核对原来与当前的支路能力。边界：只在修改复核时传入。
	before []Transfer
	// reporting 职责：提供当前任务已冻结的原版配方。使用：只读核对成图。边界：不用于升降档、并联合并或均分建议。
	reporting *loadReview
}

// recycleRecipe 职责：识别两种需还原毛流的回流配方。使用：仅对已核实的原版工艺分开处理输入和输出。边界：不据此修改机器或生成启动所需的原料。
func recycleRecipe(id int) bool { return id == 58 || id == 121 }

// CapacityReport 职责：保存已验证分配与机器负荷差异最大的一条生产线。使用：仅向成品说明提供数据。
// 边界：只展示一种可行分配，不证明游戏会按此分流。建筑均为实际记录编号，叠层设备用底座表示整组。
type CapacityReport struct {
	// Feasible 职责：记录给定运输比例下是否有完整可行流。使用：作为其余字段的前提。边界：否仅表示未确认。
	Feasible bool
	// LocalStockSlots 职责：记录本次余量证明覆盖的同塔仓储槽数。使用：区分实物闭环与机队配送。边界：没有有效解时为零。
	LocalStockSlots int
	// SplitLines 职责：不同机组需按不同负荷运行的工序数。使用：区分均匀与非均匀的分配样例。边界：同工序多物料算一次。
	SplitLines int
	// Production 职责：记录示例工序索引。使用：界面显示时加一。边界：仅在存在非均匀分配时有效。
	Production int
	// Light 和 Heavy 职责：给出可行分配中负荷最轻与最重的机组编号。使用：与成图实体对齐。边界：不同叠层高度按单层折算。
	Light, Heavy int
	// Minimum 与 Maximum 职责：换算设备运行负荷。使用：仅用于成图展示。边界：求解与判定始终使用有理数，浮点不参与准入。
	Minimum, Maximum float64
}

// loadReview 职责：记录一次只读成图核验的上下文。使用：仅在全量求流通过后写入说明。边界：不共享到其他成图或调档工作流。
type loadReview struct {
	// dataset 职责：保留当前任务的原型。使用：重验回流配方。边界：只读。
	dataset *quant.Dataset
	// lines 职责：对齐物理机组与量化工序。使用：定位分担示例的建筑。边界：用工序号关联，不按绑定先后假定顺序。
	lines []Line
	// result 职责：汇总一份已核实的负荷示例。使用：交付成图说明。边界：仅在成功后读取。
	result CapacityReport
}

// describeSplit 职责：把可行流中的逐机速率换算为各机组工作负荷。使用：只有等负荷复核未通过而重新分配通过时调用。
// 边界：将同一产线的所有物料按首个物料复算一次，底座按整组满载能力折算，不把物流分流视为游戏内调度指令。
func (c *circuit) describeSplit(trial *circuit) {
	review := c.reporting
	if review == nil {
		return
	}
	rows := make([][]int, len(review.lines))
	for _, l := range review.lines {
		rows[l.Production] = l.Machines
	}
	last := -1
	var spread big.Rat
	for _, m := range c.groups {
		if m.line == last {
			continue
		}
		last = m.line
		a, b := -1, -1
		j := m.first
		var low, high big.Rat
		for _, i := range rows[m.line] {
			if c.sites[i].origin != i {
				continue
			}
			var load big.Rat
			load.Mul(c.terminals[j].rate, m.margin)
			load.Quo(trial.terminals[j].rate, &load)
			if a < 0 || load.Cmp(&low) < 0 {
				a = i
				low.Set(&load)
			}
			if b < 0 || load.Cmp(&high) > 0 {
				b = i
				high.Set(&load)
			}
			j++
		}
		if a == b {
			continue
		}
		review.result.SplitLines++
		var delta big.Rat
		delta.Sub(&high, &low)
		if delta.Cmp(&spread) > 0 {
			spread.Set(&delta)
			review.result.Production = m.line
			review.result.Light, review.result.Heavy = a, b
			review.result.Minimum, _ = low.Float64()
			review.result.Maximum, _ = high.Float64()
		}
	}
}

// ReportCapacity 职责：按成图中的设备和指定负载比例核对计划流。使用：受信量化与已通过终检的整图。
// 边界：普通仓和液罐入出守恒，回流以实际机器毛流计，仅说明稳态分流可行，不能代替库存启动、实际分配或外部供应验证。
func ReportCapacity(ctx context.Context, records []blueprint.Building, plan quant.Result, lines []Line, ports []Port, percent int, dataset *quant.Dataset) CapacityReport {
	if dataset == nil {
		return CapacityReport{}
	}
	review := &loadReview{dataset: dataset, lines: lines}
	_, ok := evaluate(ctx, records, plan, lines, ports, percent, evaluationOptions{reporting: review})
	if !ok {
		return CapacityReport{}
	}
	review.result.Feasible = true
	return review.result
}
