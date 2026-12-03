package industryplan

// 职责：向逐星回调传递上一个验收档位的矿区实物句柄；使用：充分开发的前档分工及其修复。
// 边界：不解释工作区的实物类型；普通候选不携带句柄。

import "context"

// miningArtifactsKey 按本轮分工限定只读的前档施工证据。
type miningArtifactsKey struct{}

// withMiningArtifacts 将当前候选持有的实物传给所有并行核验回调。
func withMiningArtifacts(ctx context.Context, artifacts map[int64]any) context.Context {
	if len(artifacts) == 0 {
		return ctx
	}
	return context.WithValue(ctx, miningArtifactsKey{}, artifacts)
}

// ExpansionMiningArtifact 返回此次充分开发候选对指定星球的上档施工句柄。
func ExpansionMiningArtifact(ctx context.Context, planetID int64) any {
	artifacts, _ := ctx.Value(miningArtifactsKey{}).(map[int64]any)
	return artifacts[planetID]
}
