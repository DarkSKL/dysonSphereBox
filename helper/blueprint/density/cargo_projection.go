package density

// 文件职责：在连接和编号固定的同一份记录上，逐个核验球面落点的货物取放。
// 使用：连续纬圈复核独占一个投影器；边界：只沿用编号和带邻接，每个落点重新判定合流主路和样本。

import (
	"fmt"
	"sync"

	"DysonSphereBox/helper/blueprint"
)

// CargoProjection 职责：保存一份固定邻接的球面采样器；使用：同一图纸依次切换纬圈；边界：不接收平面选项，不向外暴露可复用的采样器。跨调用组合取放证据时应独占实例。
type CargoProjection struct {
	// mu 职责：隔离落点切换和一次读取；使用：覆盖检查坐标到重判邻接的全过程；边界：不同落点的采样不能混用。
	mu sync.Mutex
	// sampler 职责：独占记录编号、带边及当前坐标；使用：按当前落点解析取放；边界：旧位置缓存不带入下一轮。
	sampler *CargoSampler
}

// NewCargoProjection 职责：建立一次性球面记录拓扑；使用：首个落点执行完整建图；边界：后续只能替换同一记录顺序的坐标。
func NewCargoProjection(records []blueprint.Building, positions []CargoPoint) (*CargoProjection, error) {
	s, err := NewCargoSampler(records, positions)
	if err != nil {
		return nil, err
	}
	// 固定偏移通常只读取一到五个样本，保留完整段长并按需计算这些点。
	s.projectionCurves = []cargoBaseCurve{}
	return &CargoProjection{sampler: s}, nil
}

// Reproject 职责：将同一张蓝图放到下一组世界坐标；使用：按原始记录顺序传入坐标；边界：错误时保持上一轮完整状态，成功后清空旧段及失败缓存。
func (p *CargoProjection) Reproject(positions []CargoPoint) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.sampler
	if s == nil || len(positions) != len(s.slots) {
		return ErrCargoGeometry
	}
	for i, slot := range s.slots {
		if slot == 0 {
			continue
		}
		if !cargoFinite(positions[i]) {
			return fmt.Errorf("%w：带%d的模型或坐标", ErrCargoGeometry, s.belts[slot-1].id)
		}
		if _, ok := cargoUnit(positions[i]); !ok {
			return fmt.Errorf("%w：带%d位于行星原点", ErrCargoGeometry, s.belts[slot-1].id)
		}
	}
	for i, slot := range s.slots {
		if slot == 0 {
			continue
		}
		b := &s.belts[slot-1]
		b.node.position = positions[i]
		b.cache, b.ready = cargoCachedSegment{}, false
	}
	s.projectionCurves = s.projectionCurves[:0]
	// 侧入方向随世界坐标变化。只复用稳定的相邻编号，主入、支入和朝向错误在这里重新计算。
	s.resolvePathLinks()
	return nil
}

// ResolveAt 职责：按当前落点解析单个锚点；使用：验证固定偏移；边界：返回值不持有投影器内部存储。
func (p *CargoProjection) ResolveAt(anchor int32, offset int) (CargoSample, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sampler == nil {
		return CargoSample{}, ErrCargoGeometry
	}
	return p.sampler.ResolveAt(anchor, offset)
}

// PickupWindowAt 职责：核验当前落点的取货窗口；使用：检查五个位置；边界：窗口中每个样本均来自同一落点。
func (p *CargoProjection) PickupWindowAt(anchor int32, offset int) ([5]CargoSample, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sampler == nil {
		return [5]CargoSample{}, ErrCargoGeometry
	}
	return p.sampler.PickupWindowAt(anchor, offset)
}

// ForwardSampleDistance 职责：核验沿正向货路的采样间距；使用：核对喷涂和取货的先后；边界：两个输入样本须取自本轮。
func (p *CargoProjection) ForwardSampleDistance(from, to CargoSample) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sampler == nil {
		return 0, ErrCargoGeometry
	}
	return p.sampler.ForwardSampleDistance(from, to)
}
