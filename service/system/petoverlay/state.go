package petoverlay

// 文件职责：定义宠物状态事件，并处理主窗与悬浮之间的显示策略。
// 使用：协调器串行应用主窗观察结果、用户动作和原生回执。
// 边界：本文件不读写数据库，不向主窗或悬浮窗口发送消息。

import "time"

// petMainWindowState 职责：描述 Win32 主窗的观察结果；使用：显示策略决策；边界：未知状态不能触发自动放出。
type petMainWindowState uint8

// 职责：区分启动未显示、已显示和最小化；使用：由平台观察器填写；边界：普通失焦不算最小化。
const (
	// petMainWindowUnknown 表示未定位到已显示的主窗。
	petMainWindowUnknown petMainWindowState = iota
	// petMainWindowOpen 表示主窗已显示且没有最小化。
	petMainWindowOpen
	// petMainWindowMinimised 表示 Windows 确认主窗最小化。
	petMainWindowMinimised
)

// petOverlayState 职责：提供主前端消费的完整状态；使用：通过 box-pet:state 广播；边界：不包含工具快照。
type petOverlayState struct {
	// Enabled 表示是否允许宠物功能运行。
	Enabled bool `json:"enabled"`
	// Independent 表示用户是否选择独立悬浮，显式返回盒子只收回当前悬浮。
	Independent bool `json:"independent"`
	// Passthrough 表示当前生效的鼠标穿透偏好，快捷键失败会使其关闭。
	Passthrough bool `json:"passthrough"`
	// Size 职责：同步球体档位；使用：设置页显示当前选择；边界：只允许 small、medium、large。
	Size string `json:"size"`
	// Visible 表示已收到原生实际可见的回执。
	Visible bool `json:"visible"`
	// Supported 表示当前构建是否提供悬浮宿主。
	Supported bool `json:"supported"`
	// Hidden 表示用户已暂时隐藏这次悬浮，区别于自动收回。
	Hidden bool `json:"hidden"`
	// Error 提供可展示的操作错误，不携带原始数据库错误。
	Error string `json:"error"`
	// ShortcutShift 职责：标记最近一次注册的组合是否带 Shift；使用：主窗提示；边界：普通收回保留，由宿主重新注册时更新。
	ShortcutShift bool `json:"shortcutShift"`
	// ShortcutError 提供原生快捷键的降级说明。
	ShortcutError string `json:"shortcutError"`
}

// petOverlayPolicy 职责：管理目标可见性；使用：协调线程处理主窗和用户动作；边界：实际可见性仍由原生回执维护。
type petOverlayPolicy struct {
	petOverlayState
	// mainWindow 保留最近一次已确认的可见或最小化状态。
	mainWindow petMainWindowState
	// missing 遇到无效句柄时暂停显示，保留上次状态用于识别下一次真正的恢复。
	missing bool
	// requested 记住当次主动放出，独立模式可以跨主窗恢复保留。
	requested bool
	// restoreUntil 覆盖异步 Win32 恢复期间的旧最小化状态，并限制失败时的抑制时间。
	restoreUntil time.Time
	// retryRestore 在主窗持续最小化时允许一次补投，成功、超时或手动放出即失效。
	retryRestore time.Time
}

// observe 职责：按真实主窗状态切换显示策略；使用：每次窗口采样后调用；边界：未知状态不触发放出或归位。
// 逻辑流：1. 区分未找到窗口和真实切换 => 2. 恢复成功或超时后结束等待 => 3. 独立模式只在新一轮最小化时重新放出。
func (p *petOverlayPolicy) observe(state petMainWindowState, now time.Time) {
	p.missing = state == petMainWindowUnknown
	if state == petMainWindowOpen || !now.Before(p.restoreUntil) {
		p.restoreUntil, p.retryRestore = time.Time{}, time.Time{}
	}
	if p.missing {
		return
	}
	if state != p.mainWindow && p.mainWindow != petMainWindowUnknown && !p.Independent {
		p.Hidden = false
		p.requested = false
	}
	p.mainWindow = state
	if p.Enabled && p.Independent && state == petMainWindowMinimised && p.restoreUntil.IsZero() {
		// 显式返回只结束上一次独立悬浮，下一次最小化或恢复失败后仍可留在桌面。
		p.requested = true
	}
}

// wantVisible 职责：计算当前显示目标；使用：生成宿主更新和处理快捷键；边界：实际可见性只由宿主回执确认。
func (p *petOverlayPolicy) wantVisible() bool {
	return p.Supported && p.Enabled && !p.missing && p.mainWindow != petMainWindowUnknown &&
		!p.Hidden && p.restoreUntil.IsZero() && (p.requested || p.mainWindow == petMainWindowMinimised)
}

// returnToMain 职责：收回本次悬浮；使用：显式返回盒子；边界：保留独立偏好，等待异步恢复时抑制旧的最小化观察。
func (p *petOverlayPolicy) returnToMain(now time.Time) {
	p.requested, p.Hidden = false, false
	if p.mainWindow == petMainWindowMinimised {
		p.retryRestore = now.Add(500 * time.Millisecond)
		p.restoreUntil = now.Add(1500 * time.Millisecond)
	}
}
