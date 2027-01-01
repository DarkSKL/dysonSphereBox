package system

// 文件职责：汇总主控运行状态，提供启动游戏的受控入口。使用：由盒子工具插件注册。边界：启动仍走原系统服务及 Mod 权限。

import (
	"context"
	"strings"

	"DysonSphereBox/agent/toolkit"
	"DysonSphereBox/core"
	"DysonSphereBox/service/environment"
	"DysonSphereBox/service/modDependence"
	systemService "DysonSphereBox/service/system"
)

// Tools 职责：保存运行状态依赖。使用：按需查询服务。边界：工具计数是宿主提供的只读回调。
type Tools struct {
	Logs              *systemService.LogService              // Logs 只读日志索引和采集健康摘要。
	SystemEnvironment *systemService.EnvironmentService      // SystemEnvironment 通过系统服务启动已配置的游戏。
	Environment       *environment.EnvironmentManagerService // Environment 使用已注册的资源库服务处理条目和操作记录。
	Headless          *modDependence.HeadlessService         // Headless 使用既有无头服配置和进程管理。
	ToolCount         func() int                             // ToolCount 按需读取当前有效的工具数，注册期间不调用。
	Write             func() error                           // Write 每次写入前复核所属权限域，缺席时拒绝。
}

// ToolGetAppStatus 职责：汇总版本、配置和可用工具数。使用：按需读取状态。边界：可选服务失败时保留其他有效读数。
func (s Tools) ToolGetAppStatus() toolkit.Handler {
	return toolkit.AdaptEmpty(toolkit.AdaptOptions{}, func(context.Context) (map[string]any, error) {
		count := 0
		if s.ToolCount != nil {
			count = s.ToolCount()
		}
		gameDir := ""
		if value, err := core.InitConfigUnit("Game", "StartupFilePath").Get(); err == nil {
			gameDir = strings.TrimSpace(value)
		}
		result := map[string]any{
			"version": core.Version, "gameDirConfigured": gameDir != "", "toolCount": count,
		}
		if s.Environment != nil {
			if overview, err := s.Environment.GetOverview(); err == nil {
				result["libraryCounts"] = overview.LibraryCounts
			} else {
				result["environmentError"] = err.Error()
			}
		}
		if s.Headless != nil {
			if status, err := s.Headless.GetEnvironmentStatus(); err == nil && status != nil {
				result["headless"] = map[string]any{
					"ready": status.Ready, "processRunning": status.ProcessRunning, "processId": status.ProcessID,
					"hostPort": status.HostPort, "serverArchive": status.ServerArchive,
					"nebulaReady": status.NebulaReady, "portListening": status.PortListening,
				}
			} else if err != nil {
				result["headlessError"] = err.Error()
			}
		}
		return result, nil
	}, nil)
}

// ToolOpenGame 职责：启动已配置的游戏。使用：先检查 Mod 写入授权。边界：路径判断与审计均交由系统服务。
func (s Tools) ToolOpenGame() toolkit.Handler {
	return toolkit.AdaptEmpty(toolkit.AdaptOptions{BeforeDecode: toolkit.Authorized(s.Write), Guard: toolkit.Require(s.SystemEnvironment != nil, "游戏环境服务不可用")}, func(context.Context) (map[string]any, error) {
		result, err := s.SystemEnvironment.OpenDysonSphereGame()
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"started": result.Started, "processId": result.ProcessID,
			"message": result.Message,
		}, nil
	}, nil)
}
