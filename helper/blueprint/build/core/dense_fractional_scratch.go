package build

// 文件职责：回收一次全图布线使用的分数端点静态检查表。
// 使用：仅主路由从构建独立索引到全部路径处理完毕期间独占。边界：复用空容器，候选间不传递几何结论、权限和动态障碍。

import "sync"

// idleFractionalTables 职责：减少不同候选连续扩充大键表的分配。使用：按路由环境独占借还。边界：表中都是纯数值，不保留实体、候选或上下文引用。
var idleFractionalTables sync.Pool

// acquire 职责：为空索引取得已清空的端点表。使用：全图布线开始。边界：有状态索引不能覆盖，池未命中沿用按需分配。
func (edges *denseFractionalEdges) acquire() {
	if edges.half != nil || edges.other != nil {
		return
	}
	if empty, ok := idleFractionalTables.Get().(denseFractionalEdges); ok {
		*edges = empty
	}
}

// release 职责：解绑两张独立的端点表并清空保留部分。使用：最后一个同步消费者退出时归还。边界：跳过稀疏及过大的表，取消和失败同样不能留下旧结果。
func (edges *denseFractionalEdges) release() {
	old := *edges
	*edges = denseFractionalEdges{}
	if n := len(old.half); n < 256 || n > 65536 {
		old.half = nil
	}
	if n := len(old.other); n < 64 || n > 16384 {
		old.other = nil
	}
	if old.half != nil || old.other != nil {
		clear(old.half)
		clear(old.other)
		idleFractionalTables.Put(old)
	}
}
