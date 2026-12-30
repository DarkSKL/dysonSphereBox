package agent

// 文件职责：验证长期目标、阶段计划及世界绑定在重启与切档时的行为。
// 使用：后端游戏助手集成测试；边界：临时 SQLite、本地模型模拟和可控世界观测，不访问真实存档。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/gamebridge"
	agentModel "DysonSphereBox/model/agent"
)

// TestGameGoalRecovery 职责：覆盖计划保存、实际进档绑定、切档核对及目标恢复；使用：P5 回归；边界：模型只生成计划，不执行游戏动作。
func TestGameGoalRecovery(t *testing.T) {
	db := setupAgentSessionDB(t)
	group := &ServiceGroup{}
	group.RegisterServices()
	tool, game := &group.AgentService, &group.GameAssistantService
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []llm.Message         `json:"messages"`
			Tools    []llm.ToolDefEnvelope `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		last := input.Messages[len(input.Messages)-1]
		reply := llm.Message{Role: "assistant"}
		if last.Role == "user" {
			reply.ToolCalls = []llm.ToolCall{{ID: "plan-1", Type: "function", Function: llm.ToolCallFunction{Name: planToolName, Arguments: `{"stages":[{"id":"A","title":"准备原料","objective":"采集铁矿","dependsOn":[],"criteria":["背包有100铁矿"]},{"id":"B","title":"建立冶炼","objective":"建立铁板生产线","dependsOn":["A"],"criteria":["实际产量稳定"]}]}`}}}
		} else if last.ToolCallID == "plan-1" && strings.Contains(last.Content, "saved") {
			reply.Content = "阶段计划已保存，等待实际执行"
		} else {
			t.Errorf("unexpected planning reply: %+v", last)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": reply}}})
	}))
	defer server.Close()
	defer group.Shutdown()
	if _, err := tool.SaveSettings(SaveSettingsRequest{Provider: "custom", BaseURL: server.URL, Model: "test"}); err != nil {
		t.Fatal(err)
	}
	worldID := "first-save"
	tick := "100"
	game.observeWorld = func(context.Context) (gamebridge.WorldObservation, error) {
		return gamebridge.WorldObservation{SessionID: worldID, Phase: "running", Mode: "single", Tick: tick, ObservedAt: time.Now().UnixMilli(), Inventory: map[string]any{"count": 20}}, nil
	}
	if err := game.SendMessage("建立铁板生产线"); err != nil {
		t.Fatal(err)
	}
	waitForAssistant(t, func() bool { return !game.GetSnapshot().Running })
	first := game.GetSnapshot()
	if first.Goal.PlanVersion != 1 || len(first.Goal.Stages) != 2 || first.Goal.Objective != "建立铁板生产线" || first.PersistenceError != "" {
		t.Fatalf("目标计划未保存：%+v", first)
	}
	if err := game.RefreshWorld(); err != nil {
		t.Fatal(err)
	}
	if err := game.BindCurrentWorld(); err != nil {
		t.Fatal(err)
	}
	bound := game.GetSnapshot()
	if bound.Goal.BoundSessionID != worldID || bound.World.Status != "ready" || !bound.Goal.NeedsReview {
		t.Fatalf("绑定错误：%+v", bound)
	}
	tick = "99"
	if err := game.RefreshWorld(); err == nil || game.GetSnapshot().World.Status != "unavailable" {
		t.Fatal("同一会话时钟回退未拦截")
	}
	tick = "101"
	if err := game.RefreshWorld(); err != nil {
		t.Fatal(err)
	}
	if err := game.SendMessage("重新核对计划"); err != nil {
		t.Fatal(err)
	}
	waitForAssistant(t, func() bool { return !game.GetSnapshot().Running })
	revised := game.GetSnapshot()
	if revised.Goal.PlanVersion != 2 || revised.Goal.NeedsReview {
		t.Fatalf("计划复核失败：%+v", revised)
	}
	worldID = "another-save"
	if err := game.RefreshWorld(); err != nil {
		t.Fatal(err)
	}
	changed := game.GetSnapshot()
	if changed.Goal.BoundSessionID != "first-save" || changed.World.SessionID != worldID || !changed.World.NeedsReview {
		t.Fatalf("切档未阻止旧绑定：%+v", changed)
	}
	game.mu.Lock()
	contextInput := game.planningContextLocked()
	game.mu.Unlock()
	if strings.Contains(contextInput, "currentObservation") {
		t.Fatal("新进档混入旧目标事实")
	}
	if err := db.Model(&agentModel.GameGoal{}).Where("id = ?", first.ID).Update("status", "thinking").Error; err != nil {
		t.Fatal(err)
	}
	restarted := &ServiceGroup{}
	restarted.RegisterServices()
	defer restarted.Shutdown()
	restored := restarted.GameAssistantService.GetSnapshot()
	if restored.ID != first.ID || restored.Goal.PlanVersion != 2 || restored.World.Status != "unknown" || !restored.Goal.NeedsReview || restored.Running || restored.Status != "interrupted" || len(restored.Messages) != 4 {
		t.Fatalf("重启恢复失败：%+v", restored)
	}
	if err := restarted.GameAssistantService.ResetConversation(); err != nil {
		t.Fatal(err)
	}
	goals, err := restarted.GameAssistantService.ListGoals()
	if err != nil || len(goals) != 1 || goals[0].Active {
		t.Fatalf("归档历史错误：%+v %v", goals, err)
	}
	if err := restarted.GameAssistantService.OpenGoal(first.ID); err != nil {
		t.Fatal(err)
	}
	if reopened := restarted.GameAssistantService.GetSnapshot(); reopened.ID != first.ID || len(reopened.Messages) != 4 {
		t.Fatal("无法恢复历史目标")
	}
	if err := db.Create(&agentModel.GameGoal{ID: "other-owner-goal", Owner: "other", Active: true, Objective: "其他玩家目标", Status: "idle"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.GameAssistantService.ListGoals(); err != nil {
		t.Fatal(err)
	}
	if err := restarted.GameAssistantService.OpenGoal("other-owner-goal"); err == nil {
		t.Fatal("跨玩家目标访问被接受")
	}
	if len(tool.ListSessions()) != 0 {
		t.Fatal("游戏目标进入普通工具助手会话")
	}
}

// TestGameGoalStageValidation 职责：拒绝循环与缺失依赖；使用：防止模型保存不可执行的阶段 DAG；边界：仅验证计划结构。
func TestGameGoalStageValidation(t *testing.T) {
	g := &GameAssistantService{}
	stages := []GoalStage{{ID: "a", Title: "A", Objective: "A", Criteria: []string{"A"}, DependsOn: []string{"b"}}, {ID: "b", Title: "B", Objective: "B", Criteria: []string{"B"}, DependsOn: []string{"a"}}}
	if err := g.validateGoalStages(stages); err == nil {
		t.Fatal("循环依赖未拒绝")
	}
	stages[1].DependsOn = []string{"missing"}
	if err := g.validateGoalStages(stages); err == nil {
		t.Fatal("缺失依赖未拒绝")
	}
}
