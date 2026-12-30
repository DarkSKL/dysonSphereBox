package generator

// 文件职责：把已通过完整验收的上界限于本轮使用 layout 比较器的候选组。
// 使用：不同窗口、不同组、不同任务分别维护。候选只读取值，不保留其他工作区。
// 边界：首个成功、备用恢复和独立运输余量比较不能向普通布局提供上界。

import (
	core "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/workflow"
	"context"
	"sync"
)

// layoutCeilingKey 职责：隔离任务内的上界存储。使用：任务上下文。边界：不作为跨任务缓存键。
type layoutCeilingKey struct{}

// layoutCeilings 职责：保存任务内逐组的定稿成本；使用：写入和读取都在锁内按值复制；边界：没有跨任务全局缓存。
type layoutCeilings struct {
	mu     sync.Mutex
	groups map[*workflow.ComparisonScope]core.LayoutCeiling
	// distributor 只在同一配送归约内保留先行主组的完整验收上界。
	distributor map[distributorCeilingKey]core.LayoutCeiling
}

// remember 职责：提取不含恢复条件的同组上界；使用：候选 succeeded 后调用；边界：不从未完成、旁支和可恢复失败推导上界。
func (c *layoutCeilings) remember(event workflow.CandidateEvent, r *runtime, snapshot core.VerifiedSnapshot) {
	group := workflow.ComparisonFor(event.Context, "layout")
	if group == nil {
		return
	}
	choice, err := workflow.SnapshotRead(event.Snapshot, r.keys.choice, "")
	if err != nil || choice.Family != "connected" && choice.Family != "station" && (choice.Family != "distributor" || choice.Distributor.Recovery) {
		return
	}
	candidate := snapshot.LayoutCeiling()
	if choice.Family == "distributor" {
		c.rememberDistributorCeiling(event, r, choice.Distributor, candidate)
	}
	c.mu.Lock()
	if candidate.TighterThan(c.groups[group]) {
		c.groups[group] = candidate
	}
	c.mu.Unlock()
}

// currentLayoutCeiling 职责：取得本比较组的最新值；使用：定稿时只读一次；边界：无比较组或无已验收图时保持完整搜索。
func currentLayoutCeiling(ctx context.Context) core.LayoutCeiling {
	group := workflow.ComparisonFor(ctx, "layout")
	c, _ := ctx.Value(layoutCeilingKey{}).(*layoutCeilings)
	if c == nil || group == nil {
		return core.LayoutCeiling{}
	}
	c.mu.Lock()
	v := c.groups[group]
	c.mu.Unlock()
	return v
}
