//go:build windows && !native_webview2loader

package petwindow

// 文件职责：连接项目默认的 Go WebView2 加载器。
// 使用：原生宿主首次创建隔离运行时。
// 边界：沿用现有依赖，遇到错误由宿主报告。

import (
	"unsafe"

	"github.com/wailsapp/go-webview2/webviewloader"
)

// 职责：配置独立资料目录和离线运行参数；使用：初始化；
// 边界：页面的网络访问另外由 WebView2 事件及 CSP 拦截。
func createEnvironment(browser *petBrowser) error {
	return webviewloader.CreateCoreWebView2EnvironmentWithOptions(browser,
		webviewloader.WithUserDataFolder(browser.profile),
		webviewloader.WithAdditionalBrowserArguments("--disable-background-networking --disable-component-update --disable-sync --no-pings --dns-prefetch-disable"))
}

// EnvironmentCompleted 职责：转发默认加载器的异步结果；
// 使用：WebView2 环境创建回调；边界：控制器创建失败只影响悬浮宠物。
func (browser *petBrowser) EnvironmentCompleted(status webviewloader.HRESULT, result *webviewloader.ICoreWebView2Environment) webviewloader.HRESULT {
	return webviewloader.HRESULT(browser.environmentCompleted(uintptr(status), unsafe.Pointer(result)))
}
