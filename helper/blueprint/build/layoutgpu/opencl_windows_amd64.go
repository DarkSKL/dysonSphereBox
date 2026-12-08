package layoutgpu

// 文件职责：按需从 Windows 系统目录载入 OpenCL，仅选择真实 GPU。
// 使用：每单独立拥有上下文、队列和内核；同步回读后才将结果交给规划器。

import (
	_ "embed"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed witnesses.cl
var kernelSource string

var cl = windows.NewLazySystemDLL("OpenCL.dll")
var (
	platformIDs    = cl.NewProc("clGetPlatformIDs")
	deviceIDs      = cl.NewProc("clGetDeviceIDs")
	deviceInfo     = cl.NewProc("clGetDeviceInfo")
	createContext  = cl.NewProc("clCreateContext")
	createQueue    = cl.NewProc("clCreateCommandQueue")
	createProgram  = cl.NewProc("clCreateProgramWithSource")
	buildProgram   = cl.NewProc("clBuildProgram")
	createKernel   = cl.NewProc("clCreateKernel")
	createBuffer   = cl.NewProc("clCreateBuffer")
	setArg         = cl.NewProc("clSetKernelArg")
	runKernel      = cl.NewProc("clEnqueueNDRangeKernel")
	readBuffer     = cl.NewProc("clEnqueueReadBuffer")
	writeBuffer    = cl.NewProc("clEnqueueWriteBuffer")
	fillBuffer     = cl.NewProc("clEnqueueFillBuffer")
	releaseBuffer  = cl.NewProc("clReleaseMemObject")
	releaseKernel  = cl.NewProc("clReleaseKernel")
	releaseProgram = cl.NewProc("clReleaseProgram")
	releaseQueue   = cl.NewProc("clReleaseCommandQueue")
	releaseContext = cl.NewProc("clReleaseContext")
)

type clDevice struct {
	label                           string
	context, queue, program, kernel uintptr
	input, output                   uintptr
	staging                         []Bounds
	residentMoving                  int
	dimensions                      [4]uint32
}

func clError(op string, code int32) error { return fmt.Errorf("OpenCL %s（%d）", op, code) }
func (d *clDevice) name() string          { return d.label }

func openDevice() (device, error) {
	for _, proc := range []*windows.LazyProc{platformIDs, deviceIDs, deviceInfo, createContext, createQueue, createProgram, buildProgram, createKernel, createBuffer, setArg, runKernel, readBuffer, writeBuffer, fillBuffer, releaseBuffer, releaseKernel, releaseProgram, releaseQueue, releaseContext} {
		if err := proc.Find(); err != nil {
			return nil, errors.New("系统未提供 OpenCL 计算接口")
		}
	}
	var count uint32
	status, _, _ := platformIDs.Call(0, 0, uintptr(unsafe.Pointer(&count)))
	if int32(status) != 0 || count == 0 {
		return nil, errors.New("系统未提供 OpenCL 计算平台")
	}
	platforms := make([]uintptr, count)
	status, _, _ = platformIDs.Call(uintptr(count), uintptr(unsafe.Pointer(&platforms[0])), 0)
	if int32(status) != 0 {
		return nil, clError("枚举平台", int32(status))
	}
	type candidate struct {
		id             uintptr
		unified, units uint32
	}
	var cards []candidate
	for _, platform := range platforms {
		const gpu = 1 << 2
		status, _, _ = deviceIDs.Call(platform, gpu, 0, 0, uintptr(unsafe.Pointer(&count)))
		if int32(status) != 0 || count == 0 {
			continue
		}
		ids := make([]uintptr, count)
		status, _, _ = deviceIDs.Call(platform, gpu, uintptr(count), uintptr(unsafe.Pointer(&ids[0])), 0)
		if int32(status) != 0 {
			continue
		}
		for _, id := range ids {
			c := candidate{id: id}
			// 优先独显，同类设备按计算单元数排序。
			deviceInfo.Call(id, 0x1035, 4, uintptr(unsafe.Pointer(&c.unified)), 0)
			deviceInfo.Call(id, 0x1002, 4, uintptr(unsafe.Pointer(&c.units)), 0)
			cards = append(cards, c)
		}
	}
	sort.SliceStable(cards, func(i, j int) bool {
		if cards[i].unified != cards[j].unified {
			return cards[i].unified < cards[j].unified
		}
		return cards[i].units > cards[j].units
	})
	var err error = errors.New("没有可用的 OpenCL 显卡")
	for _, card := range cards {
		var d *clDevice
		d, err = newCLDevice(card.id)
		if err == nil {
			return d, nil
		}
	}
	return nil, err
}

func newCLDevice(id uintptr) (*clDevice, error) {
	var label [512]byte
	status, _, _ := deviceInfo.Call(id, 0x102b, uintptr(len(label)), uintptr(unsafe.Pointer(&label[0])), 0)
	if int32(status) != 0 {
		return nil, clError("读取设备名称", int32(status))
	}
	d := &clDevice{label: windows.ByteSliceToString(label[:])}
	var code int32
	d.context, _, _ = createContext.Call(0, 1, uintptr(unsafe.Pointer(&id)), 0, 0, uintptr(unsafe.Pointer(&code)))
	if code != 0 {
		return nil, clError("创建上下文", code)
	}
	ready := false
	defer func() {
		if !ready {
			d.close()
		}
	}()
	d.queue, _, _ = createQueue.Call(d.context, id, 0, uintptr(unsafe.Pointer(&code)))
	if code != 0 {
		return nil, clError("创建队列", code)
	}
	source, err := windows.BytePtrFromString(kernelSource)
	if err != nil {
		return nil, err
	}
	d.program, _, _ = createProgram.Call(d.context, 1, uintptr(unsafe.Pointer(&source)), 0, uintptr(unsafe.Pointer(&code)))
	runtime.KeepAlive(source)
	if code != 0 {
		return nil, clError("读取碰撞内核", code)
	}
	status, _, _ = buildProgram.Call(d.program, 1, uintptr(unsafe.Pointer(&id)), 0, 0, 0)
	if int32(status) != 0 {
		return nil, clError("编译碰撞内核", int32(status))
	}
	name, _ := windows.BytePtrFromString("witnesses")
	d.kernel, _, _ = createKernel.Call(d.program, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&code)))
	if code != 0 {
		return nil, clError("创建碰撞内核", code)
	}
	d.input, _, _ = createBuffer.Call(d.context, 1<<2, 2*MaxShapes*unsafe.Sizeof(Bounds{}), 0, uintptr(unsafe.Pointer(&code)))
	if code != 0 {
		return nil, clError("创建轮廓缓冲区", code)
	}
	d.output, _, _ = createBuffer.Call(d.context, 1, MaxCells*4, 0, uintptr(unsafe.Pointer(&code)))
	if code != 0 {
		return nil, clError("创建候选表", code)
	}
	for i, buffer := range []uintptr{d.input, d.output} {
		status, _, _ = setArg.Call(d.kernel, uintptr(i), unsafe.Sizeof(buffer), uintptr(unsafe.Pointer(&buffer)))
		if int32(status) != 0 {
			return nil, clError("设置轮廓参数", int32(status))
		}
	}
	d.staging = make([]Bounds, 0, 2*MaxShapes)
	ready = true
	return d, nil
}

func (d *clDevice) close() {
	if d.input != 0 {
		releaseBuffer.Call(d.input)
	}
	if d.output != 0 {
		releaseBuffer.Call(d.output)
	}
	if d.kernel != 0 {
		releaseKernel.Call(d.kernel)
	}
	if d.program != 0 {
		releaseProgram.Call(d.program)
	}
	if d.queue != 0 {
		releaseQueue.Call(d.queue)
	}
	if d.context != 0 {
		releaseContext.Call(d.context)
	}
}

// witnesses 复用设备缓冲区，同步传输确保驱动不会持有返回后的 Go 切片。
func (d *clDevice) witnesses(moving, fixed []Bounds, width, height int) ([]uint32, error) {
	result := make([]uint32, width*height)
	// 固定轮廓仍在同一设备地址且逐项相等时，只上传本轮移动轮廓。
	// 形状数量或固定布局变化则仍以单次上传提交两组轮廓。
	upload := moving
	if d.residentMoving != len(moving) || !slices.Equal(d.staging[d.residentMoving:], fixed) {
		d.staging = append(append(d.staging[:0], moving...), fixed...)
		d.residentMoving = len(moving)
		upload = d.staging
	}
	status, _, _ := writeBuffer.Call(d.queue, d.input, 1, 0, uintptr(len(upload))*unsafe.Sizeof(Bounds{}), uintptr(unsafe.Pointer(&upload[0])), 0, 0, 0)
	runtime.KeepAlive(upload)
	if int32(status) != 0 {
		return nil, clError("上传轮廓", int32(status))
	}
	size := uintptr(len(result)) * 4
	var zero uint32
	status, _, _ = fillBuffer.Call(d.queue, d.output, uintptr(unsafe.Pointer(&zero)), 4, 0, size, 0, 0, 0)
	if int32(status) != 0 {
		return nil, clError("清空候选表", int32(status))
	}
	dimensions := [4]uint32{uint32(len(moving)), uint32(len(fixed)), uint32(width), uint32(height)}
	if dimensions != d.dimensions {
		status, _, _ = setArg.Call(d.kernel, 2, unsafe.Sizeof(dimensions), uintptr(unsafe.Pointer(&dimensions)))
		if int32(status) != 0 {
			return nil, clError("设置格网参数", int32(status))
		}
		d.dimensions = dimensions
	}
	work := uintptr(len(moving)) * uintptr(len(fixed))
	status, _, _ = runKernel.Call(d.queue, d.kernel, 1, 0, uintptr(unsafe.Pointer(&work)), 0, 0, 0, 0)
	if int32(status) != 0 {
		return nil, clError("计算候选碰撞", int32(status))
	}
	status, _, _ = readBuffer.Call(d.queue, d.output, 1, 0, size, uintptr(unsafe.Pointer(&result[0])), 0, 0, 0)
	if int32(status) != 0 {
		return nil, clError("读回候选碰撞", int32(status))
	}
	return result, nil
}
