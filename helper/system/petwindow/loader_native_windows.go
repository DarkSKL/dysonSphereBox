//go:build windows && native_webview2loader

package petwindow

// 文件职责：兼容现有依赖的 native_webview2loader 构建标签。
// 使用：Windows 使用内嵌 DLL 加载器时初始化宿主。
// 边界：加载失败透传给宠物宿主。

import (
	"syscall"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// 职责：标记 DLL 初始化完成接口；使用：COM 桥；边界：无运行时行为。
type environmentCompleted struct{}

// 职责：注册 DLL 加载器的完成回调；使用：包初始化；边界：仅用于 native 构建。
func init() {
	registerWebEvent[environmentCompleted]("{4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d}")
}

// 职责：启动独立的 WebView2 环境；使用：宿主首次显示；
// 边界：保持异步回调的 COM 引用，区分调用失败和 HRESULT 失败。
func createEnvironment(browser *petBrowser) error {
	handler := combridge.New[webEvent[environmentCompleted]](webCallback[environmentCompleted](browser.environmentCompleted))
	defer handler.Close()
	profile, err := windows.UTF16PtrFromString(browser.profile)
	if err != nil {
		return err
	}
	status, err := webviewloader.CreateCoreWebView2EnvironmentWithOptions(nil, profile, handler.Ref(),
		"--disable-background-networking --disable-component-update --disable-sync --no-pings --dns-prefetch-disable")
	if err != nil {
		return err
	}
	if int32(status) < 0 {
		return syscall.Errno(status)
	}
	return nil
}
