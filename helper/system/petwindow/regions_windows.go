package petwindow

// 文件职责：枚举显示器工作区，并将页面轮廓转换为真实 HWND 区域。
// 使用：初次显示、显示拓扑变化和接收 regions 时。
// 边界：任务栏、屏幕间空隙和轮廓外的区域始终由下层窗口接收鼠标。

import (
	"math"
	"slices"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 职责：保存一组物理像素工作区；使用：桌面宿主与区域剪裁；
// 边界：bounds 是包围矩形，work 保留各屏实际形状，首项为优先屏幕。
type desktopLayout struct {
	bounds winRect
	work   []winRect
}

// 职责：记录页面可用的归一化工作区；使用：页面初次放置、拖动和显示变化；
// 边界：四个端点均以虚拟桌面包围矩形的宽高为基准。
type workArea struct {
	// Left 工作区左边相对宿主宽度的比例。
	Left float64 `json:"left"`
	// Top 工作区上边相对宿主高度的比例。
	Top float64 `json:"top"`
	// Right 工作区右边相对宿主宽度的比例，不含右边界。
	Right float64 `json:"right"`
	// Bottom 工作区下边相对宿主高度的比例，不含下边界。
	Bottom float64 `json:"bottom"`
}

// 职责：向页面提供轻量布局坐标；使用：sendState；
// 边界：顺序继承原生布局，首项优先为盒子所在屏幕。
func (desktop desktopLayout) workAreas() []workArea {
	bounds := desktop.bounds
	width, height := float64(bounds.Right-bounds.Left), float64(bounds.Bottom-bounds.Top)
	areas := make([]workArea, 0, len(desktop.work))
	for _, area := range desktop.work {
		areas = append(areas, workArea{
			Left: float64(area.Left-bounds.Left) / width, Top: float64(area.Top-bounds.Top) / height,
			Right: float64(area.Right-bounds.Left) / width, Bottom: float64(area.Bottom-bounds.Top) / height,
		})
	}
	return areas
}

// 职责：匹配 Win32 MONITORINFO；使用：枚举每个显示器的工作区；边界：不含设备名扩展。
type monitorInfo struct {
	size          uint32
	monitor, work winRect
	flags         uint32
}

// 职责：缓存显示器枚举用的回调；使用：readDesktop；
// 边界：通过线程定位宿主，不交给 Win32 保存 Go 指针。
var (
	// mainWindowCallback 定位本进程主窗口，决定初始屏幕顺序。
	mainWindowCallback = windows.NewCallback(findMainMonitor)
	// monitorCallback 接收当前枚举返回的实际工作区。
	monitorCallback = windows.NewCallback(appendWorkArea)
)

// 职责：寻找本进程的 Wails 主窗；使用：选定默认工作区；
// 边界：同名的其他进程窗口完全忽略，最小化时 Windows 使用还原前的矩形选屏。
func findMainMonitor(hwnd, _ uintptr) uintptr {
	var pid uint32
	getWindowThreadProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != windows.GetCurrentProcessId() {
		return 1
	}
	var name [32]uint16
	getClassName.Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if windows.UTF16ToString(name[:]) != "wailsWindow" {
		return 1
	}
	value, ok := hostsByThread.Load(windows.GetCurrentThreadId())
	if !ok {
		return 0
	}
	host := value.(*windowHost)
	host.preferredMonitor, _, _ = monitorFromWindow.Call(hwnd, 2) // MONITOR_DEFAULTTONEAREST
	return 0
}

// 职责：收集有效工作区；使用：EnumDisplayMonitors 回调；边界：排除镜像驱动返回的空区。
func appendWorkArea(monitor, _, _, _ uintptr) uintptr {
	value, ok := hostsByThread.Load(windows.GetCurrentThreadId())
	if !ok {
		return 0
	}
	host := value.(*windowHost)
	var info monitorInfo
	info.size = uint32(unsafe.Sizeof(info))
	found, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
	// 只接受物理显示范围内的工作区，避免驱动返回越界的可用区域。
	area := winRect{max(info.work.Left, info.monitor.Left), max(info.work.Top, info.monitor.Top),
		min(info.work.Right, info.monitor.Right), min(info.work.Bottom, info.monitor.Bottom)}
	if found != 0 && area.Right > area.Left && area.Bottom > area.Top && !slices.Contains(host.enumeratedWork, area) {
		if monitor == host.preferredMonitor || (host.preferredMonitor == 0 && info.flags&1 != 0) {
			host.enumeratedWork = append([]winRect{area}, host.enumeratedWork...)
		} else {
			host.enumeratedWork = append(host.enumeratedWork, area)
		}
	}
	return 1
}

// 职责：读取虚拟桌面工作区布局；使用：初始化和显示设置变化；
// 边界：没有可用工作区时保持宿主不可见并报告失败。
func (host *windowHost) readDesktop() (desktopLayout, error) {
	host.enumeratedWork = nil
	host.preferredMonitor = 0
	enumWindows.Call(mainWindowCallback, 0)
	ok, _, _ := enumDisplayMonitors.Call(0, 0, monitorCallback, 0)
	if ok == 0 || len(host.enumeratedWork) == 0 {
		return desktopLayout{}, hostFailure("无法读取悬浮宠物显示器工作区")
	}
	work := host.enumeratedWork
	host.enumeratedWork = nil
	return desktopForWork(work), nil
}

// 职责：计算整窗的物理外框；使用：工作区枚举成功后；边界：列表非空且保持首选屏幕的顺序，空隙仅参与坐标换算。
func desktopForWork(work []winRect) desktopLayout {
	bounds := work[0]
	for _, area := range work[1:] {
		bounds.Left = min(bounds.Left, area.Left)
		bounds.Top = min(bounds.Top, area.Top)
		bounds.Right = max(bounds.Right, area.Right)
		bounds.Bottom = max(bounds.Bottom, area.Bottom)
	}
	return desktopLayout{bounds: bounds, work: work}
}

// 职责：将新拓扑同步到宿主；使用：显示连接、DPI 或工作区变化；
// 边界：应用新轮廓前清空旧命中区，避免跨屏调整时原位置挡住桌面。
func (host *windowHost) updateDesktop() error {
	layout, err := host.readDesktop()
	if err != nil {
		return err
	}
	changed := layout.bounds != host.desktop.bounds
	if !changed && !host.forceReflow && slices.Equal(layout.work, host.desktop.work) {
		return nil
	}
	host.forceReflow = false
	host.resetPassive()
	if err := host.clearRegion(); err != nil {
		return err
	}
	host.releaseClip()
	host.desktop = layout
	host.layoutDirty = true
	if changed {
		area := layout.bounds
		ok, _, _ := setWindowPos.Call(host.hwnd, hwndTopmost, uintptr(area.Left), uintptr(area.Top),
			uintptr(area.Right-area.Left), uintptr(area.Bottom-area.Top), swpNoActivate)
		if ok == 0 {
			return hostFailure("无法调整悬浮宠物窗口范围")
		}
	}
	// 即使各屏工作区未变，缩放率变化仍需通过控制器刷新 CSS 视口和命中区。
	return nil
}

// 职责：建立空 HWND 区域；使用：启动、隐藏或切换拓扑；
// 边界：传递空区域对象而非零句柄，后者会使整个窗口阻挡下层。
func (host *windowHost) clearRegion() error {
	host.pendingLayout, host.pendingRegion, host.lastRegion = nil, "", ""
	host.nextRegion = time.Time{}
	if host.regionTimer != nil {
		host.regionTimer.Stop()
		host.regionTimer = nil
	}
	if host.regionInstalled && !host.hasRegion {
		return nil
	}
	host.hasRegion = false
	region, _, _ := createRectRgn.Call(0, 0, 0, 0)
	return host.installRegion(region)
}

// 职责：转移区域所有权；使用：新命中区构造完成后；
// 边界：成功后由系统释放，失败时立即隐藏 HWND。
func (host *windowHost) installRegion(region uintptr) error {
	if region != 0 {
		if ok, _, _ := setWindowRgn.Call(host.hwnd, region, 1); ok != 0 {
			host.regionInstalled = true
			return nil
		}
		deleteObject.Call(region)
	}
	showWindow.Call(host.hwnd, swHide)
	return hostFailure("无法设置悬浮宠物命中区域")
}

// 职责：合并一个临时区域；使用：渲染区域与显示器工作区；
// 边界：临时区域在合并成功或失败后都由调用点释放，无效句柄返回错误。
func mergeRegion(dst, part uintptr) bool {
	if part == 0 {
		return false
	}
	ok, _, _ := combineRgn.Call(dst, dst, part, 2) // RGN_OR
	deleteObject.Call(part)
	return ok != 0
}

// 职责：释放当前桌面的裁剪缓存；使用：显示拓扑改变或宿主退出；边界：不持有交给系统的窗口区域。
func (host *windowHost) releaseClip() {
	if host.workClip != 0 {
		deleteObject.Call(host.workClip)
		host.workClip = 0
	}
	if host.previousClip != 0 {
		deleteObject.Call(host.previousClip)
		host.previousClip = 0
	}
}

// 职责：缓存各显示器工作区的并集；使用：每个拓扑只生成一次；边界：失败不缓存部分工作区。
func (desktop desktopLayout) createClip() uintptr {
	work, _, _ := createRectRgn.Call(0, 0, 0, 0)
	if work == 0 {
		return 0
	}
	origin := desktop.bounds
	for _, area := range desktop.work {
		part, _, _ := createRectRgn.Call(uintptr(area.Left-origin.Left), uintptr(area.Top-origin.Top),
			uintptr(area.Right-origin.Left), uintptr(area.Bottom-origin.Top))
		if !mergeRegion(work, part) {
			deleteObject.Call(work)
			return 0
		}
	}
	return work
}

// 职责：合并高刷新率下的连续布局；使用：STA 应用最新区域；边界：首帧立即生效，末帧主动唤醒，不做空闲轮询。
func (host *windowHost) flushRegions() error {
	if host.pendingLayout == nil {
		return nil
	}
	if wait := time.Until(host.nextRegion); wait > 0 {
		if host.regionTimer == nil {
			host.regionTimer = time.AfterFunc(wait, host.wake)
		}
		return nil
	}
	if host.regionTimer != nil {
		host.regionTimer.Stop()
		host.regionTimer = nil
	}
	host.nextRegion = time.Now().Add(time.Second / 60)
	if err := host.applyRegions(*host.pendingLayout); err != nil {
		return err
	}
	host.lastRegion, host.pendingRegion, host.pendingLayout = host.pendingRegion, "", nil
	host.reportShown(host.hasRegion)
	return nil
}

// 职责：映射并裁剪最新有效轮廓；使用：页面 regions 更新；
// 边界：外侧透明区域不产生窗口命中，鼠标捕获由 WebView 内部管理。
func (host *windowHost) applyRegions(layout regionLayout) error {
	client, err := host.clientBounds()
	if err != nil {
		return err
	}
	sx := float64(client.Right) / layout.Width
	sy := float64(client.Bottom) / layout.Height
	// 保留视口外轮廓的形状，最终统一裁剪；同时限制坐标以保护 GDI。
	x := func(value float64) int32 {
		return int32(math.Round(max(-1<<20, min(1<<20, value*sx))))
	}
	y := func(value float64) int32 {
		return int32(math.Round(max(-1<<20, min(1<<20, value*sy))))
	}
	region, _, _ := createRectRgn.Call(0, 0, 0, 0)
	if host.workClip == 0 {
		host.workClip = host.desktop.createClip()
	}
	defer func() {
		if region != 0 {
			deleteObject.Call(region)
		}
	}()
	regionError := hostFailure("无法计算悬浮宠物命中区域")
	if region == 0 || host.workClip == 0 {
		return regionError
	}
	for _, circle := range layout.Circles {
		part, _, _ := createEllipticRgn.Call(uintptr(x(circle.X-circle.R)), uintptr(y(circle.Y-circle.R)),
			uintptr(x(circle.X+circle.R)), uintptr(y(circle.Y+circle.R)))
		if !mergeRegion(region, part) {
			return regionError
		}
	}
	for _, polygon := range layout.Polygons {
		var points [96]winPoint
		for index, point := range polygon {
			points[index] = winPoint{x(point.X), y(point.Y)}
		}
		part, _, _ := createPolygonRgn.Call(uintptr(unsafe.Pointer(&points[0])), uintptr(len(polygon)), 1)
		if !mergeRegion(region, part) {
			return regionError
		}
	}
	kind, _, _ := combineRgn.Call(region, region, host.workClip, 1) // RGN_AND
	if kind == 0 {
		return regionError
	}
	// 不同 CSS 小数轮廓可能落在同一组实体像素。通过副本比较，不再触碰系统已接管的区域。
	if host.previousClip == 0 {
		host.previousClip, _, _ = createRectRgn.Call(0, 0, 0, 0)
	}
	if host.previousClip != 0 {
		if got, _, _ := getWindowRgn.Call(host.hwnd, host.previousClip); got != 0 {
			if same, _, _ := equalRgn.Call(region, host.previousClip); same != 0 {
				host.hasRegion = kind != 1
				return nil
			}
		}
	}
	owned := region
	region = 0
	if err := host.installRegion(owned); err != nil {
		return err
	}
	host.hasRegion = kind != 1 // NULLREGION
	return nil
}
