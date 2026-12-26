package petwindow

// 文件职责：用已有画布的一帧显示可整窗穿透的静态球。
// 使用：页面进入穿透模式并暂停动画后，STA 读取球体并向小型分层窗口提交一次。
// 边界：球体取样和裁剪由离线页负责，宿主不读取屏幕。原 WebView2 没有任何命中区，静态球也没有浏览器子窗口。

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"strings"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"golang.org/x/sys/windows"
)

// 职责：标识 ExecuteScript 完成回调；使用：读取现有球体；边界：不增加页面消息或开放脚本调用接口。
type scriptCompleted struct{}

// 职责：注册脚本完成接口；使用：WebView2 启动前；边界：仅为当前进程创建一个回调入口。
func init() {
	registerWebEvent[scriptCompleted]("{49511172-cc67-4bca-9923-137112f4c4cc}")
}

// 职责：保留当前穿透切换所需的异步结果；使用：仅在 STA 上读取；边界：指针更换后丢弃上一轮回调。
type passiveCapture struct {
	// next 是等待画布首次绘制的最早取样时间，不做常驻采样。
	next    time.Time
	timer   *time.Timer
	waiting bool
	result  string
}

// 职责：异步读取离线页的静态球；使用：穿透模式进入、缩放或布局变化；
// 边界：完成回调只暂存 JSON，绘图与控制器显隐在回调结束后完成，失败恢复交互。
func (host *windowHost) capturePassive() bool {
	capture := host.capture
	if capture == nil {
		capture = &passiveCapture{}
		host.capture = capture
	}
	if capture.waiting {
		return true
	}
	if capture.result != "" && capture.result != "null" {
		return host.presentPassive(capture.result)
	}
	// 首次显示和 DPI 切换需要先等页面画出球体，等待受宿主首帧超时限制。
	if capture.next.IsZero() {
		capture.next = time.Now().Add(50 * time.Millisecond)
		capture.timer = time.AfterFunc(time.Until(capture.next), host.wake)
		return true
	}
	if time.Now().Before(capture.next) {
		return true
	}
	bounds := host.desktop.bounds
	script := fmt.Sprintf("window.__dsboxPetCapture(%d,%d)", bounds.Right-bounds.Left, bounds.Bottom-bounds.Top)
	source, err := windows.UTF16PtrFromString(script)
	if err != nil {
		return false
	}
	capture.waiting = true
	handler := combridge.New[webEvent[scriptCompleted]](webCallback[scriptCompleted](func(status uintptr, raw unsafe.Pointer) uintptr {
		if host.capture != capture {
			return 0
		}
		capture.waiting = false
		capture.next = time.Time{}
		capture.result = "error"
		if int32(status) >= 0 && raw != nil {
			capture.result = windows.UTF16PtrToString((*uint16)(raw))
		}
		host.wake()
		return 0
	}))
	defer handler.Close()
	const executeScript = 29 // ICoreWebView2::ExecuteScript
	view := unsafe.Pointer(host.browser.view)
	status, _, _ := comMethod(view, executeScript).Call(uintptr(view), uintptr(unsafe.Pointer(source)), handler.Ref())
	return int32(status) >= 0
}

// 职责：解码受限的静态球并定位；使用：分层窗口绘制前；边界：只允许完整落在真实工作区中的位图。
func (desktop desktopLayout) passiveImage(raw string) (winPoint, image.Image) {
	var frame struct {
		// X 和 Y 以交互宿主左上角为原点，允许宿主位于负坐标屏幕。
		X, Y int32
		// PNG 只接收脚本从球体画布提取的数据。
		PNG string
	}
	if len(raw) > 6<<20 || json.Unmarshal([]byte(raw), &frame) != nil || frame.X < 0 || frame.Y < 0 {
		return winPoint{}, nil
	}
	encoded, ok := strings.CutPrefix(frame.PNG, "data:image/png;base64,")
	if !ok {
		return winPoint{}, nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return winPoint{}, nil
	}
	info, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || info.Width > 1024 || info.Height > 1024 {
		return winPoint{}, nil
	}
	b := desktop.bounds
	w, h := int32(info.Width), int32(info.Height)
	if frame.X > b.Right-b.Left-w || frame.Y > b.Bottom-b.Top-h {
		return winPoint{}, nil
	}
	p := winPoint{b.Left + frame.X, b.Top + frame.Y}
	for _, a := range desktop.work {
		if p.X >= a.Left && p.Y >= a.Top && p.X+w <= a.Right && p.Y+h <= a.Bottom {
			img, err := png.Decode(bytes.NewReader(data))
			if err == nil {
				return p, img
			}
			break
		}
	}
	return winPoint{}, nil
}

// 职责：匹配 32 位无压缩 BITMAPINFOHEADER；使用：创建自顶向下的球体位图；边界：不附加调色板。
type bitmapHeader struct {
	size          uint32
	width, height int32
	planes, depth uint16
	rest          [6]uint32
}

// 职责：提交预乘透明度的静态球；使用：仅临时分配一个球尺寸的内存位图；
// 边界：不让 WebView2 子窗口参与鼠标命中，任何 GDI 错误均归还资源并回退普通模式。
// 逻辑流：校验工作区 => 绘制预乘 BGRA 位图 => 创建穿透小窗 => 提交并无激活显示。
func (host *windowHost) presentPassive(raw string) bool {
	position, img := host.desktop.passiveImage(raw)
	if img == nil {
		return false
	}
	dc, _, _ := createCompatibleDC.Call(0)
	if dc == 0 {
		return false
	}
	defer deleteDC.Call(dc)
	rect := img.Bounds()
	size := winPoint{int32(rect.Dx()), int32(rect.Dy())}
	header := bitmapHeader{width: size.X, height: -size.Y, planes: 1, depth: 32}
	header.size = uint32(unsafe.Sizeof(header))
	var bits unsafe.Pointer
	bitmap, _, _ := createDIBSection.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 {
		return false
	}
	defer deleteObject.Call(bitmap)
	if bits == nil {
		return false
	}
	old, _, _ := selectObject.Call(dc, bitmap)
	if old == 0 || old == ^uintptr(0) {
		return false
	}
	defer selectObject.Call(dc, old)
	pixels := unsafe.Slice((*byte)(bits), 4*rect.Dx()*rect.Dy())
	draw.Draw(&image.RGBA{Pix: pixels, Stride: 4 * rect.Dx(), Rect: rect}, rect, img, rect.Min, draw.Src)
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
	}
	hwnd, _, _ := createWindow.Call(passiveStyle, uintptr(unsafe.Pointer(host.className)), 0, wsPopup,
		uintptr(position.X), uintptr(position.Y), uintptr(size.X), uintptr(size.Y), 0, 0, host.instance, 0)
	if hwnd == 0 {
		return false
	}
	host.passiveWindow = hwnd
	var origin winPoint
	blend := [4]byte{0, 0, 255, 1} // AC_SRC_OVER、AC_SRC_ALPHA
	ok, _, _ := updateLayeredWindow.Call(hwnd, 0, uintptr(unsafe.Pointer(&position)), uintptr(unsafe.Pointer(&size)),
		dc, uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&blend)), 2) // ULW_ALPHA
	if ok == 0 {
		return false
	}
	showWindow.Call(hwnd, swShowNoActivate)
	return true
}
