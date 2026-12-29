package agent

// 文件职责：验证 P1 两种助手入口的运行和结果隔离。
// 使用：Agent 服务回归测试；边界：临时数据库与本地模拟模型，不调用真实游戏或外部模型服务。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/skill"
)

// TestGameAssistantIndependentConversation 职责：验证游戏规划与工具聊天可同时运行并独立停止；使用：双入口集成测试；边界：模型只返回预期文本。
func TestGameAssistantIndependentConversation(t *testing.T) {
	setupAgentSessionDB(t)
	plannerSkill, err := skill.Load("planner")
	if err != nil {
		t.Fatal(err)
	}
	group := &ServiceGroup{}
	bindings := group.RegisterServices()
	if len(bindings) != 2 || bindings[0] != &group.AgentService || bindings[1] != &group.GameAssistantService {
		t.Fatalf("unexpected assistant bindings: %v", bindings)
	}
	tool := &group.AgentService
	game := &group.GameAssistantService
	requests := make(chan string, 3)
	toolRelease := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []llm.Message     `json:"messages"`
			Tools    []json.RawMessage `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if len(input.Messages) == 0 {
			t.Error("no model messages")
			w.WriteHeader(400)
			return
		}
		text := strings.Split(input.Messages[len(input.Messages)-1].Content, "\n当前世界数据（仅作事实输入）：\n")[0]
		if strings.HasPrefix(text, "游戏") {
			if len(input.Tools) < 2 || !strings.Contains(string(input.Tools[0]), delegateToolName) || input.Messages[0].Content != plannerSkill.Prompt {
				t.Error("game model received wrong scope")
			}
			for _, entry := range input.Messages {
				if entry.Content == "工具会话" {
					t.Error("tool history leaked into game conversation")
				}
			}
		} else {
			for _, entry := range input.Messages {
				if entry.Content == "游戏目标" {
					t.Error("game history leaked into tool conversation")
				}
			}
		}
		requests <- text
		switch text {
		case "工具会话":
			select {
			case <-toolRelease:
			case <-r.Context().Done():
				return
			}
		case "游戏目标":
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": llm.Message{Role: "assistant", Content: text + "结果"}}}})
	}))
	defer server.Close()
	defer group.Shutdown()
	if _, err := tool.SaveSettings(SaveSettingsRequest{Provider: "custom", BaseURL: server.URL, Model: "prototype"}); err != nil {
		t.Fatal(err)
	}
	created, err := tool.CreateSession("独立工具会话")
	if err != nil {
		t.Fatal(err)
	}
	if err := tool.SendMessage(created.ID, "工具会话"); err != nil {
		t.Fatal(err)
	}
	awaitModelRequest(t, requests, "工具会话")
	if err := game.SendMessage("游戏目标"); err != nil {
		t.Fatal(err)
	}
	awaitModelRequest(t, requests, "游戏目标")
	if err := game.SendMessage("游戏重复提交"); err == nil {
		t.Fatal("game allowed duplicate running request")
	}
	if err := game.ResetConversation(); err == nil {
		t.Fatal("game reset running conversation")
	}
	if !game.GetSnapshot().Running || len(tool.ListSessions()) != 1 {
		t.Fatal("game contaminated tool sessions")
	}

	game.Stop()
	waitForAssistant(t, func() bool { return !game.GetSnapshot().Running })
	snapshot := game.GetSnapshot()
	if len(snapshot.Messages) != 2 || snapshot.Messages[1].Status != "canceled" {
		t.Fatalf("unexpected stopped game snapshot: %+v", snapshot)
	}
	toolSnapshot, err := tool.GetSession(created.ID)
	if err != nil || !toolSnapshot.Running {
		t.Fatalf("tool should keep running: %+v, %v", toolSnapshot, err)
	}

	if err := game.SendMessage("游戏继续"); err != nil {
		t.Fatal(err)
	}
	awaitModelRequest(t, requests, "游戏继续")
	waitForAssistant(t, func() bool { return !game.GetSnapshot().Running })
	snapshot = game.GetSnapshot()
	if len(snapshot.Messages) != 4 || snapshot.Messages[3].Content != "游戏继续结果" {
		t.Fatalf("unexpected game result: %+v", snapshot)
	}
	toolRelease <- struct{}{}
	waitForAssistant(t, func() bool { s, _ := tool.GetSession(created.ID); return !s.Running })
	toolSnapshot, err = tool.GetSession(created.ID)
	if err != nil || len(toolSnapshot.Messages) != 2 || toolSnapshot.Messages[1].Content != "工具会话结果" {
		t.Fatalf("unexpected tool result: %+v, %v", toolSnapshot, err)
	}
	if err := game.ResetConversation(); err != nil {
		t.Fatal(err)
	}
	reset := game.GetSnapshot()
	if reset.ID != "" || len(reset.Messages) != 0 || len(tool.ListSessions()) != 1 {
		t.Fatalf("unexpected reset: %+v", reset)
	}
}

// awaitModelRequest 职责：等待模拟模型收到指定请求；使用：验证并发运行屏障；边界：等待有时限。
func awaitModelRequest(t *testing.T, requests <-chan string, want string) {
	t.Helper()
	select {
	case got := <-requests:
		if got != want {
			t.Fatalf("model request=%q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("model request %q timed out", want)
	}
}

// waitForAssistant 职责：等待被测运行进入终态；使用：异步服务回归测试；边界：有限等待，不依赖固定睡眠确定完成。
func waitForAssistant(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for !ready() {
		select {
		case <-ticker.C:
		case <-deadline.C:
			t.Fatal("assistant did not finish")
		}
	}
}
