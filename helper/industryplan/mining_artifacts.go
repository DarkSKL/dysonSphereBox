package industryplan

// 职责：向逐星回调传递上一个验收档位的矿区实物句柄；使用：充分开发的前档分工及其修复。
// 边界：不解释工作区的实物类型；普通候选不携带句柄。

import "context"

// miningArtifactProvider 职责：让施工器单独提供上档矿区凭证。使用：分工换档时按需提取。
// 边界：句柄须持有回放所需的只读实物，规划层不解释其内容。
type miningArtifactProvider interface {
	// ExpansionMiningHandle 返回供下一档使用的句柄，空值表示沿用原施工句柄。
	ExpansionMiningHandle() any
}

// expansionMiningHandle 职责：拆出矿区回放所需的最小句柄。使用：只处理已有实接矿量的回执。
// 边界：原句柄为空、施工器未实现拆分或未提供替代值时，保持原来的凭证身份。
func expansionMiningHandle(artifact any) any {
	if provider, ok := artifact.(miningArtifactProvider); ok {
		if handle := provider.ExpansionMiningHandle(); handle != nil {
			return handle
		}
	}
	return artifact
}

// miningArtifactsKey 按本轮分工限定只读的前档施工证据。
type miningArtifactsKey struct{}

// withMiningArtifacts 将当前候选持有的实物传给所有并行核验回调。
func withMiningArtifacts(ctx context.Context, artifacts map[int64]any) context.Context {
	if len(artifacts) == 0 {
		return ctx
	}
	return context.WithValue(ctx, miningArtifactsKey{}, artifacts)
}

// ExpansionMiningArtifact 返回本次充分开发候选对指定星球的上档矿区句柄。普通候选或未接矿星球返回空值。
func ExpansionMiningArtifact(ctx context.Context, planetID int64) any {
	artifacts, _ := ctx.Value(miningArtifactsKey{}).(map[int64]any)
	return artifacts[planetID]
}
