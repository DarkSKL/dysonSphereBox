package workflowjournal

// 文件职责：重复调用展开后仅共享相同的静态节点字段，保留每次调用的身份、顺序和全部有向关联。
// 使用：当前图查询、任务登记和实际绑定共用。边界：不修改引擎的展开图，不放宽任务或日志上限，不跨任务缓存可变描述。

import (
	"bytes"
	"encoding/json"
	"maps"

	"DysonSphereBox/helper/blueprint/build/workflow"
)

// directGraphLimit 职责：指定原始 JSON 直接传输上限。使用：原协议范围内的图仍按原结构交付。边界：各 Store 的更小上限在序列化后独立生效。
const directGraphLimit = 4 << 20

// graphLink 职责：保存一次展开的定位字段。使用：每一条记录按位置对应一个模板下标。边界：Children 按原顺序写入，DefinitionPath 不重编号。
type graphLink struct {
	// Path、ParentPath 职责：保存当前和父级节点的定义地址。使用：事件关联。边界：根节点没有父级。
	Path       string `json:"path"`
	ParentPath string `json:"parentPath,omitempty"`
	// ID 职责：保留本地名称。使用：在读取模板前即可显示名称。边界：名称可重复，不能代替 Path。
	ID string `json:"id"`
	// Children 职责：保留展开后所有直接子节点。使用：按原控制顺序遍历。边界：不合并分支、候选或回退。
	Children []string `json:"children,omitempty"`
}

// expandedBeyondLimit 职责：按必需字段和非空引用计算原图 JSON 字节下界。使用：明显无法直传时避免生成巨型中间串。
// 边界：只计必然出现的原始字节，转义及可选字段只会增加长度。其余情况由实际序列化长度决定。
func expandedBeyondLimit(nodes []workflow.NodeDescription) bool {
	size := 0
	for i := range nodes {
		n := &nodes[i]
		size += len(`{"source":"","path":"","id":"","type":"","relation":""}`) + len(n.Source) + len(n.Path) + len(n.ID) + len(n.Type) + len(n.Relation)
		if n.ParentPath != "" {
			size += len(`,"parentPath":""`) + len(n.ParentPath)
		}
		if n.Tool != "" {
			size += len(`,"tool":""`) + len(n.Tool)
		}
		if size > directGraphLimit {
			return true
		}
	}
	return false
}

// sameDefinition 职责：逐字段确认静态描述相同。使用：名称命中后再检查控制、参数、参数来源和工具版本。
// 边界：三个定位字段只出现在实例中。任何元数据差异都单独入表，不借用其它节点的参数。
func sameDefinition(a, b *workflow.NodeDescription) bool {
	return a.ID == b.ID && a.Source == b.Source && a.SchemaID == b.SchemaID && a.Tool == b.Tool && a.Call == b.Call &&
		a.Type == b.Type && a.Relation == b.Relation && a.ParametersTruncated == b.ParametersTruncated &&
		bytes.Equal(a.Control, b.Control) && bytes.Equal(a.Parameters, b.Parameters) && bytes.Equal(a.ParameterSchema, b.ParameterSchema) && maps.Equal(a.ParameterSources, b.ParameterSources)
}

// marshalGraph 职责：按实际大小选用完整图或共享静态字段的等价表示。使用：超过直接传输限制时只编码一次位置和一份静态定义。
// 边界：按每个名字最近一次定义尝试共享，避免同名不同参数导致平方次比较。未命中只多存一项，绝不截断。
func marshalGraph(graph workflow.PlanDescription) ([]byte, error) {
	if !expandedBeyondLimit(graph.Nodes) {
		raw, err := json.Marshal(graph)
		if err != nil || len(raw) <= directGraphLimit {
			return raw, err
		}
	}
	links := make([]graphLink, len(graph.Nodes))
	refs := make([]int, len(graph.Nodes))
	templates := make([]workflow.NodeDescription, 0)
	type key struct{ source, id, relation string }
	prev := make(map[key]int)
	for i := range graph.Nodes {
		n := &graph.Nodes[i]
		links[i] = graphLink{Path: n.Path, ParentPath: n.ParentPath, ID: n.ID, Children: n.Children}
		k := key{n.Source, n.ID, n.Relation}
		pos, found := prev[k]
		if !found || !sameDefinition(n, &templates[pos]) {
			t := *n
			t.Path, t.ParentPath, t.Children = "", "", nil
			pos = len(templates)
			templates = append(templates, t)
			prev[k] = pos
		}
		refs[i] = pos
	}
	return json.Marshal(struct {
		Tools           []workflow.ToolDescription `json:"tools,omitempty"`
		ID              string                     `json:"id"`
		Fingerprint     string                     `json:"fingerprint"`
		Nodes           []graphLink                `json:"nodes"`
		Templates       []workflow.NodeDescription `json:"templates"`
		TemplateIndices []int                      `json:"templateIndices"`
	}{graph.Tools, graph.ID, graph.Fingerprint, links, templates, refs})
}

// admitGraph 职责：对已序列化的完全相同的冻结图共用不可变字节。使用：只在持锁登记或绑定时调用。
// 边界：最多检查本实例的八个记录，不以同名或相同指纹替代逐字节比较。返回实际新增字节数及加入后所有图的独占总量。
func (s *Store) admitGraph(raw []byte) (stored []byte, added, total int) {
	stored, added = raw, len(raw)
	seen := make(map[*byte]bool, len(s.entries))
	for _, entry := range s.entries {
		b := entry.graph
		if len(b) == 0 || seen[&b[0]] {
			continue
		}
		seen[&b[0]] = true
		total += len(b)
		if added != 0 && bytes.Equal(b, raw) {
			stored, added = b, 0
		}
	}
	return stored, added, total + added
}

// releaseCost 职责：计算移除一个记录时实际释放的图与事件字节。使用：持锁删除前调用。
// 边界：所有事件归单个任务，图由最后一名使用者释放。所有活引用指向完整且不再修改的同一片字节。
func (s *Store) releaseCost(entry *record) int {
	if len(entry.graph) > 0 {
		for _, other := range s.entries {
			if other != entry && len(other.graph) > 0 && &other.graph[0] == &entry.graph[0] {
				return entry.bytes - len(entry.graph)
			}
		}
	}
	return entry.bytes
}
