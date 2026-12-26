//go:build dev && !bindings

package petoverlay

// 文件职责：在开发模式提供同一份本地构建的悬浮页面。
// 使用：客户端根目录启动开发宿主时，原生窗口按需调用。
// 边界：只使用客户端 frontend/dist 页面，不从 Vite 或外部路径取资源。

import (
	"errors"
	"os"
)

// loadPetOverlayHTML 职责：读取开发目录的构建产物；使用：原生创建 WebView2；边界：没有构建产物时返回固定说明。
func (c *petOverlayController) loadPetOverlayHTML() (string, error) {
	root, err := os.OpenRoot(".")
	if err != nil {
		return "", errors.New("无法打开客户端开发目录")
	}
	defer root.Close()
	data, err := root.ReadFile("frontend/dist/pet-overlay.html")
	if err != nil || len(data) == 0 {
		return "", errors.New("开发模式尚未构建悬浮宠物页面")
	}
	return string(data), nil
}
