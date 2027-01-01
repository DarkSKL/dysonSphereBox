package system

// 文件职责：构造游戏目录加载、自动定位、用户选择与游戏启动相关的审计日志。
// 使用：由 EnvironmentService 和 App.SelectDysonSphereDirectory 在路径或启动流程结束后调用。
// 边界：只记录流程结果，不查找路径、不保存配置、不启动进程，也不等待游戏退出。

import systemModel "DysonSphereBox/constant/logging"

// RecordGamePathSuccess 记录游戏目录加载或初始化成功事件。
// 职责：写入游戏目录加载、自动定位或用户选择成功的审计日志。
// 使用：EnvironmentService 和 App.SelectDysonSphereDirectory 在获得有效游戏目录后调用。
// 边界：不校验路径结构，调用方应先完成路径归一化或校验。
func RecordGamePathSuccess(event string, content string, dirPath string, source string) {
	RecordLogSilently(LogEntry{
		Namespace: "system.environment." + event,
		Source:    "backend.environment",
		Reason:    "业务流程返回以下结果，原始证据见 data",
		Handler:   "Unknown",
		Level:     systemModel.Info,
		Action:    content,
		Data: map[string]interface{}{
			"dirPath": dirPath,
			"source":  source,
		},
	})
}

// RecordGamePathFailure 记录游戏目录加载、初始化或选择失败事件。
// 职责：写入游戏目录加载、自动定位或用户选择失败的审计日志。
// 使用：EnvironmentService 和 App.SelectDysonSphereDirectory 在路径读取、选择或保存失败后调用。
// 边界：只记录错误和候选路径，不尝试修复配置。
func RecordGamePathFailure(event string, content string, err error, dirPath string) {
	RecordLogSilently(LogEntry{
		Namespace: "system.environment." + event,
		Source:    "backend.environment",
		Reason:    "业务流程返回以下结果，原始证据见 data",
		Handler:   "Unknown",
		Level:     systemModel.Error,
		Action:    content,
		Data: map[string]interface{}{
			"dirPath": dirPath,
		},
		Error: errorText(err),
	})
}

// RecordGameLaunchSuccess 记录启动戴森球计划游戏成功事件。
// 职责：写入游戏启动请求提交成功的环境审计日志，并记录游戏目录与进程 PID。
// 使用：EnvironmentService.OpenDysonSphereGame 在 LaunchGame 成功后调用。
// 边界：只记录启动结果，不启动进程、不校验路径，也不等待游戏退出。
func RecordGameLaunchSuccess(dirPath string, result LaunchResult) {
	RecordLogSilently(LogEntry{
		Namespace: "system.environment.gameLaunch",
		Source:    "backend.environment",
		Reason:    "游戏启动请求已处理，进程句柄已释放，不等待游戏退出",
		Handler:   "User",
		Level:     systemModel.Info,
		Action:    result.Message,
		Data: map[string]interface{}{
			"dirPath":   dirPath,
			"started":   true,
			"processId": result.ProcessID,
		},
	})
}

// RecordGameLaunchFailure 记录启动戴森球计划游戏失败事件。
// 职责：写入游戏本体启动失败的环境审计日志并保留原始错误文本。
// 使用：EnvironmentService.OpenDysonSphereGame 在配置无效、缺少 DSPGAME.exe 或启动失败后调用。
// 边界：只记录候选目录与错误，不修复配置、不重试启动，也不修改进程状态。
func RecordGameLaunchFailure(content string, err error, dirPath string) {
	RecordLogSilently(LogEntry{
		Namespace: "system.environment.gameLaunch",
		Source:    "backend.environment",
		Reason:    "游戏启动流程返回错误，未推断根因",
		Handler:   "User",
		Level:     systemModel.Error,
		Action:    content,
		Data: map[string]interface{}{
			"dirPath": dirPath,
		},
		Error: errorText(err),
	})
}
