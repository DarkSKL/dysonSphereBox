package logging

// 文件职责：验证提问聚合和原始日志查询。使用：运行日志包测试。边界：仅使用内存数据库与模拟事件。

import (
	"DysonSphereBox/helper/system"
	model "DysonSphereBox/model/system"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// TestQuestionOverview 职责：覆盖跨页提问、子事件定位和降级查询；使用：模拟同一会话多次提问；边界：不启动实际索引任务。
func TestQuestionOverview(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := db.AutoMigrate(&model.LogEntry{}); err != nil {
		t.Fatal(err)
	}
	previous := active
	active = &Index{}
	defer func() { active = previous }()
	var rows []model.LogEntry
	add := func(id, namespace, op, level string) {
		rows = append(rows, model.LogEntry{ID: id, Namespace: namespace, OperationID: op,
			SessionID: "same", Action: id, Level: level, Data: []byte(`{"agentSessionId":"chat"}`),
			EventTime: time.Unix(1700000000+int64(len(rows)), 0).UTC()})
	}
	add("first", question, "a", "Info")
	for i := range 201 {
		add(fmt.Sprint(i), "agent.llm.request", "a", "Info")
	}
	add("hit1", "agent.mcp.toolResult", "a", "Error")
	add("hit2", "agent.mcp.toolResult", "a", "Error")
	add("normal", "system.example", "a", "Info")
	add("second", question, "b", "Info")
	add("orphan", "agent.mcp.toolResult", "c", "Info")
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	list := func(q system.LogQuery) system.LogListResult {
		t.Helper()
		page, err := List(db, q)
		if err != nil || page.Warning != "" {
			t.Fatalf("查询失败：%v %s", err, page.Warning)
		}
		return page
	}
	for i, id := range []string{"second", "normal", "first"} {
		page := list(system.LogQuery{GroupAgent: true, Page: i + 1, PageSize: 1})
		if page.Total != 3 || len(page.Items) != 1 || page.Items[0].ID != id {
			t.Fatalf("分页错误：%+v", page)
		}
		if id == "first" && page.Groups[id].MatchID != id {
			t.Fatal("默认应选中提问")
		}
	}
	q := system.LogQuery{GroupAgent: true, Levels: []string{"Error"}, Keyword: "hit"}
	page := list(q)
	want := system.LogGroup{Count: 204, MatchID: "hit1"}
	if page.Total != 1 || page.Groups["first"] != want {
		t.Fatalf("子事件定位错误：%+v", page)
	}
	slices.Reverse(rows)
	items, groups := filterEntries(system.ToLogEntries(rows), q)
	if len(items) != 1 || items[0].ID != "first" || groups["a"] != want {
		t.Fatal("文件降级分组与数据库不一致")
	}
	raw := system.LogQuery{OperationID: "a", Namespaces: []string{"agent"}, PageSize: 200}
	head := list(raw)
	raw.Page, raw.To = 2, head.Items[0].Time
	tail := list(raw)
	if head.Total != 204 || len(head.Items) != 200 || len(tail.Items) != 4 || tail.Items[3].ID != "first" || head.Groups != nil {
		t.Fatal("原始时间轴跨页查询不完整")
	}
}
