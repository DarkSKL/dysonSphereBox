package gamebridge

// 文件职责：汇总可连接的游戏进程与插件安装状态。
// 使用：仅在管理器断开连接时检测。边界：不启动进程，不读取存档，不把服务器或 SDK 当作游戏桥。

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ProcessStatus 职责：描述普通游戏实例；使用：选择监听时机与展示安装状态；边界：进程和磁盘状态不能证明握手成功。
type ProcessStatus struct {
	// GameRunning 职责：指示已确认的普通进程，决定是否允许发布端点。
	GameRunning bool `json:"gameRunning"`
	// GameDir 职责：保存实际进程目录，无法获取时回退到已配置目录。
	GameDir string `json:"gameDir"`
	// BridgeInstalled 职责：指示发现主程序集，不代表插件已成功加载。
	BridgeInstalled bool `json:"bridgeInstalled"`
	// PIDs 职责：按序展示普通游戏进程，不能作为连接认证依据。
	PIDs []uint32 `json:"pids"`
}

// gameProcess 职责：保留最小进程信息；使用：平台实现过滤后汇总；边界：不保留命令行或句柄。
type gameProcess struct {
	pid uint32
	dir string
}

// nativeDetector 职责：缓存离线插件探测；使用：单次守护循环独占；边界：进程启动后重新核实磁盘。
type nativeDetector struct {
	dir string // 最近一次探测的实际路径，离线时避免重复遍历。
	dll string // 插件存在时只核实已知文件，移动或删除后才重扫。
}

// detect 职责：合并原生进程和插件证据；使用：断线低频复检；边界：离线时同一目录不反复遍历插件树。
// 逻辑流：过滤无头服，优先选择已配置的运行实例，再在实际目录寻找桥接程序集。
func (d *nativeDetector) detect(ctx context.Context, configuredDir string) (ProcessStatus, error) {
	games, err := runningGames(ctx)
	status := ProcessStatus{GameRunning: len(games) > 0}
	for _, game := range games {
		status.PIDs = append(status.PIDs, game.pid)
		if game.dir != "" && (status.GameDir == "" || strings.EqualFold(game.dir, configuredDir)) {
			status.GameDir = game.dir
		}
	}
	if status.GameDir == "" {
		status.GameDir = configuredDir
	}
	slices.Sort(status.PIDs)
	if status.GameDir != d.dir {
		d.dir, d.dll = status.GameDir, findBridge(ctx, status.GameDir)
	} else if status.GameRunning {
		if info, err := os.Lstat(d.dll); d.dll == "" || err != nil || !info.Mode().IsRegular() {
			d.dll = findBridge(ctx, status.GameDir)
		}
	}
	status.BridgeInstalled = d.dll != ""
	return status, err
}

// findBridge 职责：识别标准包和自定义子目录；使用：检测 BepInEx 插件；边界：不跟随目录链接，不把同名空目录和 SDK 当作主程序集。
func findBridge(ctx context.Context, dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	const assembly = "DysonSphereBox.Bridge.dll"
	root := filepath.Join(dir, "BepInEx", "plugins")
	var found string
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if err == nil && entry.Type().IsRegular() && strings.EqualFold(entry.Name(), assembly) {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	return found
}
