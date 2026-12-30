package generator

// 文件职责：把同一配送布局比较中已验收的主组设施上界传给后续无依赖方的分离式组。
// 使用：只记录本次归约的真实成品数值。边界：不跨地理窗口、输入、比较器和恢复分支，不持有冻结快照。

import (
	core "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/workflow"
	"context"
	"net/url"
	"strings"
)

// distributorCeilingKey 职责：隔离一轮配送布局比较。使用：同一父候选的有序拓扑组。边界：不同输入和不同窗口不能共享上界。
type distributorCeilingKey struct{ root, input string }

// distributorCeilingOwner 职责：核对当前引擎节点是具名配送组的直接候选。
// 使用：主组成功事件与备用组装配入口。边界：子候选、规格和组名不匹配均放弃提前比较。
func distributorCeilingOwner(path, fingerprint, group string) (distributorCeilingKey, bool) {
	const marker = "/distributor-attempts/group:"
	at := strings.LastIndex(path, marker)
	if at <= 0 || fingerprint == "" || group == "" {
		return distributorCeilingKey{}, false
	}
	suffix := path[at+len(marker):]
	ordinal, leaf, ok := strings.Cut(suffix, ":"+url.PathEscape(group)+"/candidate:")
	if !ok || len(ordinal) != 6 || len(leaf) != 6 || strings.Trim(ordinal+leaf, "0123456789") != "" {
		return distributorCeilingKey{}, false
	}
	return distributorCeilingKey{path[:at], fingerprint}, true
}

// distributorBoundSource 职责：识别直接参选的配送黑盒主组。使用：成图验收之后。边界：不从保险和失败备用读取上界。
func distributorBoundSource(spec core.DistributorCandidateSpec) bool {
	return !spec.Recovery && spec.Topology == core.DistributorDenseBlackbox && len(spec.Fallback.AfterGroups) == 0
}

// distributorBoundTarget 职责：仅为不决定后继组是否触发的分离式拓扑启用提前比较。使用：组已启用后的装配入口。边界：不能干预后续依赖。
func distributorBoundTarget(spec core.DistributorCandidateSpec) bool {
	if spec.Recovery || spec.Topology != core.DistributorDenseDetached {
		return false
	}
	// 枚举器只从黑盒或街道分离式主组建立后续依赖。普通分离式独立参选，不能成为地面或街道救援的触发条件。
	if len(spec.Fallback.AfterGroups) == 0 {
		return !spec.Street
	}
	return spec.Fallback.RequireFailure && spec.Fallback.RequireNoSuccess
}

// rememberDistributorCeiling 职责：只记录先行黑盒主组已完成验收且形状达标的上界。
// 使用：按原比较器同一轮归约记录。边界：恢复、未通过规则和其它拓扑不能给备用组签发上界。
func (c *layoutCeilings) rememberDistributorCeiling(event workflow.CandidateEvent, r *runtime, spec core.DistributorCandidateSpec, best core.LayoutCeiling) {
	if event.Kind != "succeeded" || event.Context == nil || event.Context.Err() != nil || !distributorBoundSource(spec) || !best.TighterThan(core.LayoutCeiling{}) {
		return
	}
	input, err := workflow.SnapshotRead(event.Snapshot, r.keys.input, "")
	if err != nil || input == nil {
		return
	}
	key, ok := distributorCeilingOwner(event.Path, input.Fingerprint(), spec.GroupID)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.distributor == nil {
		c.distributor = make(map[distributorCeilingKey]core.LayoutCeiling)
	}
	if best.TighterThan(c.distributor[key]) {
		c.distributor[key] = best
	}
}

// priorDistributorCeiling 职责：在进入分离式末端拓扑时读取更早主组完整成品的设施上界。
// 使用：不改变组顺序和失败依赖。边界：没有符合条件的主组成品时完整尝试，非布局择优流程不使用。
func priorDistributorCeiling(ctx context.Context, node string, input *core.PreparedInput, spec core.DistributorCandidateSpec) context.Context {
	if !distributorBoundTarget(spec) || input == nil || workflow.ComparisonFor(ctx, "layout") == nil {
		return ctx
	}
	c, _ := ctx.Value(layoutCeilingKey{}).(*layoutCeilings)
	if c == nil {
		return ctx
	}
	path, ok := strings.CutSuffix(node, "/solve")
	if !ok {
		return ctx
	}
	key, ok := distributorCeilingOwner(path, input.Fingerprint(), spec.GroupID)
	if !ok {
		return ctx
	}
	c.mu.Lock()
	best := c.distributor[key]
	c.mu.Unlock()
	return core.WithDistributorFacilityLimit(ctx, best)
}
