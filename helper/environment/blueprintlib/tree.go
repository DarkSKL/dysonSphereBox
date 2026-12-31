package blueprintlib

// 文件职责：维护蓝图扫描结果的层级索引。
// 使用：目录查询、移动、迁移和删除按本次扫描查找节点。
// 边界：只处理内存数据，不读写游戏目录、数据库或绑定类型。

import (
	"slices"

	env "DysonSphereBox/helper/environment"
)

// Tree 职责：索引一次扫描的节点和直接子项；使用：目录列表、批量删除和迁移预览复用。
// 边界：不缓存到下一次调用，保留扫描次序以及旧实现对重复 ID 的取值规则。
type Tree struct {
	// nodes 与下标映射来自同一份只读扫描结果。
	nodes []env.BlueprintResource
	// byID 中首个节点供查找和移动使用，末个节点供原先覆盖写入的面包屑使用。
	byID map[string]nodePositions
	// children 只保存下标，顺序与扫描结果一致。
	children map[string][]int
}

// nodePositions 职责：记录同一 ID 的首尾下标；使用：按原入口取值；边界：不改变或重排原节点。
type nodePositions struct{ first, last int }

// Index 职责：为蓝图库建立一次性索引；使用：同一批次需要多次查找或遍历子树时使用。
// 边界：不得复用到镜像已被修改之后，调用方仍负责重新扫描。
func Index(nodes []env.BlueprintResource) Tree {
	tree := Tree{nodes: nodes, byID: make(map[string]nodePositions, len(nodes)), children: make(map[string][]int)}
	for i, node := range nodes {
		pos, ok := tree.byID[node.ID]
		if !ok {
			pos.first = i
		}
		pos.last = i
		tree.byID[node.ID] = pos
		tree.children[node.ParentID] = append(tree.children[node.ParentID], i)
	}
	return tree
}

// Find 职责：返回同 ID 的第一个扫描节点；使用：批量删除、移动和迁移；边界：未知 ID 交由调用方报告。
func (tree Tree) Find(id string) (env.BlueprintResource, bool) {
	pos, ok := tree.byID[id]
	if !ok {
		return env.BlueprintResource{}, false
	}
	return tree.nodes[pos.first], true
}

// ChildCount 职责：统计直接子项；使用：目录列表展示；边界：不计算深层后代或过滤后的数量。
func (tree Tree) ChildCount(id string) int { return len(tree.children[id]) }

// Breadcrumbs 职责：从根到当前目录返回文件夹序列；使用：列表页转换为面包屑。
// 边界：父节点缺失、不是文件夹或发生循环时停止，根目录返回空列表。
func (tree Tree) Breadcrumbs(id string) []env.BlueprintResource {
	folders := []env.BlueprintResource{}
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		pos, ok := tree.byID[id]
		if !ok || tree.nodes[pos.last].Type != "folder" {
			break
		}
		seen[id] = true
		folder := tree.nodes[pos.last]
		folders = append(folders, folder)
		id = folder.ParentID
	}
	slices.Reverse(folders)
	return folders
}

// Contains 职责：判断目标是否为所选节点自身或其下级；使用：移动前拒绝循环。
// 边界：空目标为根目录，遇到断链或已有环路时沿用原判断。
func (tree Tree) Contains(sourceID, targetID string) bool {
	seen := map[string]bool{}
	for targetID != "" && !seen[targetID] {
		if targetID == sourceID {
			return true
		}
		seen[targetID] = true
		node, ok := tree.Find(targetID)
		if !ok {
			return false
		}
		targetID = node.ParentID
	}
	return false
}

// FileIDs 职责：展开单个蓝图或整个目录子树；使用：单删、批删及迁移确定影响范围。
// 边界：按原深度优先顺序返回文件 ID，重复路径只在当前递归链上防环，不合并其他分支。
func (tree Tree) FileIDs(selected env.BlueprintResource) []string {
	if selected.Type == "blueprint" {
		return []string{selected.ID}
	}
	ids := []string{}
	active := map[string]bool{}
	var visit func(string)
	visit = func(folder string) {
		if active[folder] {
			return
		}
		active[folder] = true
		for _, i := range tree.children[folder] {
			child := tree.nodes[i]
			if child.Type == "blueprint" {
				ids = append(ids, child.ID)
			} else {
				visit(child.ID)
			}
		}
		delete(active, folder)
	}
	visit(selected.ID)
	return ids
}

// EnabledFiles 职责：筛选需要迁移的已启用蓝图；使用：生成迁移预览。
// 边界：单个文件保留选中的节点，文件夹先确认成员再按原始扫描次序输出，缺失状态不算启用。
func (tree Tree) EnabledFiles(selected env.BlueprintResource, states map[string]string) []env.BlueprintResource {
	files := []env.BlueprintResource{}
	if selected.Type == "blueprint" {
		if states[selected.ID] == env.EnvironmentStateEnabled {
			files = append(files, selected)
		}
		return files
	}
	enabled := map[string]bool{}
	for _, id := range tree.FileIDs(selected) {
		if states[id] == env.EnvironmentStateEnabled {
			enabled[id] = true
		}
	}
	for _, node := range tree.nodes {
		if node.Type == "blueprint" && enabled[node.ID] {
			files = append(files, node)
		}
	}
	return files
}
