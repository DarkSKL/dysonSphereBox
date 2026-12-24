package system

// 文件职责：提供直接启动戴森球计划游戏本体的进程启动辅助能力。
// 使用：EnvironmentService.OpenDysonSphereGame 读取并校验游戏目录后调用 LaunchGame。
// 边界：只直接启动 DSPGAME.exe，不修改配置、不安装 Mod、不等待游戏退出，也不通过 shell 或 explorer 间接执行。

import (
	"DysonSphereBox/utils"
	"DysonSphereBox/utils/dysonsphere"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// LaunchResult 描述启动戴森球计划游戏本体后的结果。
// 职责：携带是否启动、进程 PID 与面向调用方的中文提示文本。
// 使用：由 EnvironmentService.OpenDysonSphereGame 转换为前端 DTO 并写入审计日志。
// 边界：不保存进程句柄，也不代表游戏已完成加载或进入可交互状态。
type LaunchResult struct {
	// Started 职责：标识启动命令是否已成功执行；使用：结果展示与审计日志；边界：为 true 不代表进程持续存活。
	Started bool
	// ProcessID 职责：保存新启动游戏进程的 PID；使用：结果展示与审计日志；边界：启动失败时为 0。
	ProcessID int
	// Message 职责：保存面向用户或模型的中文提示文本；使用：结果展示；边界：不包含命令行与本机完整路径。
	Message string
}

// LaunchGame 直接启动指定游戏目录中的 DSPGAME.exe。
// 职责：确认可执行文件存在且不是目录后，以游戏目录为工作目录启动进程并立即释放进程句柄。
// 使用：EnvironmentService.OpenDysonSphereGame 在取得归一化游戏目录后调用。
// 边界：缺少 DSPGAME.exe 时返回明确错误；不等待游戏退出、不修改配置，也不通过 shell 或 explorer 间接执行。
// 逻辑流：1. 拼接 DSPGAME.exe 路径 => 2. 检查目标存在且不是目录 => 3. 以游戏目录为工作目录调用 Start => 4. 释放进程句柄并返回 PID 与提示文本。
func LaunchGame(gameDir string) (LaunchResult, error) {
	gameDir = utils.CleanPath(gameDir)
	if gameDir == "" {
		return LaunchResult{}, errors.New("未配置有效的游戏目录，请先在游戏设置中配置")
	}

	exePath := filepath.Join(gameDir, dysonsphere.ExeName)
	info, err := os.Stat(exePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return LaunchResult{}, fmt.Errorf("未找到 %s", dysonsphere.ExeName)
		}
		return LaunchResult{}, fmt.Errorf("检查 %s 失败：%w", dysonsphere.ExeName, err)
	}
	if info.IsDir() {
		return LaunchResult{}, fmt.Errorf("未找到 %s", dysonsphere.ExeName)
	}

	command := exec.Command(exePath)
	command.Dir = gameDir
	if err := command.Start(); err != nil {
		return LaunchResult{}, fmt.Errorf("启动 %s 失败：%w", dysonsphere.ExeName, err)
	}
	processID := command.Process.Pid
	if err := command.Process.Release(); err != nil {
		return LaunchResult{}, fmt.Errorf("释放 %s 进程句柄失败：%w", dysonsphere.ExeName, err)
	}

	return LaunchResult{
		Started:   true,
		ProcessID: processID,
		Message:   "已启动戴森球计划游戏",
	}, nil
}
