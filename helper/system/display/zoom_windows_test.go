//go:build windows

package display

// 文件职责：验证 Windows 平台下 Wails 生产态与开发态（DevWebServer 包装层）前端句柄的反射解包逻辑。
// 使用：通过 go test ./helper/system/display 运行，确保解包逻辑不发生 panic 且正确覆盖两类宿主结构。
// 边界：仅测试结构体反射解包，不创建真实 Win32 窗口或 WebView2 COM 控制器。

import (
	"testing"

	"github.com/wailsapp/go-webview2/pkg/edge"
)

// fakeWindowInvoker 模拟实现 Invoke(func()) bool 的主窗口调度器。
// 职责：在无真实 Win32 窗口的单元测试中满足 uiThreadInvoker 接口契约。
// 使用：仅由 TestExtractWebViewBridge 构造测试桩。
// 边界：直接同步执行回调并返回 true。
type fakeWindowInvoker struct{}

// Invoke 职责：同步执行传入回调模拟 UI 线程调度；使用：单元测试桩；边界：不切换 OS 线程。
func (*fakeWindowInvoker) Invoke(fn func()) bool {
	if fn != nil {
		fn()
	}
	return true
}

// fakeDesktopFrontend 模拟 Wails 生产态 *windows.Frontend 的关键未导出字段布局。
// 职责：校验 extractWebViewBridge 可直接提取 mainWindow 与 chromium。
// 使用：TestExtractWebViewBridge 直接与包装场景共用。
// 边界：仅保留反射解包所需的两个字段。
type fakeDesktopFrontend struct {
	mainWindow *fakeWindowInvoker
	chromium   *edge.Chromium
}

// fakeEmbeddedFrontend 模拟 devserver.DevWebServer 嵌入的 frontend.Frontend 接口类型。
// 职责：构造带嵌套接口字段的包装结构。
// 使用：fakeDevServerWrapper 嵌入使用。
// 边界：空标记接口，仅用于复刻反射类型形态。
type fakeEmbeddedFrontend interface{}

// fakeDevServerWrapper 模拟 Wails dev 模式下 *devserver.DevWebServer 的嵌入式包装字段名 Frontend。
// 职责：验证 extractWebViewBridge 能穿透开发态包装层定位底层桌面端句柄。
// 使用：TestExtractWebViewBridge 构造开发态测试桩。
// 边界：字段名 Frontend 须与 Wails devserver.DevWebServer 一致。
type fakeDevServerWrapper struct {
	Frontend fakeEmbeddedFrontend
}

// TestExtractWebViewBridge 职责：验证直接桌面前端、开发态包装前端以及各类非法/空对象输入的解包行为。
// 使用：go test 自动执行。
// 边界：非法结构与 nil 字段必须返回 ok=false 且不得 panic。
func TestExtractWebViewBridge(t *testing.T) {
	invoker := &fakeWindowInvoker{}
	chromium := &edge.Chromium{}
	direct := &fakeDesktopFrontend{mainWindow: invoker, chromium: chromium}

	gotInv, gotChr, ok := extractWebViewBridge(direct, 0)
	if !ok || gotInv != invoker || gotChr != chromium {
		t.Fatalf("direct frontend unwrap failed: ok=%v inv=%v chr=%v", ok, gotInv, gotChr)
	}

	wrapped := &fakeDevServerWrapper{Frontend: direct}
	gotInv, gotChr, ok = extractWebViewBridge(wrapped, 0)
	if !ok || gotInv != invoker || gotChr != chromium {
		t.Fatalf("devserver wrapped frontend unwrap failed: ok=%v inv=%v chr=%v", ok, gotInv, gotChr)
	}

	if _, _, ok := extractWebViewBridge(nil, 0); ok {
		t.Fatalf("nil candidate should not resolve")
	}
	if _, _, ok := extractWebViewBridge(&fakeDesktopFrontend{mainWindow: invoker, chromium: nil}, 0); ok {
		t.Fatalf("nil chromium should not resolve")
	}
	if _, _, ok := extractWebViewBridge(&fakeDevServerWrapper{Frontend: nil}, 0); ok {
		t.Fatalf("nil wrapped Frontend should not resolve")
	}
}
