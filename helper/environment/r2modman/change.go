package r2modman

// 文件职责：在 Profile 锁作用域内编排变更与中断恢复。
// 使用：环境服务已确认所选 Profile 后调用。
// 边界：依赖计划和文件提交分开，未确认范围不会持久化。

import "errors"

// SetEnabled 职责：启用模组或独立禁用。使用：无需联动确认的旧入口。边界：联动禁用由 SetEnabledWithPlan 接收完整确认清单。
func SetEnabled(path, name string, enabled bool) error {
	return SetEnabledWithPlan(path, name, enabled, nil)
}

// SetEnabledWithPlan 职责：执行启用或已确认的联动禁用。使用：所选 Profile 的 Wails 启停入口。边界：根据最新清单重算影响范围。
func SetEnabledWithPlan(path, name string, enabled bool, confirmedNames []string) error {
	return changeProfile(path, name, enabled, false, confirmedNames)
}

// Remove 职责：移除允许独立移除的包并保留备份。使用：所选 Profile 的移除入口。边界：依赖者、框架、core 和 STATE 布局受保护。
func Remove(path, name string) error { return changeProfile(path, name, false, true, nil) }

// 职责：持锁恢复、确认新计划并执行。使用：所有 Profile 写操作。边界：遇到无法判定的外部改动时保留恢复日志。
func changeProfile(path, name string, enabled, remove bool, confirmedNames []string) error {
	root, err := ValidateProfile(path)
	if err != nil {
		return err
	}
	unlock, err := acquireProfileLock(root)
	if err != nil {
		return err
	}
	defer unlock()
	if err := recoverLocked(root); err != nil {
		return err
	}
	doc, err := readManifest(root)
	if err != nil {
		return err
	}
	plan, err := planProfileChange(doc, name, enabled, remove, confirmedNames)
	if err != nil || plan == nil {
		return err
	}
	if err := persistPlan(root, *plan); err != nil {
		return err
	}
	if err := applyMoves(root, plan.journal); err != nil {
		return errors.Join(err, recoverLocked(root))
	}
	return recoverLocked(root)
}
