package runtime

// 文件职责：按会话的助手类型选择工具循环参数。
// 使用：每次启动对话循环时取一次值。边界：不改变工具权限和无进展保护。

import agentConstant "DysonSphereBox/agent/constant"

// Profile 描述单次运行的轮数预算，轮次从 1 开始。
type Profile struct {
	MaxToolRounds int // 包含最后一次模型请求。
	WrapUpRounds  int // 最后几轮提示模型收尾，不追加请求。
}

// ProfileFor 返回独立的运行参数，旧会话和未知类型沿用盒子助手预算。
func ProfileFor(assistantType string) Profile {
	if assistantType == "game" {
		return Profile{MaxToolRounds: agentConstant.GameMaxToolRounds, WrapUpRounds: 2}
	}
	return Profile{MaxToolRounds: agentConstant.BoxMaxToolRounds, WrapUpRounds: 2}
}
