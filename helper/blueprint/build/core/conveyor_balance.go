package build

// 文件职责：在已验证的汇流点识别共生产线的碎片份额，降低压缩走线时支路失衡的风险。
// 使用：多产物共用同一个生产节拍，有余料又有内需时，优先减少同一目标的悬殊分流。
// 边界：只在同类可用图之间计算软代价，不把等分假设当作游戏调度或硬校验，不改变实际端口流量。

import (
	"context"
	"math"

	"DysonSphereBox/utils/exact"
)

// feedEnd 职责：按同一规范流边和实际末端聚合。使用：区分分送到两台设备和同一接收端前的竞争支路。边界：不同物料或目标永不合并。
type feedEnd struct {
	edge         string
	item, target int
}

// feedShare 职责：统计本轮同一物理接点的已核验净流量。使用：累积总量与最小路。边界：只用于比较，精确守恒由规范流和实物校验负责。
type feedShare struct {
	minimum, sum float64
	count        int
}

// coProductImbalance 职责：度量同一供需边到同一接点若按最小支路均供时的缺口比例。使用：仅对同时向外排余料的多产物来源加计。边界：不同接点不相互抵消，总额最多折算为方形包络边长增加两格。
// 逻辑流：1. 确认有余料的联产源 => 2. 按同一规范边和接收实体分组 => 3. 从最小分支计算有界的均供风险。
func coProductImbalance(ctx context.Context, lanes []TransportLane) (float64, error) {
	type source struct {
		item  int
		mixed bool
	}
	var sources map[string]source
	done := ctx.Done()
	for i := range lanes {
		if i&255 == 0 && generationCancelled(done) {
			return 0, ctx.Err()
		}
		l := &lanes[i]
		if l.FlowKind != "leftover" || l.SourceNodeID == "" {
			continue
		}
		if sources == nil {
			sources = make(map[string]source)
		}
		s, ok := sources[l.SourceNodeID]
		if !ok {
			s.item = l.ItemID
		}
		s.mixed = s.mixed || s.item != l.ItemID
		sources[l.SourceNodeID] = s
	}
	if len(sources) == 0 {
		return 0, nil
	}
	for i := range lanes {
		if i&255 == 0 && generationCancelled(done) {
			return 0, ctx.Err()
		}
		l := &lanes[i]
		if s, ok := sources[l.SourceNodeID]; ok && !s.mixed && s.item != l.ItemID {
			s.mixed = true
			sources[l.SourceNodeID] = s
		}
	}
	byEnd := make(map[feedEnd]int)
	var shares []feedShare
	for i := range lanes {
		if i&255 == 0 && generationCancelled(done) {
			return 0, ctx.Err()
		}
		l := &lanes[i]
		if l.FlowKind != "internal" || l.EdgeID == "" || len(l.BuildingIndices) == 0 || !sources[l.SourceNodeID].mixed {
			continue
		}
		rate := exact.Float64(l.rate)
		if !finitePositive(rate) {
			continue
		}
		k := feedEnd{l.EdgeID, l.ItemID, l.BuildingIndices[len(l.BuildingIndices)-1]}
		idx, ok := byEnd[k]
		if !ok {
			idx = len(shares)
			byEnd[k] = idx
			shares = append(shares, feedShare{minimum: rate})
		}
		s := &shares[idx]
		s.minimum = min(s.minimum, rate)
		s.count++
		s.sum += rate
	}
	total := 0.
	for _, w := range shares {
		if w.count > 1 {
			total += max(0, 1-w.minimum*float64(w.count)/w.sum)
		}
	}
	return min(2, math.Round(total*1e6)/1e6), nil
}
