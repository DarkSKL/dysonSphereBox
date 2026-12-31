//go:build windows

package display

// 文件职责：在 Windows Wails/WebView2 宿主中于 UI 线程安全读取与更新原生缩放因子。
// 使用：由 service/system.DisplayService 在启动、切换档位和跨屏自动同步时调用。
// 边界：仅操作当前进程的 WebView2 控制器；若 Wails 运行时上下文不可用或内部宿主结构不匹配，则安全返回 supported=false 而绝不 panic。

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
)

// zoomApplyTimeout 限制等待 Win32 UI 线程执行 WebView2 COM 缩放调用的最长时长。
// 职责：防止应用退出或消息循环未响应时阻塞调用协程。
// 使用：ApplyZoomFactor 与 GetZoomFactor 等待回调通道时使用。
// 边界：超时返回错误，不强行在非 UI 线程调用 COM 接口。
const zoomApplyTimeout = 2 * time.Second

// zoomFactorEpsilon 定义视为缩放倍率未发生变化的浮点容差阈值。
// 职责：避免在倍率已一致时重复下发 PutZoomFactor 引发无意义的重绘或事件循环。
// 使用：ApplyZoomFactor 对比当前倍率与目标倍率时使用。
// 边界：对应小于 0.1% 的倍率差异。
const zoomFactorEpsilon = 0.001

// uiThreadInvoker 抽象 Wails Windows 主窗口向 Win32 UI 线程投递回调的能力。
// 职责：确保 ICoreWebView2Controller 的 COM 调用始终在创建 WebView2 的 STA 线程执行。
// 使用：由 resolveWebViewBridge 从 Wails frontend.mainWindow 断言获得。
// 边界：返回 false 表示消息投递失败（如窗口已销毁），调用方不得无限等待通道。
type uiThreadInvoker interface {
	Invoke(func()) bool
}

// ApplyZoomFactor 在 Windows WebView2 中设置原生页面缩放倍率。
// 职责：将倍率调度至 Win32 UI 线程，通过 ICoreWebView2Controller.PutZoomFactor 原生缩放整窗内容与坐标体系。
// 使用：DisplayService 启动初始化、保存缩放偏好和自动适配屏幕时调用。
// 边界：上下文为空或宿主不支持时返回 supported=false, err=nil；倍率已一致时跳过重复设置；COM 调用失败或超时时返回明确错误。
// 逻辑流：1. 解析 Wails frontend 中的 mainWindow 与 edge.Chromium => 2. 投递至 Win32 UI 线程 => 3. 读取当前倍率去重 => 4. 调用 PutZoomFactor 并等待结果。
func ApplyZoomFactor(ctx context.Context, factor float64) (supported bool, err error) {
	if factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return false, fmt.Errorf("无效的缩放倍率：%v", factor)
	}
	invoker, chromium, ok := resolveWebViewBridge(ctx)
	if !ok {
		return false, nil
	}

	done := make(chan error, 1)
	posted := invoker.Invoke(func() {
		ctrl := chromium.GetController()
		if ctrl == nil {
			done <- fmt.Errorf("WebView2 控制器尚未就绪")
			return
		}
		if current, getErr := ctrl.GetZoomFactor(); getErr == nil && math.Abs(current-factor) <= zoomFactorEpsilon {
			done <- nil
			return
		}
		done <- ctrl.PutZoomFactor(factor)
	})
	if !posted {
		return true, fmt.Errorf("向窗口线程投递缩放任务失败")
	}

	timer := time.NewTimer(zoomApplyTimeout)
	defer timer.Stop()
	select {
	case callErr := <-done:
		return true, callErr
	case <-timer.C:
		return true, fmt.Errorf("等待应用界面缩放超时")
	}
}

// GetZoomFactor 读取当前 Windows WebView2 实际生效的原生缩放倍率。
// 职责：在 Win32 UI 线程安全查询 ICoreWebView2Controller.GetZoomFactor，用于状态校验与支持性探测。
// 使用：DisplayService 查询当前显示状态时调用。
// 边界：非桌面宿主或结构不匹配时返回 factor=1, supported=false, err=nil。
func GetZoomFactor(ctx context.Context) (factor float64, supported bool, err error) {
	invoker, chromium, ok := resolveWebViewBridge(ctx)
	if !ok {
		return 1, false, nil
	}

	type zoomReadResult struct {
		factor float64
		err    error
	}
	done := make(chan zoomReadResult, 1)
	posted := invoker.Invoke(func() {
		ctrl := chromium.GetController()
		if ctrl == nil {
			done <- zoomReadResult{factor: 1, err: fmt.Errorf("WebView2 控制器尚未就绪")}
			return
		}
		current, getErr := ctrl.GetZoomFactor()
		done <- zoomReadResult{factor: current, err: getErr}
	})
	if !posted {
		return 1, true, fmt.Errorf("向窗口线程投递缩放查询失败")
	}

	timer := time.NewTimer(zoomApplyTimeout)
	defer timer.Stop()
	select {
	case res := <-done:
		return res.factor, true, res.err
	case <-timer.C:
		return 1, true, fmt.Errorf("等待读取界面缩放超时")
	}
}

// maxFrontendUnwrapDepth 限制解包 Wails 前端包装层（如 devserver.DevWebServer）的最大递归深度。
// 职责：防止异常自引用结构引发死循环。
// 使用：resolveWebViewBridge 逐层解包嵌入式 Frontend 接口时使用。
// 边界：常规桌面与开发态最多 1 层包装，4 层已足够覆盖未来扩展。
const maxFrontendUnwrapDepth = 4

// resolveWebViewBridge 从 Wails 运行时上下文安全解析主窗口调度器与 WebView2 包装对象。
// 职责：在不修改第三方 Wails 源码的前提下，兼容生产态（直接为 Windows Frontend）与开发态（DevWebServer 包装层），防御性定位 mainWindow 与 chromium。
// 使用：仅由本文件 ApplyZoomFactor 与 GetZoomFactor 调用。
// 边界：任意环节类型不符、指针为空或不可寻址时均返回 ok=false，绝不发生反射 panic。
// 逻辑流：1. 读取 ctx 中的 frontend 对象 => 2. 尝试读取 mainWindow 与 chromium => 3. 若未命中则解包嵌入的 Frontend 包装层继续查找 => 4. 全部校验通过后返回强类型句柄。
func resolveWebViewBridge(ctx context.Context) (invoker uiThreadInvoker, chromium *edge.Chromium, ok bool) {
	if ctx == nil {
		return nil, nil, false
	}
	return extractWebViewBridge(ctx.Value("frontend"), 0)
}

// extractWebViewBridge 从候选前端对象或其嵌入式 Frontend 包装层提取主窗口调度器与 WebView2 实例。
// 职责：封装开发态 DevWebServer 与生产态桌面 Frontend 的统一解包流程。
// 使用：由 resolveWebViewBridge 及单元测试调用。
// 边界：超过最大解包深度或对象非结构体指针时安全返回 ok=false。
func extractWebViewBridge(candidate interface{}, depth int) (invoker uiThreadInvoker, chromium *edge.Chromium, ok bool) {
	if candidate == nil || depth > maxFrontendUnwrapDepth {
		return nil, nil, false
	}
	val := reflect.ValueOf(candidate)
	if val.Kind() != reflect.Pointer || val.IsNil() {
		return nil, nil, false
	}
	structVal := val.Elem()
	if structVal.Kind() != reflect.Struct {
		return nil, nil, false
	}

	if mainWindowVal, mainWindowOK := readStructField(structVal, "mainWindow"); mainWindowOK {
		if chromiumVal, chromiumOK := readStructField(structVal, "chromium"); chromiumOK {
			inv, invOK := mainWindowVal.(uiThreadInvoker)
			chr, chrOK := chromiumVal.(*edge.Chromium)
			if invOK && inv != nil && chrOK && chr != nil {
				return inv, chr, true
			}
		}
	}

	// Wails dev 模式下 ctx.Value("frontend") 为 *devserver.DevWebServer，其嵌入字段 Frontend 持有真正的桌面端 Frontend。
	if innerFrontend, innerOK := readStructField(structVal, "Frontend"); innerOK {
		return extractWebViewBridge(innerFrontend, depth+1)
	}
	return nil, nil, false
}

// readStructField 安全读取可寻址结构体中的指定字段值（兼容导出与未导出字段）。
// 职责：封装反射字段检查、空指针/空接口保护与 unsafe 读取隔离。
// 使用：仅由 extractWebViewBridge 读取 Wails Frontend 及其包装层的字段。
// 边界：字段不存在、不可寻址或为空指针/空接口时返回 ok=false，不暴露裸指针给外部。
func readStructField(structVal reflect.Value, name string) (interface{}, bool) {
	field := structVal.FieldByName(name)
	if !field.IsValid() {
		return nil, false
	}
	if (field.Kind() == reflect.Pointer || field.Kind() == reflect.Interface) && field.IsNil() {
		return nil, false
	}
	if field.CanInterface() {
		return field.Interface(), true
	}
	if !field.CanAddr() {
		return nil, false
	}
	return reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Interface(), true
}
