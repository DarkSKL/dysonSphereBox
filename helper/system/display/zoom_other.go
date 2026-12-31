//go:build !windows

package display

// 文件职责：为非 Windows 构建目标提供界面缩放宿主能力的空实现占位。
// 使用：在跨平台编译或静态分析时满足 helper/system/display 包符号契约。
// 边界：固定返回 supported=false, err=nil，不执行任何原生窗口调用。

import "context"

// ApplyZoomFactor 在非 Windows 环境下返回不支持原生 WebView2 缩放。
// 职责：保持与 Windows 实现一致的函数签名，避免非 Windows 编译失败。
// 使用：由 DisplayService 间接调用。
// 边界：不修改任何窗口状态，也不报错阻断配置持久化。
func ApplyZoomFactor(_ context.Context, _ float64) (supported bool, err error) {
	return false, nil
}

// GetZoomFactor 在非 Windows 环境下返回默认 1.0 倍率与未支持标记。
// 职责：保持与 Windows 实现一致的函数签名。
// 使用：由 DisplayService 查询宿主能力时调用。
// 边界：固定返回 factor=1, supported=false, err=nil。
func GetZoomFactor(_ context.Context) (factor float64, supported bool, err error) {
	return 1, false, nil
}
