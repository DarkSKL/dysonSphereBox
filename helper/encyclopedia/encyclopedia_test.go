package encyclopedia

// 文件职责：验证离线图鉴嵌入数据可加载、检索、详情关联与科技说明匹配。
// 使用：go test ./helper/encyclopedia；边界：只测试嵌入静态数据，不访问数据库、网络或游戏文件。

import "testing"

// TestSearchAndGet 职责：验证图鉴关键词检索与详情关联名称解析。
// 使用：回归嵌入分片加载与 kind:id 索引；边界：只断言稳定条目 item:iron-ingot。
func TestSearchAndGet(t *testing.T) {
	result, err := Search("铁块", "item", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) == 0 || result.Items[0].Key != "item:iron-ingot" {
		t.Fatalf("expected item:iron-ingot first, got %+v", result.Items)
	}
	detail, err := Get("item:iron-ingot")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Name.Zh != "铁块" {
		t.Fatalf("unexpected name: %q", detail.Name.Zh)
	}
	if len(detail.Relations) == 0 || detail.Relations[0].TargetName == "" {
		t.Fatalf("expected resolved relation target names, got %+v", detail.Relations)
	}
	if _, err := Get("item:missing-item"); err == nil {
		t.Fatal("expected missing entry error")
	}
}

// TestTechnologyNote 职责：验证独立科技说明与分级效果按末尾等级匹配。
// 使用：回归 technology-notes.json 解析；边界：越界等级不套用相邻等级。
func TestTechnologyNote(t *testing.T) {
	data, err := loadDataset()
	if err != nil {
		t.Fatal(err)
	}
	note, ok := data.technologyNote("communication-control-2")
	if !ok || note.Effect == "" || note.Description == "" {
		t.Fatalf("expected level 2 note, got %+v ok=%v", note, ok)
	}
	if _, ok := data.technologyNote("communication-control-99"); ok {
		t.Fatal("out-of-range upgrade level should not resolve")
	}
	detail, err := Get("technology:communication-control-2")
	if err != nil {
		t.Fatal(err)
	}
	if detail.TechnologyNote == nil {
		t.Fatal("expected technology note in detail")
	}
}

// TestSearchAchievements 职责：验证成就关键词与分组筛选及关联条目解析。
// 使用：回归 achievements.json 加载与工具摘要；边界：不读取玩家进度。
func TestSearchAchievements(t *testing.T) {
	result, err := SearchAchievements("要致富", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || result.Items[0].ID != 1 {
		t.Fatalf("expected achievement 1, got %+v", result.Items)
	}
	if len(result.Items[0].Related) == 0 || result.Items[0].Related[0].Name == "" {
		t.Fatalf("expected resolved related entry, got %+v", result.Items[0].Related)
	}
	if len(result.Groups) == 0 {
		t.Fatal("expected achievement groups")
	}
	if _, err := SearchAchievements("", "unknown", 10); err == nil {
		t.Fatal("expected unknown group error")
	}
}
