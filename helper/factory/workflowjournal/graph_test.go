package workflowjournal

// 文件职责：用真实执行图验证大图共享，并对照所有实例和事件。使用：日志单测及竞态测试。
// 边界：不更改默认容量，不忽略未执行的候选和分支，不依赖图中节点总数或任意固定的短 ID。

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/workflow"
)

// verifyExpandedPlan 职责：对比线上查询与直接编码的完整图。使用：逐实例还原全部字段并核对工具集合。
// 边界：模板不能替代定位字段，缺少任一节点或子边必须失败。
func verifyExpandedPlan(t *testing.T, full, got *PlanDescription) {
	t.Helper()
	if got == nil || got.Fingerprint != full.Fingerprint || got.ID != full.ID || !reflect.DeepEqual(got.Tools, full.Tools) || len(got.Nodes) != len(full.Nodes) || len(got.TemplateIndices) != len(full.Nodes) || len(got.Templates) == 0 {
		t.Fatal("图身份、工具或完整节点数不符")
	}
	visited := map[string]bool{}
	for i, r := range got.Nodes {
		ref := got.TemplateIndices[i]
		if ref < 0 || ref >= len(got.Templates) || r.Path == "" || visited[r.Path] {
			t.Fatalf("节点 %d 路径、引用重复或越界", i)
		}
		visited[r.Path] = true
		copy := got.Templates[ref]
		if copy.ID != r.ID || copy.Path != "" || copy.ParentPath != "" || len(copy.Children) > 0 {
			t.Fatalf("模板误带其它调用的位置：%d", i)
		}
		copy.Path, copy.ParentPath, copy.Children = r.Path, r.ParentPath, r.Children
		if !reflect.DeepEqual(copy, full.Nodes[i]) {
			t.Fatalf("第 %d 项未能还原：%+v / %+v", i, copy, full.Nodes[i])
		}
	}
	for _, n := range got.Nodes {
		if n.ParentPath != "" && !visited[n.ParentPath] {
			t.Fatal("父节点丢失", n.Path)
		}
		for _, id := range n.Children {
			if !visited[id] {
				t.Fatal("子节点丢失", id)
			}
		}
	}
}

// TestBuiltinGraphJournal 职责：以同一张真图核对公开描述、实际任务绑定与原图内容。使用：验证有界记录和关联事件。
// 边界：小图可继续旧格式，大图只能完整返回或按预算拒绝。
func TestBuiltinGraphJournal(t *testing.T) {
	t.Setenv("DSBOX_BLUEPRINT_WORKFLOWS", "")
	graph, err := build.DescribeWorkflow()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	var full PlanDescription
	if err = decodeWireJSON(raw, &full); err != nil {
		t.Fatal(err)
	}
	desc := Describe(graph, nil)
	if desc.Code != "ok" || desc.Graph == nil {
		t.Fatalf("当前工作流不可读：%s", desc.Message)
	}
	coded, err := json.Marshal(desc.Graph)
	if err != nil || len(coded) > directGraphLimit {
		t.Fatalf("公开图仍超过容量：%d %v", len(coded), err)
	}
	t.Logf("原始 %d 字节，公开 %d 字节，%d 个实例，%d 个静态模板", len(raw), len(coded), len(graph.Nodes), len(desc.Graph.Templates))
	if len(raw) > directGraphLimit {
		verifyExpandedPlan(t, &full, desc.Graph)
	} else if !reflect.DeepEqual(&full, desc.Graph) {
		t.Fatal("小图发生变化")
	}
	s := new(Store)
	defer s.Close()
	w, err := s.Reserve("real-graph")
	if err != nil {
		t.Fatal(err)
	}
	if err = w.BindPlan(graph); err != nil {
		t.Fatal(err)
	}
	n := graph.Nodes[0]
	if err = w.Append(workflow.ExecutionEvent{Sequence: 1, DefinitionPath: n.Path, Path: "live", Type: n.Type, Status: "started", Fingerprint: graph.Fingerprint}); err != nil {
		t.Fatal(err)
	}
	if err = w.Finish("succeeded", "OK", "完成"); err != nil {
		t.Fatal(err)
	}
	task := s.Snapshot("real-graph")
	if task.Code != "ok" || !task.TrackingAvailable || task.EventCount != 1 || task.Fingerprint != graph.Fingerprint {
		t.Fatal("任务未实际绑定", task.TrackingErrorMessage)
	}
	if len(raw) > directGraphLimit {
		verifyExpandedPlan(t, &full, task.Graph)
	}
	page := s.Read("real-graph", 0, 8)
	if len(page.Events) != 1 || page.Events[0].Event.DefinitionPath != n.Path {
		t.Fatal("事件与图不对应")
	}
	task.Graph.Nodes[0].Path = "改写"
	if again := s.Snapshot("real-graph"); again.Graph.Nodes[0].Path != n.Path {
		t.Fatal("外部写入污染冻结图")
	}
}

// TestGraphBoundaries 职责：验证小图协议、同名不同参数以及大图拒绝。使用：模拟自定义调用。
// 边界：无重复字段可共享时不得吞掉大参数，小预算不因使用模板自动放宽。
func TestGraphBoundaries(t *testing.T) {
	n := workflow.NodeDescription{ID: "a", Path: "A", Source: "src", Type: "tool", Relation: "entry", Parameters: json.RawMessage(`{"k":1}`), ParameterSources: map[string]string{"k": "with"}}
	g := workflow.PlanDescription{ID: "plan", Fingerprint: "owner", Nodes: []workflow.NodeDescription{n}}
	one, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	got, err := marshalGraph(g)
	if err != nil || string(one) != string(got) {
		t.Fatal("直接传输范围内改变原格式")
	}
	for i := 0; i < 5; i++ {
		m := n
		switch i {
		case 0:
			m.Parameters = json.RawMessage(`{"k":2}`)
		case 1:
			m.ParametersTruncated = true
		case 2:
			m.ParameterSources = map[string]string{"k": "default"}
		case 3:
			m.ParameterSchema = json.RawMessage(`{"type":"number"}`)
		case 4:
			m.Control = json.RawMessage(`{"parallel":2}`)
		}
		if sameDefinition(&m, &n) {
			t.Fatal("误共享不同定义", i)
		}
	}
	s, err := New(Limits{MaxGraphBytes: 10})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if w, e := s.Start("limit", g); w != nil || e == nil {
		t.Fatal("绕过单图限制")
	}
	g.Nodes[0].ID = strings.Repeat("X", directGraphLimit)
	if d := Describe(g, nil); d.Code != "capacity" || d.Graph != nil {
		t.Fatal("未整体拒绝过大的图")
	}
}

// TestFrozenGraphAccounting 职责：校验完全相同图的共享和最后一次释放。使用：交错直接启动、预留、事件和淘汰。
// 边界：仅指纹相同而图不同必须分别计费，写入方修改原图不能影响任一任务。
func TestFrozenGraphAccounting(t *testing.T) {
	s := new(Store)
	defer s.Close()
	graph := workflow.PlanDescription{ID: "run", Fingerprint: "unchanged", Nodes: []workflow.NodeDescription{{ID: "one", Path: "path", Type: "tool", Relation: "entry", Source: "here"}}}
	first, err := s.Start("one", graph)
	if err != nil {
		t.Fatal(err)
	}
	raw := len(first.entry.graph)
	second, err := s.Reserve("two")
	if err != nil {
		t.Fatal(err)
	}
	if err = second.BindPlan(graph); err != nil {
		t.Fatal(err)
	}
	if s.bytes != raw || first.entry.bytes != raw || second.entry.bytes != raw || &first.entry.graph[0] != &second.entry.graph[0] {
		t.Fatal("完全相同的冻结图未共享，或未计入单任务上限")
	}
	graph.Nodes[0].ID = "two"
	third, err := s.Start("three", graph)
	if err != nil {
		t.Fatal(err)
	}
	if s.bytes != raw*2 || s.Snapshot("one").Graph.Nodes[0].ID != "one" || s.Snapshot("three").Graph.Nodes[0].ID != "two" {
		t.Fatal("相同指纹的不同内容错误共享")
	}
	for _, w := range []*Writer{first, second, third} {
		if err = w.Append(workflow.ExecutionEvent{Sequence: 1, DefinitionPath: "path", Path: "example", Type: "tool", Status: "started"}); err != nil {
			t.Fatal(err)
		}
		if err = w.Finish("succeeded", "OK", ""); err != nil {
			t.Fatal(err)
		}
	}
	if s.bytes != first.entry.bytes+second.entry.bytes+third.entry.bytes-raw {
		t.Fatal("共享图与独立事件计费错误")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remove("one")
	if s.bytes != second.entry.bytes+third.entry.bytes {
		t.Fatal("移除第一位使用者提前释放图")
	}
	s.remove("two")
	if s.bytes != third.entry.bytes {
		t.Fatal("最后一位使用者未释放图")
	}
	s.remove("three")
	if s.bytes != 0 {
		t.Fatal("日志字节未清零")
	}
}
