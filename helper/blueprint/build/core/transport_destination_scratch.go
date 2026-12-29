package build

// 文件职责：复用一次精确布线内相邻多目标搜索的目标表。
// 使用：仅供当前路由环境中的串行搜索独占。边界：目标、后缀和临时证明均不能被下一次查询直接沿用。

// transportDestinationScratch 职责：保存目标去重表、单轮闭域证据及后缀。使用：主路搜索开始时重置。边界：超大目标集合走相同逻辑但不保留其容量。
type transportDestinationScratch struct {
	// potentials 和 visible 仅在走廊势场有效时使用；本轮活跃的目标槽在读取前逐个重算。
	potentials []float64
	visible    []bool
	goals      []vector
	index      map[vector]int
	proofs     transportGoalProofs
	suffixes   []transportDestination
}

// reset 职责：清空上一轮的临时状态，按需扩容。使用：每次搜索处理第一个目标前调用。边界：单目标查询继续禁用共享证明，目标指针只在当前搜索期使用。
func (s *transportDestinationScratch) reset(n int) {
	if cap(s.goals) < n {
		s.goals = make([]vector, n)
		s.suffixes = make([]transportDestination, n)
	} else {
		clear(s.suffixes)
	}
	if s.index == nil {
		s.index = make(map[vector]int, n)
	} else {
		clear(s.index)
	}
	if n > 1 && s.proofs == nil {
		s.proofs = make(transportGoalProofs)
	} else {
		clear(s.proofs)
	}
}
