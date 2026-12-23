package r2modman

// 文件职责：为 Profile 启用、禁用和移除构建依赖图及权限快照。
// 使用：实盘变更计划与旧缓存内存升级共用。
// 边界：只有安装清单参与计算，损坏版本和缺失依赖不猜测可用性。

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// versionNumber 职责：表示有效的三段非负版本。使用：清单展示和依赖下限核对。边界：不猜测缺失段、预发行标签或打包版本。
type versionNumber [3]uint64

// 职责：从只有十进制数字的三段文本解析版本。使用：旧快照版本与依赖标识。边界：无效文本不转成零版本。
func parseVersion(value string) (versionNumber, bool) {
	var out versionNumber
	parts := strings.Split(value, ".")
	if len(parts) != len(out) {
		return out, false
	}
	for index, part := range parts {
		if part == "" || strings.IndexFunc(part, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return out, false
		}
		parsed, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return out, false
		}
		out[index] = parsed
	}
	return out, true
}

// String 职责：以三段文本表示版本。使用：实际清单版本展示。边界：不对无效版本调用。
func (v versionNumber) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// 职责：比较三段最低需求。使用：启用依赖前。边界：只有双方版本已解析时调用。
func (v versionNumber) atLeast(minimum versionNumber) bool {
	for index := range v {
		if v[index] != minimum[index] {
			return v[index] > minimum[index]
		}
	}
	return true
}

// dependencyEdge 职责：记录一条清单依赖。使用：正向启用和反向保护。边界：target 为 -1 表示无法唯一定位安装对象。
type dependencyEdge struct {
	raw     string
	target  int
	minimum versionNumber
	valid   bool
}

// modGraph 职责：索引当前清单的包身份、版本和双向依赖。使用：每份 Profile 快照构建一次。边界：不执行文件读写，不修改输入。
type modGraph struct {
	mods     []Mod
	byName   map[string]int
	needs    [][]dependencyEdge
	users    [][]int
	versions []versionNumber
	known    []bool
}

// 职责：产生稳定、大小写无关的 Profile 清单 key。使用：依赖查找与确认范围核验。边界：不是包归属或路径授权。
func modKey(name string) string { return strings.ToLower(name) }

// 职责：将明确和可定位但无效的依赖分别纳入正反向索引。使用：读展示与实际计划。边界：损坏依赖仍可阻止移除其明确指向的包。
func buildModGraph(mods []Mod) *modGraph {
	g := &modGraph{mods: mods, byName: make(map[string]int, len(mods)), needs: make([][]dependencyEdge, len(mods)), users: make([][]int, len(mods)), versions: make([]versionNumber, len(mods)), known: make([]bool, len(mods))}
	for index, mod := range mods {
		key := modKey(mod.Name)
		if _, exists := g.byName[key]; exists {
			g.byName[key] = -1
		} else {
			g.byName[key] = index
		}
		g.versions[index], g.known[index] = parseVersion(mod.Version)
	}
	for index, mod := range mods {
		seen := make(map[int]bool)
		for _, raw := range mod.Dependencies {
			edge := g.parseDependency(raw)
			g.needs[index] = append(g.needs[index], edge)
			if edge.target >= 0 && !seen[edge.target] {
				g.users[edge.target] = append(g.users[edge.target], index)
				seen[edge.target] = true
			}
		}
	}
	return g
}

// 职责：从声明中确定完整身份和版本。使用：单次构图。边界：损坏引用仅保护明确指向的包，不缩短缺失包的名称。
func (g *modGraph) parseDependency(raw string) dependencyEdge {
	edge := dependencyEdge{raw: raw, target: -1}
	key := modKey(raw)
	cut := strings.LastIndexByte(key, '-')
	if cut > 0 {
		if min, ok := parseVersion(key[cut+1:]); ok {
			edge.minimum, edge.valid = min, true
			if index, ok := g.byName[key[:cut]]; ok {
				edge.target = index
			}
			return edge
		}
	}
	if index, ok := g.byName[key]; ok {
		edge.target = index
		return edge
	}
	// 可识别的三段版本基础仍然界定真实包名，例如 1.2.3-preview。
	for end := cut; end > 0; {
		start := strings.LastIndexByte(key[:end], '-')
		if start <= 0 {
			break
		}
		if _, ok := parseVersion(key[start+1 : end]); ok {
			if index, ok := g.byName[key[:start]]; ok {
				edge.target = index
			}
			return edge
		}
		end = start
	}
	if cut > 0 {
		if index, ok := g.byName[key[:cut]]; ok {
			edge.target = index
		}
	}
	return edge
}

// 职责：遍历待启用包及全部直接、间接依赖。使用：生成启用计划。边界：检查每条版本需求和已启用包的可用性，合法循环只访问一次。
func (g *modGraph) enable(target int, verifyEnabled func(Mod) error) ([]int, error) {
	visited := make([]bool, len(g.mods))
	stack := []int{target}
	var indices []int
	for len(stack) > 0 {
		index := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[index] {
			continue
		}
		visited[index] = true
		if !g.mods[index].Enabled && !g.known[index] {
			return nil, fmt.Errorf("模组 %s 的已安装版本未知，请先在 r2modman 中修复", g.mods[index].DisplayName)
		}
		for _, edge := range g.needs[index] {
			if !edge.valid {
				return nil, fmt.Errorf("依赖 %q 的版本声明无效，请先在 r2modman 中修复", edge.raw)
			}
			if edge.target < 0 {
				return nil, fmt.Errorf("缺少依赖 %s，请先在 r2modman 中安装", edge.raw)
			}
			if !g.known[edge.target] || !g.versions[edge.target].atLeast(edge.minimum) {
				return nil, fmt.Errorf("依赖 %s 的已安装版本 %q 不满足要求，请先在 r2modman 中更新", edge.raw, g.mods[edge.target].Version)
			}
			if !visited[edge.target] {
				stack = append(stack, edge.target)
			}
		}
		if g.mods[index].Enabled {
			if err := verifyEnabled(g.mods[index]); err != nil {
				return nil, fmt.Errorf("已启用模组 %s 的文件不可用，请先在 r2modman 中修复：%w", g.mods[index].Name, err)
			}
		} else {
			indices = append(indices, index)
		}
	}
	sort.Ints(indices)
	return indices, nil
}

// 职责：收集目标及启用中的反向依赖闭包。使用：禁用确认与缓存权限。边界：已禁用的用户不需要联动，合法循环去重。
func (g *modGraph) disable(target int) []int {
	seen := map[int]bool{target: true}
	queue := []int{target}
	for next := 0; next < len(queue); next++ {
		for _, index := range g.users[queue[next]] {
			if g.mods[index].Enabled && !seen[index] {
				seen[index] = true
				queue = append(queue, index)
			}
		}
	}
	if !g.mods[target].Enabled {
		queue = queue[1:]
	}
	sort.Ints(queue)
	return queue
}

// 职责：保护移除仍被其他包引用的目标。使用：操作前及缓存权限列表。边界：已禁用依赖者仍属于 Profile，自环本身不阻止移除。
func (g *modGraph) removable(target int) error {
	for _, index := range g.users[target] {
		if index != target {
			return fmt.Errorf("%s 依赖此模组，请先处理依赖者", g.mods[index].DisplayName)
		}
	}
	return nil
}

// 职责：通过单份依赖图派生包的显示权限。使用：实盘读取和旧缓存恢复。边界：每个启用闭包独立遍历，仅生成 DTO 必需的完整联动列表。
func updateModPermissions(mods []Mod) {
	g := buildModGraph(mods)
	for index := range mods {
		mod := &mods[index]
		mod.CanDisable, mod.CanRemove = mod.CanManage, mod.CanManage
		mod.DisableReason, mod.RemoveReason = "", ""
		mod.DisableWith = []string{}
		if !mod.CanManage {
			mod.DisableReason, mod.RemoveReason = mod.Warning, mod.Warning
			continue
		}
		for _, affected := range g.disable(index) {
			if affected == index {
				continue
			}
			if !mods[affected].CanManage && mod.CanDisable {
				mod.CanDisable = false
				mod.DisableReason = fmt.Sprintf("联动范围包含不能直接管理的模组 %s", mods[affected].DisplayName)
			}
			mod.DisableWith = append(mod.DisableWith, mods[affected].Name)
		}
		if err := g.removable(index); err != nil {
			mod.CanRemove, mod.RemoveReason = false, err.Error()
		}
	}
}
