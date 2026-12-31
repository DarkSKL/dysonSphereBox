//go:build !windows

package petwindow

// 文件职责：提供非 Windows 平台的安全降级。
// 使用：协调层可共用同一个 Run 入口。
// 边界：原生宿主只支持 Windows。

import "context"

// Run 职责：报告平台缺少悬浮宿主；使用：协调层调用；
// 边界：不发送终态事件，不创建窗口，已取消的调用直接返回。
func Run(ctx context.Context, _ func() (string, error), _ <-chan Options, _ *SurfaceQueue, _ func(string, string)) error {
	if ctx.Err() != nil {
		return nil
	}
	return hostFailure("悬浮宠物仅支持 Windows")
}
