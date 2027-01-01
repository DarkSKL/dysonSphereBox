// Package layoutgpu 为制造区整数格候选批量寻找碰撞证据。
// 使用：每个勾选 GPU 的产业线订单共享一个会话，原有几何规则负责核实证据。
package layoutgpu

import (
	"context"
	"hash/maphash"
	"math/bits"
	"slices"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Bounds 是设备使用的世界包围盒，横向两轴以格为单位，竖向以米为单位。
type Bounds struct {
	Low, High [4]float32 // Low[3] 为形状类别，其余填充与 OpenCL float4 对齐。
}

// 单批上限约束驱动缓冲区与每单缓存的内存占用。
const MaxShapes = 512
const MaxCells = 65536

// Report 只记录本订单已完成并读回的设备批次。零批次可能来自模板复用。
type Report struct {
	Device    string `json:"device,omitempty"`
	Batches   int    `json:"batches"`
	CacheHits int    `json:"cacheHits,omitempty"`
	Rejected  int64  `json:"rejected"`
	Fallback  string `json:"fallback,omitempty"`
}

type device interface {
	name() string
	witnesses(moving, fixed []Bounds, width, height int) ([]uint32, error)
	close()
}

type contextKey struct{}

type cachedBatch struct {
	moving, fixed []Bounds
	width, height int
	cells         []uint32
}

// Session 持有一个订单的队列、设备资源与统计，各星球共用同一队列。
type Session struct {
	mu       sync.Mutex
	device   device
	report   Report
	disabled atomic.Bool
	rejected atomic.Int64
	seed     maphash.Seed
	cache    [512]cachedBatch
}

// WithSession 为当前订单启用按需初始化。CPU 订单不创建会话。
func WithSession(ctx context.Context) (context.Context, *Session) {
	s := &Session{seed: maphash.MakeSeed()}
	return context.WithValue(ctx, contextKey{}, s), s
}

// FromContext 取得当前仍可执行的会话，设备失败后剩余计算直接走 CPU。
func FromContext(ctx context.Context) *Session {
	s, _ := ctx.Value(contextKey{}).(*Session)
	if s == nil || s.disabled.Load() {
		return nil
	}
	return s
}

// Witnesses 返回每个格点的一对可能冲突的形状，零表示无证据。
// 设备失败或任务取消时放弃整个批次，由调用方使用完整 CPU 搜索。
func (s *Session) Witnesses(ctx context.Context, moving, fixed []Bounds, width, height int) []uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disabled.Load() || ctx.Err() != nil {
		return nil
	}
	if len(moving) == 0 || len(moving) > MaxShapes || len(fixed) == 0 || len(fixed) > MaxShapes ||
		width <= 0 || height <= 0 || width > MaxCells/height {
		return nil
	}
	// 相同轮廓常出现在其它模板。散列只选择槽位，逐值相等才复用设备结果。
	var slot *cachedBatch
	if width*height <= 8192 {
		hash := func(bounds []Bounds) uint64 {
			return maphash.Bytes(s.seed, unsafe.Slice((*byte)(unsafe.Pointer(&bounds[0])), len(bounds)*int(unsafe.Sizeof(Bounds{}))))
		}
		index := hash(moving) ^ bits.RotateLeft64(hash(fixed), 17) ^ uint64(width)
		slot = &s.cache[index%uint64(len(s.cache))]
		if slot.width == width && slot.height == height && slices.Equal(slot.moving, moving) && slices.Equal(slot.fixed, fixed) {
			s.report.CacheHits++
			return slot.cells
		}
	}
	var err error
	if s.device == nil {
		s.device, err = openDevice()
	}
	var result []uint32
	if err == nil {
		result, err = s.device.witnesses(moving, fixed, width, height)
	}
	if err != nil {
		s.report.Fallback = err.Error()
		s.closeLocked()
		return nil
	}
	s.report.Device = s.device.name()
	s.report.Batches++
	if slot != nil {
		*slot = cachedBatch{moving: slices.Clone(moving), fixed: slices.Clone(fixed), width: width, height: height, cells: result}
	}
	return result
}

// Rejected 只累计经原碰撞规则核实并跳过的位置。
func (s *Session) Rejected(count int64) { s.rejected.Add(count) }

// Report 在生成结束时读取实际设备和回退状态。
func (s *Session) Report() Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.report
	r.Rejected = s.rejected.Load()
	return r
}

func (s *Session) closeLocked() {
	s.disabled.Store(true)
	if s.device != nil {
		s.device.close()
		s.device = nil
	}
}

// Close 等待已提交的同步批次，释放本订单的设备资源。
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
}
