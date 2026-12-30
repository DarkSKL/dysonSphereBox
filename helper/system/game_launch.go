package system

// 文件职责：通过 Steam 或本地程序启动戴森球计划游戏本体的进程启动辅助能力。
// 使用：EnvironmentService.OpenDysonSphereGame 读取并校验游戏目录后调用 LaunchGame。
// 边界：仅对匹配的 Steam 安装使用客户端，不修改配置、不安装 Mod、不等待游戏退出，也不通过 shell 或 explorer 间接执行。

import (
	"DysonSphereBox/utils"
	"DysonSphereBox/utils/dysonsphere"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// LaunchResult 描述启动戴森球计划游戏本体后的结果。
// 职责：携带是否启动、进程 PID 与面向调用方的中文提示文本。
// 使用：由 EnvironmentService.OpenDysonSphereGame 转换为前端 DTO 并写入审计日志。
// 边界：不保存进程句柄，也不代表游戏已完成加载或进入可交互状态。
type LaunchResult struct {
	// Started 职责：标识启动命令是否已成功执行；使用：结果展示与审计日志；边界：为 true 不代表进程持续存活。
	Started bool
	// ProcessID 职责：保存新启动游戏进程的 PID；使用：结果展示与审计日志；边界：Steam 代启或启动失败时为 0。
	ProcessID int
	// Message 职责：保存面向用户或模型的中文提示文本；使用：结果展示；边界：不包含命令行与本机完整路径。
	Message string
}

// LaunchGame 按已配置目录启动戴森球计划。
// 职责：校验游戏文件并提交启动命令，释放进程句柄。
// 使用：环境服务读取配置后调用。
// 边界：Steam 客户端 PID 不代表游戏 PID，提交后不等待游戏加载。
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

	command, viaSteam := gameLaunchCommand(gameDir, dysonsphere.SteamRootCandidates())
	target := filepath.Base(command.Path)
	if err := command.Start(); err != nil {
		return LaunchResult{}, fmt.Errorf("启动 %s 失败：%w", target, err)
	}
	processID := command.Process.Pid
	if err := command.Process.Release(); err != nil {
		return LaunchResult{}, fmt.Errorf("释放 %s 进程句柄失败：%w", target, err)
	}
	if viaSteam {
		return LaunchResult{Started: true, Message: "已向 Steam 发送戴森球计划启动请求"}, nil
	}

	return LaunchResult{
		Started:   true,
		ProcessID: processID,
		Message:   "已启动戴森球计划游戏",
	}, nil
}

// gameLaunchCommand 构造与配置目录对应的启动命令。
// 职责：按客户端逐一探测其管理的游戏目录，兼容其他磁盘上的 Steam 库。
// 使用：LaunchGame 校验游戏文件后调用。
// 边界：只使用绝对路径的客户端，未匹配时保留独立副本的直接启动方式。
func gameLaunchCommand(gameDir string, roots []string) (*exec.Cmd, bool) {
	for _, root := range roots {
		client := filepath.Join(root, "steam.exe")
		if !filepath.IsAbs(client) || !utils.FileExists(client) {
			continue
		}
		dir, err := dysonsphere.FindDir(dysonsphere.SearchOptions{SteamRoots: []string{root}})
		if err != nil || dir == "" || !strings.EqualFold(filepath.Clean(dir), filepath.Clean(gameDir)) {
			continue
		}
		cmd := exec.Command(client, "-applaunch", dysonsphere.SteamAppID)
		cmd.Dir = root
		return cmd, true
	}
	cmd := exec.Command(filepath.Join(gameDir, dysonsphere.ExeName))
	cmd.Dir = gameDir
	return cmd, false
}
