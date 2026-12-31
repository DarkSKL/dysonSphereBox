package industryplan

// 文件职责：标识同批退件可能中断的并行试摆。使用：控制制造工区提示的发布时机。
// 边界：不改变工位数量、派工顺序和滚动派工的判断。

import "context"

type concurrentLayoutKey struct{}

// ConcurrentLayout 标识允许同伴退件中断本工位的并行试摆，包括全部工地同时开工的批次。
// 同一工区仍可复用精确占地记录，跨占地提示和直连失败计数等待本轮试摆正常结束后再发布。
func ConcurrentLayout(ctx context.Context) bool {
	_, ok := ctx.Value(concurrentLayoutKey{}).(struct{})
	return ok
}
