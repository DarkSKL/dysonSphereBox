//go:build !windows

package gamebridge

// 文件职责：非 Windows 平台提供无副作用的离线降级。
// 使用：非 Windows 桌面按离线状态运行。边界：不调用系统脚本或推测游戏正在运行。

import "context"

// runningGames 职责：返回空进程集；使用：非 Windows 探测；边界：保留上下文取消。
func runningGames(ctx context.Context) ([]gameProcess, error) { return nil, ctx.Err() }
