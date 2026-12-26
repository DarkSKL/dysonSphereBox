package encyclopedia

// 文件职责：验证离线图鉴 schema v2 嵌入数据可加载、检索、详情字段与成就匹配。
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

// TestTechnologyDetail 职责：验证科技条目直接提供说明、效果与研究等级参数。
// 使用：回归 schema v2 的 effect/research 字段；边界：不存在的条目或等级返回错误。
func TestTechnologyDetail(t *testing.T) {
	detail, err := Get("technology:communication-control-2")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Description == "" || detail.Effect == "" || detail.Research == nil {
		t.Fatalf("expected technology description, effect and research, got %+v", detail)
	}
	if detail.Research.Level != 2 || detail.Research.MaxLevel != 2 {
		t.Fatalf("unexpected research levels: %+v", detail.Research)
	}
	if _, err := Get("technology:communication-control-99"); err == nil {
		t.Fatal("expected missing technology level error")
	}
	recipe, err := Get("recipe:deuterium-fractionation")
	if err != nil {
		t.Fatal(err)
	}
	if recipe.Probability == nil || *recipe.Probability != 0.01 {
		t.Fatalf("expected recipe probability 0.01, got %+v", recipe.Probability)
	}
}

// TestSearchAchievements 职责：验证成就关键词与分组筛选及关联条目解析。
// 使用：回归 achievements.json 数组结构与工具摘要；边界：不读取平台进度。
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
	if len(result.Groups) != 8 {
		t.Fatalf("expected 8 achievement groups, got %+v", result.Groups)
	}
	if _, err := SearchAchievements("", "unknown", 10); err == nil {
		t.Fatal("expected unknown group error")
	}
}
