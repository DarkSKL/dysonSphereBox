package petwindow

// 文件职责：管理悬浮宠物的全局快捷键和整窗鼠标穿透。
// 使用：STA 按协调层的 Enabled 注册或释放快捷键。
// 边界：快捷键注册失败时保持窗口可交互，避免穿透后失去恢复入口。

import "strconv"

// 职责：分配本线程的热键 ID；使用：RegisterHotKey 和 WM_HOTKEY；
// 边界：系统全局冲突由注册调用反馈。
const (
	// visibilityHotKeyID 标识临时收起与唤回键，隐藏时继续保留。
	visibilityHotKeyID = 1
	// passthroughHotKeyID 标识穿透切换键，收到时检查可见目标。
	passthroughHotKeyID = 2
	// defaultModifiers 两组都使用 Ctrl、Alt 和 MOD_NOREPEAT，防止长按连发。
	defaultModifiers = 0x4003
	// shiftModifiers 在默认键被占用时为整组增加 Shift。
	shiftModifiers = defaultModifiers | 0x0004
)

// 职责：保存一轮快捷键的真实占用情况；使用：由 STA 在启用、收回和退出时管理；
// 边界：临时隐藏不释放，普通收回只保留上次的组合供设置显示。
type shortcutPair struct {
	// attempted 防止冲突后每条窗口消息都重复注册。
	attempted bool
	// visibility 和 passthrough 分别表明本线程是否实际持有 P 和 O。
	visibility, passthrough bool
	// shift 表示已选键组是否带 Shift，部分成功时以唤回键为准。
	shift bool
}

// 职责：向当前线程申请一个全局热键；使用：选择键组；边界：不要求已创建窗口，不覆盖其他程序的键。
func registerShortcut(id, modifiers, letter uintptr) bool {
	ok, _, _ := registerHotKey.Call(0, id, modifiers, letter)
	return ok != 0
}

// 职责：归还当前线程的一个热键；使用：切换组合或关闭；边界：只对已经取得的编号调用。
func unregisterShortcut(id uintptr) {
	unregisterHotKey.Call(0, id)
}

// 职责：释放实际注册的组合；使用：试用下一组、普通收回和退出；边界：不清除最近一次选择的 Shift 状态。
func (keys *shortcutPair) release(drop func(uintptr)) {
	if keys.visibility {
		drop(visibilityHotKeyID)
	}
	if keys.passthrough {
		drop(passthroughHotKeyID)
	}
	*keys = shortcutPair{shift: keys.shift}
}

// 职责：为当前启用周期选择成对快捷键；使用：每次从收回状态转为启用时执行一次；
// 边界：不跨组混用，均不完整时只保留能唤回的 P，不保留无法配套使用的 O。
// 逻辑流：尝试默认组 => 释放部分成功的键 => 尝试 Shift 组 => 必要时取回先前可用的默认 P。
func (keys *shortcutPair) acquire(take func(uintptr, uintptr, uintptr) bool, drop func(uintptr)) {
	keys.attempted = true
	keys.visibility = take(visibilityHotKeyID, defaultModifiers, 'P')
	keys.passthrough = take(passthroughHotKeyID, defaultModifiers, 'O')
	if keys.visibility && keys.passthrough {
		keys.shift = false
		return
	}
	defaultP := keys.visibility
	keys.release(drop)
	keys.attempted = true
	keys.visibility = take(visibilityHotKeyID, shiftModifiers, 'P')
	keys.passthrough = take(passthroughHotKeyID, shiftModifiers, 'O')
	if keys.visibility {
		keys.shift = true
		return
	}
	if keys.passthrough {
		drop(passthroughHotKeyID)
		keys.passthrough = false
	}
	if defaultP && take(visibilityHotKeyID, defaultModifiers, 'P') {
		keys.visibility = true
		keys.shift = false
	}
}

// 职责：同步热键资格和失败提示；使用：在窗口分派间由 STA 调用；
// 边界：仅 Enabled 决定注册周期，Visible 为假时仍允许临时隐藏后的唤回。
func (host *windowHost) syncShortcuts() {
	keys := &host.shortcuts
	if !host.options.Enabled {
		if keys.attempted {
			keys.release(unregisterShortcut)
		}
		host.passthroughUnavailable = false
		// 收回结束本轮冲突，保留已选键组，下一轮再从默认组合开始申请。
		if host.shortcutError != "" {
			host.shortcutError = ""
			host.emit("shortcutError", "")
		}
		return
	}
	if !keys.attempted {
		previous := keys.shift
		keys.acquire(registerShortcut, unregisterShortcut)
		if !host.shortcutReported || previous != keys.shift {
			host.shortcutReported = true
			host.emit("shortcutShift", strconv.FormatBool(keys.shift))
		}
	}
	var message string
	switch {
	case !keys.visibility:
		message = "两组唤回快捷键均不可用，鼠标穿透已停用，请在盒子设置中恢复显示"
	case !keys.passthrough:
		key := "Ctrl+Alt+P"
		if keys.shift {
			key = "Ctrl+Alt+Shift+P"
		}
		message = "穿透快捷键不可用，鼠标穿透已停用，可用 " + key + " 隐藏或唤回"
	case host.passthroughUnavailable:
		message = "系统无法启用宠物鼠标穿透，已恢复交互"
	}
	if message != host.shortcutError {
		host.shortcutError = message
		host.emit("shortcutError", message)
	}
	if message != "" && host.options.Passthrough && !host.shortcutRejected {
		host.shortcutRejected = true
		host.emit("passthrough", "false")
	}
}

// 职责：转发已注册的线程热键；使用：消息循环按 WM_HOTKEY 分流；
// 边界：显隐由协调层统一裁决，连续两次切换被合并后也不残留本地隐藏标记。
func (host *windowHost) handleShortcut(id uintptr) {
	if !host.options.Enabled || !host.shortcuts.visibility {
		return
	}
	switch id {
	case visibilityHotKeyID:
		host.emit("toggleVisible", "")
	case passthroughHotKeyID:
		if host.options.Visible && host.shortcuts.passthrough && host.shortcutError == "" {
			host.emit("togglePassthrough", "")
		}
	}
}

// 职责：请求本次临时隐藏；使用：页面菜单或系统关闭消息；
// 边界：协调层返回 Visible 后再修改窗口，避免与同时到达的唤回请求竞争。
func (host *windowHost) manualHide() {
	if host.options.Enabled && host.options.Visible {
		host.emit("hide", "")
	}
}
