package localmodel

// 文件职责：检测 Windows 显卡及驱动；使用：下载和运行后端选择；边界：最终兼容性由引擎确认。

import (
	"DysonSphereBox/utils/wincommand"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// detectedBackends 缓存本次进程检测结果，失败回退 CPU。
var detectedBackends = sync.OnceValue(func() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := wincommand.OutputContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "Get-CimInstance Win32_VideoController | Where-Object { $_.ConfigManagerErrorCode -eq 0 } | ForEach-Object { $_.PNPDeviceID }")
	if err != nil {
		return []string{"cpu"}
	}
	devices := strings.ToUpper(string(output))
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	order := make([]string, 0, 3)
	if _, err := os.Stat(filepath.Join(system, "nvcuda.dll")); err == nil && strings.Contains(devices, "VEN_10DE") {
		order = append(order, "cuda")
	}
	if _, err := os.Stat(filepath.Join(system, "vulkan-1.dll")); err == nil && (strings.Contains(devices, "VEN_10DE") || strings.Contains(devices, "VEN_1002") || strings.Contains(devices, "VEN_8086")) {
		order = append(order, "vulkan")
	}
	return append(order, "cpu")
})

// BackendOrder 按偏好返回后端顺序，手动指定时不回退。
func BackendOrder(preference string) []string {
	if preference != "" && preference != "auto" {
		return []string{preference}
	}
	return detectedBackends()
}

// PreferredBackend 返回推荐下载的后端，独立于已有安装。
func PreferredBackend(preference string) string { return BackendOrder(preference)[0] }
