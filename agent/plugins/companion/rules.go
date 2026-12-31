package companion

// 文件职责：将只读信号按固定优先级转换为球体表情。
// 使用：每次状态变化时纯内存判定。边界：不调用模型，不执行工具，所有表情由前端真实目录回归校验。

import "time"

// State 职责：保存最新旁路输出；使用：主窗和悬浮窗共享；边界：建议只作文本，不表示已执行。
type State struct {
	SessionID   string   `json:"sessionId"`   // 限定建议归属。
	Expression  string   `json:"expression"`  // 渲染器表情标识。
	Hint        string   `json:"hint"`        // 短状态提示。
	Suggestions []string `json:"suggestions"` // 至多三条建议。
	Source      string   `json:"source"`      // rule 或 model。
	UpdatedAt   int64    `json:"updatedAt"`   // 同一宿主的变化时间。
}

// Signals 职责：提供当前只读事实；使用：从宿主内存捕获；边界：不传控制权、操作参数或模型密钥。
type Signals struct {
	ApprovalUntil int64  // 最近一张待批单的到期时间，按需触发一次刷新。
	SessionID     string // 活跃聊天。
	Status        string // Fast 工作状态。
	Running       bool   // 本轮仍在运行。
	Threat        bool   // 已确认敌情。
	Pending       bool   // 待审批操作。
	LowEnergy     bool   // 机甲能量低于两成。
	Shortage      bool   // 本地电网缺电。
}

// pulse 职责：限制一次性反馈持续时间；使用：到期只触发一次重算；边界：不能覆盖高优先级状态。
type pulse struct {
	name  string
	until time.Time
}

// evaluate 职责：按敌情、审批、事件、供电、Fast 和空闲的顺序求值；使用：监听协程；边界：仅在低优先状态允许模型表情。
func evaluate(x Signals, event pulse, model State, now time.Time) State {
	s := State{SessionID: x.SessionID, Source: "rule", Suggestions: []string{}}
	active := now.Before(event.until)
	switch {
	case x.Threat:
		s.Expression, s.Hint = "scared", "黑雾警报，请先处理敌情"
	case x.Pending:
		s.Expression, s.Hint = "alerting", "有游戏操作等待确认"
	case active && event.name == "tech_unlocked":
		s.Expression, s.Hint = "celebrate", "新科技已解锁"
	case active && event.name == "planet_changed":
		s.Expression, s.Hint = "curious", "已抵达新星球"
	case x.LowEnergy:
		s.Expression, s.Hint = "lowPower", "机甲能量不足 20%"
	case x.Shortage:
		s.Expression, s.Hint = "overload", "本地电网供电不足"
	case x.Status == "error":
		s.Expression, s.Hint = "sad", "上次回复遇到问题"
	case x.Running && x.Status == "calling_tool":
		s.Expression, s.Hint = "working", "正在调用工具"
	case x.Running:
		s.Expression, s.Hint = "thinking", "正在思考"
	default:
		s.Expression, s.Hint = "idle", "在这里陪你"
		if active && event.name == "answered" {
			s.Expression, s.Hint = "happy", "回复已完成"
		}
		if model.Source == "model" && x.SessionID != "" && model.SessionID == x.SessionID {
			s.Source, s.Suggestions = "model", model.Suggestions
			if active && event.name == "answered" {
				s.Expression = model.Expression
			}
		}
	}
	return s
}
