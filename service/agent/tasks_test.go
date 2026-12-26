package agent

import (
	"strings"
	"testing"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	agentMCP "DysonSphereBox/helper/agent/mcp"
)

func TestBlueprintTaskStoreTerminalSnapshotAndRetrySave(t *testing.T) {
	var store blueprintTaskStore
	store.add(&blueprintTask{ID: "task-1", Status: agentConstant.TaskRunning, Message: "生成中"})

	if !store.update("task-1", func(task *blueprintTask) {
		task.Status = agentConstant.TaskSaving
		task.Message = "保存中"
	}) {
		t.Fatal("update to saving failed")
	}
	if !store.update("task-1", func(task *blueprintTask) {
		task.Status = agentConstant.TaskFailed
		task.Message = "生成失败"
	}) {
		t.Fatal("update to failed failed")
	}
	task, ok := store.get("task-1")
	if !ok {
		t.Fatal("task missing")
	}
	detailed := task.toTaskDetailed()
	if detailed.Status != agentMCP.TaskCompleted || !detailed.ResultIsError {
		t.Fatalf("business failure mapped to %+v, want completed+isError", detailed)
	}
	if !strings.Contains(detailed.ResultText, "生成失败") || strings.Contains(detailed.ResultText, "Blueprint") {
		t.Fatalf("unexpected result summary: %s", detailed.ResultText)
	}
	if _, changed := store.claimNotification("task-1"); !changed {
		t.Fatal("terminal notification was not claimed")
	}
	if _, changed := store.claimNotification("task-1"); changed {
		t.Fatal("terminal notification was claimed twice")
	}

	// A different task reaches terminal with a save error, then save retry succeeds.
	store.add(&blueprintTask{ID: "task-2", Status: agentConstant.TaskSaving, Message: "保存中"})
	if _, recorded := store.recordSave("task-2", "", "磁盘已满", "name", ""); !recorded {
		t.Fatal("recordSave failure not recorded")
	}
	term, ok := store.get("task-2")
	if !ok {
		t.Fatal("task-2 missing")
	}
	before := term.toTaskDetailed()
	if before.Status != agentMCP.TaskCompleted || !before.ResultIsError {
		t.Fatalf("save failure mapped to %+v", before)
	}
	if _, changed := store.claimNotification("task-2"); !changed {
		t.Fatal("terminal save failure notification not claimed")
	}
	if _, recorded := store.recordSave("task-2", "item-1", "", "name", ""); !recorded {
		t.Fatal("recordSave retry not recorded")
	}
	updated, _ := store.get("task-2")
	after := updated.toTaskDetailed()
	if after.Status != before.Status || after.ResultText != before.ResultText || after.ResultIsError != before.ResultIsError {
		t.Fatalf("MCP terminal snapshot changed after save retry: before=%+v after=%+v", before, after)
	}
	if !updated.Saved || updated.BlueprintItemID != "item-1" || updated.SaveError != "" {
		t.Fatalf("save retry did not update internal card fields: %+v", updated)
	}
	if _, changed := store.claimNotification("task-2"); changed {
		t.Fatal("terminal save retry triggered another notification")
	}
}

func TestBlueprintTaskStoreRevisionCancelAndExpiry(t *testing.T) {
	var store blueprintTaskStore
	store.add(&blueprintTask{ID: "task-a", Status: agentConstant.TaskRunning, Message: "生成中"})
	first, changed := store.claimNotification("task-a")
	if !changed || first.Revision < 1 {
		t.Fatalf("initial claim failed: %+v changed=%v", first, changed)
	}
	if _, changed := store.claimNotification("task-a"); changed {
		t.Fatal("same revision notified twice")
	}
	if !store.update("task-a", func(task *blueprintTask) { task.Message = "阶段进度" }) {
		t.Fatal("progress update failed")
	}
	second, changed := store.claimNotification("task-a")
	if !changed || second.Revision <= first.Revision {
		t.Fatalf("revision did not advance: first=%+v second=%+v", first, second)
	}

	if _, changed := store.cancel("task-a"); !changed {
		t.Fatal("active cancel not changed")
	}
	canceled, changed := store.claimNotification("task-a")
	if !changed || canceled.toTaskDetailed().Status != agentMCP.TaskCancelled {
		t.Fatalf("cancel notification unexpected: %+v changed=%v", canceled.toTaskDetailed(), changed)
	}

	store.add(&blueprintTask{ID: "task-b", Status: agentConstant.TaskRunning, Message: "生成中"})
	store.mu.Lock()
	expiredAt := time.Now().Add(-time.Duration(agentConstant.BlueprintTaskTTLSeconds+1) * time.Second).UnixMilli()
	store.tasks["task-b"].UpdatedAt = expiredAt
	store.tasks["task-b"].CreatedAt = expiredAt
	store.mu.Unlock()
	if _, ok := store.get("task-b"); ok {
		t.Fatal("expired task still returned")
	}
	retired := store.takeRetired()
	if len(retired) != 1 || retired[0].ID != "task-b" {
		t.Fatalf("unexpected retired tasks: %+v", retired)
	}
	expired := retired[0]
	if expired.Message != "任务已过期" || !expired.Canceled || expired.toTaskDetailed().Status != agentMCP.TaskCancelled {
		t.Fatalf("expired task not marked cancelled: %+v", expired.toTaskDetailed())
	}
}

func TestBlueprintTaskStoreEvictionRetiresOldest(t *testing.T) {
	var store blueprintTaskStore
	for i := 0; i < agentConstant.MaxBlueprintTasks; i++ {
		store.add(&blueprintTask{ID: "task-" + string(rune('a'+i)), Status: agentConstant.TaskRunning, Message: "生成中"})
	}
	store.add(&blueprintTask{ID: "task-new", Status: agentConstant.TaskRunning, Message: "生成中"})
	if _, ok := store.get("task-a"); ok {
		t.Fatal("oldest task was not evicted")
	}
	retired := store.takeRetired()
	if len(retired) != 1 || retired[0].ID != "task-a" || retired[0].toTaskDetailed().Status != agentMCP.TaskCancelled {
		t.Fatalf("unexpected eviction retirement: %+v", retired)
	}
}
