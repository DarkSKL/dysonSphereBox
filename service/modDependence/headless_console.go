package modDependence

// 文件职责：提供开服工作台的日志读取、导出和存档候选列表绑定。
// 使用：开服页通过 HeadlessService 获取只读日志与存档联想。
// 边界：不提供游戏内踢人或延迟管理，不修改存档，选择取消不落盘。

import (
	"errors"
	"fmt"
	"os"
	"time"

	"DysonSphereBox/core"
	headlessAudit "DysonSphereBox/helper/modDependence/audit/headless"
	"DysonSphereBox/helper/modDependence/gamepath"
	"DysonSphereBox/helper/modDependence/headless"
	"DysonSphereBox/helper/modDependence/headless/console"
	headlessContract "DysonSphereBox/helper/modDependence/headless/contract"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ReadServerLog 职责：获取固定日志尾部；使用：开服页自动刷新；边界：只允许 bepinex/unity 来源，未配置目录或无文件时返回空态，保留配置读取与日志 I/O 错误。
// @MCP:tool
// @MCP:name read_headless_log
// @MCP:group multiplayer
// @MCP:description 读取无头服务器日志尾部，最多 200 行且返回文本不超过 4 KiB
// @MCP:displayName 读取无头服务器日志
// @MCP:prompt 适用场景：当用户需要「读取无头服务器日志」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolReadHeadlessLog
// @MCP:param lines {"default":80,"maximum":200,"minimum":1,"type":"integer"}
// @MCP:param source {"default":"","maxLength":64,"type":"string"}
func (service *HeadlessService) ReadServerLog(source string) (*headlessContract.HeadlessLogSnapshot, error) {
	gameDir, err := gamepath.GetConfiguredGameDir()
	if errors.Is(err, gamepath.ErrGameDirNotConfigured) {
		if _, err := console.LogPath("", source); err != nil {
			return nil, err
		}
		return &headlessContract.HeadlessLogSnapshot{Lines: []headlessContract.HeadlessLogLine{}}, nil
	}
	if err != nil {
		return nil, err
	}
	return console.ReadLog(gameDir, source)
}

// ExportServerLog 职责：导出完整源日志；使用：开服页下载按钮；边界：用户在原生对话框确认目标，取消返回空串，禁止覆盖源日志。
func (service *HeadlessService) ExportServerLog(source string) (string, error) {
	gameDir, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		return "", err
	}
	path, err := console.LogPath(gameDir, source)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("日志尚未生成或不可读取: %w", err)
	}
	if core.GLOBAL.RuntimeContext == nil {
		return "", fmt.Errorf("桌面运行时尚未初始化")
	}
	target, err := runtime.SaveFileDialog(core.GLOBAL.RuntimeContext, runtime.SaveDialogOptions{
		Title: "导出服务器日志", DefaultFilename: "server-" + source + "-" + time.Now().Format("20060102-150405") + ".log",
		Filters: []runtime.FileFilter{{DisplayName: "日志文件 (*.log)", Pattern: "*.log"}},
	})
	if err != nil || target == "" {
		return "", err
	}
	if err := console.ExportLog(gameDir, source, target); err != nil {
		headlessAudit.RecordHeadlessFailure("exportLog", "导出服务器日志失败", err)
		return "", err
	}
	return target, nil
}

// ListServerArchives 职责：列出可选启动存档；使用：开服配置的存档输入联想；边界：只读 SaveRoot 直属 .dsv，不导入外部存档，不自动保存配置。
// @MCP:tool
// @MCP:name list_headless_archives
// @MCP:group multiplayer
// @MCP:description 列出开服可选的本地服务器存档名称、大小与修改时间；只读，不修改开服配置
// @MCP:displayName 查询开服存档
// @MCP:prompt 适用场景：当用户需要「查询开服存档」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolListHeadlessArchives
func (service *HeadlessService) ListServerArchives() ([]headlessContract.HeadlessArchiveOption, error) {
	return headless.ListHeadlessArchives()
}
