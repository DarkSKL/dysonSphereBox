package build

// 文件职责：按明确的已移除节点集合重建链引用。
// 使用：设施轨道和同向直段重采样。边界：不改动其它节点及方向。

import "slices"

// withoutDenseRouteCorners 职责：修复规范及共享带链引用；使用：改接完成后；边界：未发生裁剪的切片直接复用，共享底层数组不原地修改。
func withoutDenseRouteCorners(path []*placed, removed map[*placed]bool) []*placed {
	isRemoved := func(node *placed) bool { return removed[node] }
	if !slices.ContainsFunc(path, isRemoved) {
		return path
	}
	return slices.DeleteFunc(slices.Clone(path), isRemoved)
}
