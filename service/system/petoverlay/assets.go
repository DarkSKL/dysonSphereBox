//go:build !dev || bindings

package petoverlay

// 文件职责：提供打包后的悬浮宠物页面。
// 使用：原生宿主首次创建 WebView2 时读取。
// 边界：生产与绑定构建只读取嵌入式文件系统，不使用工作目录或服务器。

import "errors"

// loadPetOverlayHTML 职责：读取嵌入式悬浮页面；使用：由宿主按需调用；边界：丢失构建产物时返回固定说明。
func (c *petOverlayController) loadPetOverlayHTML() (string, error) {
	if c.assets == nil {
		return "", errors.New("悬浮宠物页面未打包")
	}
	data, err := c.assets.ReadFile("frontend/dist/pet-overlay.html")
	if err != nil || len(data) == 0 {
		return "", errors.New("悬浮宠物页面未打包")
	}
	return string(data), nil
}
