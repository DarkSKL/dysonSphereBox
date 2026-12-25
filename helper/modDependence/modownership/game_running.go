package modownership

// 文件职责：统一游戏目录变更前的运行占用提示。
// 使用：安装、卸载、启停和恢复到游戏目录的写入路径调用。
// 边界：不约束只读操作、库副本变更或纯记录清理，不代替归属锁和文件校验。

import (
	"errors"
	"path/filepath"

	"DysonSphereBox/helper/modDependence/winprocess"
)

// gameProcessRunning 职责：提供当前目录的进程检测入口。使用：隔离测试可在包内替换。边界：生产环境只读取进程状态。
var gameProcessRunning = winprocess.IsGameProcessRunning

// CheckGameNotRunning 职责：在游戏或本地服务器运行时拒绝写入。
// 使用：调用方传入已解析的 BepInEx 根。边界：不终止进程，查询失败沿用进程助手的放行策略。
func CheckGameNotRunning(bepInExRoot string) error {
	if gameProcessRunning(filepath.Dir(filepath.Clean(bepInExRoot))) {
		return errors.New("检测到戴森球计划正在运行，请先关闭游戏或本地联机服务器后再操作模组文件")
	}
	return nil
}
