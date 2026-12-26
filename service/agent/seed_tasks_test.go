package agent

// 文件职责：覆盖种子任务存储生命周期、参数校验和 MCP 任务视图基本契约。
// 使用：go test ./service/agent；边界：不访问前端 Worker 或 Wails 运行时。

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agentConstant "DysonSphereBox/constant/agent"
)

func TestSeedTaskStoreLifecycle(t *testing.T) {
	store := &seedTaskStore{}
	canceled := false
	store.add(&seedTask{
		ID: "seed_1", Kind: agentConstant.SeedTaskKindSearch, Status: agentConstant.TaskQueued,
		Message: "queued", Progress: seedTaskProgress{StartSeed: "00000000", EndSeed: "1000000", Total: 64},
		cancel: func() { canceled = true },
	})
	if !store.update("seed_1", func(task *seedTask) {
		task.Status = agentConstant.TaskRunning
		task.Message = "running"
	}) {
		t.Fatal("update running failed")
	}
	if !store.complete("seed_1", json.RawMessage(`{"summary":"ok","candidates":[]}`), "ok", "完成", nil) {
		t.Fatal("complete failed")
	}
	task, ok := store.get("seed_1")
	if !ok || task.Status != agentConstant.TaskSucceeded || task.Summary != "ok" {
		t.Fatalf("unexpected task: %+v", task)
	}
	view := task.taskView()
	if view["result"] == nil || view["summary"] != "ok" {
		t.Fatalf("task view lacks result or summary: %+v", view)
	}
	detailed := task.toTaskDetailed()
	if detailed.Status != "completed" || detailed.ResultText == "" || detailed.ResultIsError {
		t.Fatalf("unexpected detailed task: %+v", detailed)
	}
	if _, changed := store.cancel("seed_1"); changed {
		t.Fatal("completed task should not change on cancel")
	}
	if canceled {
		t.Fatal("completed task cancel func should not run")
	}
}

func TestSeedTaskCancelTerminalAndCancelFunc(t *testing.T) {
	store := &seedTaskStore{}
	canceled := false
	store.add(&seedTask{
		ID: "seed_2", Kind: agentConstant.SeedTaskKindQuery, Status: agentConstant.TaskRunning,
		Message: "running", cancel: func() { canceled = true },
	})
	if _, changed := store.cancel("seed_2"); !changed || !canceled {
		t.Fatal("cancel should mark task canceled and call cancel func")
	}
	task, _ := store.get("seed_2")
	if task.Status != agentConstant.TaskCanceled || task.toTaskDetailed().Status != "cancelled" {
		t.Fatalf("unexpected canceled task: %+v", task)
	}
}

// TestSeedSearchCancelReturnsPartialResult 验证取消工具等待结果，且查询与通知复用同一终态快照。
// 使用：覆盖区间搜索的两阶段取消；边界：模拟前端回包，不启动 Worker。
func TestSeedSearchCancelReturnsPartialResult(t *testing.T) {
	service := &AgentService{}
	done := make(chan struct{})
	result := json.RawMessage(`{"candidates":[{"seed":"00000005","matchedStars":[{"starNumber":1}]}]}`)
	progress := seedTaskProgress{Queried: 6, Total: 100, MatchedSeedCount: 1, RetainedHitCount: 1}
	service.seedTasks.add(&seedTask{
		ID: "seed_search", Kind: agentConstant.SeedTaskKindSearch, Status: agentConstant.TaskRunning,
		done: done,
		cancel: func() {
			task, _ := service.seedTasks.get("seed_search")
			if task.terminal() {
				t.Fatal("搜索结果尚未回传，不能先发布终态")
			}
			if !service.seedTasks.complete("seed_search", result, "部分结果", "完成", &progress) {
				t.Fatal("取消后仍应接收部分结果")
			}
			close(done)
		},
	})
	args := json.RawMessage(`{"taskId":"seed_search"}`)
	for _, call := range []func(context.Context, json.RawMessage) (any, error){
		service.toolCancelSeedTask, service.toolGetSeedTask, service.toolCancelSeedTask,
	} {
		response, err := call(context.Background(), args)
		if err != nil {
			t.Fatal(err)
		}
		view := response.(map[string]any)
		if view["status"] != agentConstant.TaskCanceled || view["result"] == nil ||
			view["progress"].(seedTaskProgress).MatchedSeedCount != 1 {
			t.Fatalf("取消结果或进度缺失：%+v", view)
		}
	}
	task, _ := service.seedTasks.get("seed_search")
	if content := taskNotificationContent(task.toTaskDetailed()); !strings.Contains(content, `"matchedStars"`) {
		t.Fatalf("终态通知缺少候选结果：%s", content)
	}
}

func TestSeedArgumentValidation(t *testing.T) {
	if value, code, err := parseSeedCode("1", "seed"); err != nil || value != 1 || code != "00000001" {
		t.Fatalf("parseSeedCode(1) = %d %q %v", value, code, err)
	}
	if _, _, err := parseSeedCode("100000000", "seed"); err == nil {
		t.Fatal("9 digits should fail")
	}
	if _, _, err := parseSeedCode("-1", "seed"); err == nil {
		t.Fatal("negative should fail")
	}
	if _, err := normalizeSeedParams(seedParamsArg{}); err != nil {
		t.Fatalf("default params should be valid: %v", err)
	}
	if _, err := normalizeSeedParams(seedParamsArg{StarCount: 65}); err == nil {
		t.Fatal("starCount 65 should fail")
	}
	if _, err := normalizeSeedPlanetFilter(nil, []string{"planets"}); err == nil {
		t.Fatal("planet include without filter should fail")
	}
	if filter, err := normalizeSeedPlanetFilter(&seedPlanetFilterArg{All: true}, []string{"planets"}); err != nil || filter == nil {
		t.Fatalf("explicit all filter should pass: %v", err)
	}
	if _, err := normalizeSeedPlanetFilter(&seedPlanetFilterArg{All: true, Types: []string{"Ocean"}}, []string{"planets"}); err == nil {
		t.Fatal("all with other filters should fail")
	}
}

func TestSeedRuleRejectsEmptyAndInvalidRules(t *testing.T) {
	for _, raw := range []string{
		`{}`,
		`{"type":""}`,
		`{"type":"And","rules":[]}`,
		`{"type":"And","rules":[{}]}`,
		`{"type":"Or","rules":[{"type":"Birth"},{"type":"And","rules":[]}]}`,
		`{"type":"StarType","starType":[]}`,
		`{"type":"StarType","starType":["Unknown"]}`,
		`{"type":"AverageVeinAmount","vein":"Oil","condition":{}}`,
		`{"type":"HiveCount"}`,
		`{"type":"HiveCount","initial":true,"condition":{"type":"Eq","value":0.5}}`,
		`{"type":"VeinAmount","vein":"Mag","condition":{"type":"Gte","value":1}}`,
		`{"type":"ThemeId","themeIds":[16],"negate":"true"}`,
		`{"type":"And","rules":[{"type":"Birth"}],"extra":true}`,
	} {
		if _, err := validateSeedRuleRaw(json.RawMessage(raw), "rule"); err == nil {
			t.Fatalf("expected rule rejection: %s", raw)
		}
	}
	for _, raw := range []string{
		`{"type":"Birth"}`,
		`{"type":"StarType","starType":["GiantStar"]}`,
		`{"type":"AverageVeinAmount","vein":"Oil","condition":{"type":"Gte","value":1}}`,
		`{"type":"VeinAmount","vein":"Mag","useActual":true,"condition":{"type":"Gte","value":1}}`,
		`{"type":"HiveCount","initial":false,"condition":{"type":"Between","value":[0,3]}}`,
		`{"type":"ThemeId","themeIds":[16],"negate":true}`,
		`{"type":"And","rules":[{"type":"Birth"},{"type":"Or","rules":[{"type":"StarType","starType":["GiantStar"]},{"type":"ThemeId","themeIds":[1,2]}]}]}`,
	} {
		if _, err := validateSeedRuleRaw(json.RawMessage(raw), "rule"); err != nil {
			t.Fatalf("expected valid rule: %s: %v", raw, err)
		}
	}
}

func TestSeedRuleSupportsCompositeAndDistanceRules(t *testing.T) {
	valid := []string{
		`{"type":"SpectrDistance","spectr":"O","countCondition":{"type":"Gte","value":1},"distanceCondition":{"type":"Lte","value":4}}`,
		`{"type":"And","rules":[{"type":"SpectrDistance","spectr":"O","countCondition":{"type":"Gte","value":1},"distanceCondition":{"type":"Lte","value":4}},{"type":"Luminosity","condition":{"type":"Gte","value":1.5}}]}`,
		`{"type":"Composite","rule":{"type":"TidalLockCount","condition":{"type":"Gte","value":1}},"condition":{"type":"Gte","value":2}}`,
		`{"type":"CompositeAnd","rules":[{"type":"Composite","rule":{"type":"Spectr","spectr":["O"]},"condition":{"type":"Gte","value":2}},{"type":"Composite","rule":{"type":"Birth"},"condition":{"type":"Eq","value":1}}]}`,
		`{"type":"CompositeOr","rules":[{"type":"Composite","rule":{"type":"Spectr","spectr":["O"]},"condition":{"type":"Lte","value":0}},{"type":"Composite","rule":{"type":"Birth"},"condition":{"type":"Gte","value":1}}]}`,
		`{"type":"CompositeAnd","rules":[{"type":"CompositeOr","rules":[{"type":"Composite","rule":{"type":"And","rules":[{"type":"Or","rules":[{"type":"Spectr","spectr":["O"]},{"type":"Spectr","spectr":["B"]}]},{"type":"Luminosity","condition":{"type":"Gte","value":2}}]},"condition":{"type":"Gte","value":2}},{"type":"Composite","rule":{"type":"HiveCount","initial":true,"condition":{"type":"Gte","value":1}},"condition":{"type":"Gte","value":1}}]},{"type":"Composite","rule":{"type":"Birth"},"condition":{"type":"Gte","value":1}}]}`,
	}
	for _, raw := range valid {
		if _, err := validateSeedRuleRaw(json.RawMessage(raw), "rule"); err != nil {
			t.Fatalf("expected valid rule: %s: %v", raw, err)
		}
	}
	invalid := []string{
		`{"type":"SpectrDistance","spectr":["O"],"countCondition":{"type":"Gte","value":1},"distanceCondition":{"type":"Lte","value":4}}`,
		`{"type":"SpectrDistance","spectr":"O","countCondition":{"type":"Gte","value":1}}`,
		`{"type":"SpectrDistance","spectr":"Z","countCondition":{"type":"Gte","value":1},"distanceCondition":{"type":"Lte","value":4}}`,
		`{"type":"Composite","rule":{},"condition":{"type":"Gte","value":1}}`,
		`{"type":"Composite","rule":{"type":"Birth"},"condition":{"type":"Gt","value":1}}`,
		`{"type":"Composite","rule":{"type":"Birth"},"condition":{"type":"Gte","value":1.5}}`,
		`{"type":"CompositeAnd","rules":[]}`,
		`{"type":"CompositeOr","rules":[{"type":"Composite"}]}`,
		`{"type":"CompositeAnd","rules":[{"type":"And","rules":[{"type":"And","rules":[{"type":"And","rules":[{"type":"And","rules":[{"type":"And","rules":[{"type":"And","rules":[{"type":"Birth"}]}]}]}]}]}]}]}`,
	}
	for _, raw := range invalid {
		if _, err := validateSeedRuleRaw(json.RawMessage(raw), "rule"); err == nil {
			t.Fatalf("expected rule rejection: %s", raw)
		}
	}
}

func TestSeedGalaxyQueryRejectsEmptyRuleBeforeTaskCreation(t *testing.T) {
	service := &AgentService{}
	for _, raw := range []string{
		`{"seed":"1","starSelector":{"starNumbers":[1],"rule":{}},"include":["stars"]}`,
		`{"seed":"1","starSelector":{"rule":{"type":"And","rules":[]}},"include":["stars"]}`,
	} {
		if _, err := service.toolStartSeedGalaxyQueryTask(context.Background(), json.RawMessage(raw)); err == nil {
			t.Fatalf("expected empty rule rejection: %s", raw)
		} else if !strings.Contains(err.Error(), "rule") {
			t.Fatalf("expected rule error, got %v", err)
		}
	}
	if len(service.seedTasks.list()) != 0 {
		t.Fatal("invalid rule should not create a task")
	}
}

func TestSeedToolValidationBeforeTaskCreation(t *testing.T) {
	service := &AgentService{}
	for _, raw := range []string{`{"stopAfterHits":0}`, `{"stopAfterHits":-2}`} {
		if _, err := service.toolStartSeedSearchTask(context.Background(), json.RawMessage(raw)); err == nil || !strings.Contains(err.Error(), "stopAfterHits") {
			t.Fatalf("应拒绝无效停搜阈值 %s：%v", raw, err)
		}
	}
	if _, err := service.toolStartSeedSearchTask(context.Background(), json.RawMessage(`{"stopAfterHits":-1,"maxHits":1024}`)); err == nil || !strings.Contains(err.Error(), "种子计算服务不可用") {
		t.Fatalf("全量扫描与 1024 条返回上限应通过参数校验：%v", err)
	}
	if _, err := service.toolStartSeedSearchTask(context.Background(), json.RawMessage(`{"maxHits":1025}`)); err == nil || !strings.Contains(err.Error(), "maxHits") {
		t.Fatalf("应拒绝超过返回上限：%v", err)
	}
	if _, err := service.toolStartSeedSearchTask(context.Background(), json.RawMessage(`{"startSeed":"5","endSeed":"1","rule":{"type":"Birth"}}`)); err == nil || !strings.Contains(err.Error(), "startSeed") {
		t.Fatalf("expected range error, got %v", err)
	}
	if _, err := service.toolStartSeedSearchTask(context.Background(), json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "种子计算服务不可用") {
		t.Fatalf("expected default seed search args to reach service dependency check, got %v", err)
	}
	if _, err := service.toolStartSeedSearchTask(context.Background(), json.RawMessage(`{"startSeed":"0","endSeed":"99999999"}`)); err == nil || !strings.Contains(err.Error(), "种子计算服务不可用") {
		t.Fatalf("expected full seed range to reach service dependency check, got %v", err)
	}
	if _, err := service.toolStartSeedSearchTask(context.Background(), json.RawMessage(`{"startSeed":"0","endSeed":"100000000"}`)); err == nil || !strings.Contains(err.Error(), "endSeed") {
		t.Fatalf("expected out-of-range end seed rejection, got %v", err)
	}
	if _, err := service.toolStartSeedSearchTask(context.Background(), json.RawMessage(`{"mode":"invalid"}`)); err == nil || !strings.Contains(err.Error(), "mode") {
		t.Fatalf("expected invalid mode rejection, got %v", err)
	}
	if _, err := service.toolStartSeedGalaxyQueryTask(context.Background(), json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "种子计算服务不可用") {
		t.Fatalf("expected default galaxy query args to reach service dependency check, got %v", err)
	}
	if _, err := service.toolStartSeedGalaxyQueryTask(context.Background(), json.RawMessage(`{"seed":"1","starSelector":{"starNumbers":[1]},"include":["stars"]}`)); err == nil || !strings.Contains(err.Error(), "种子计算服务不可用") {
		t.Fatalf("expected dependency error, got %v", err)
	}
	if _, err := service.toolGetSeedTask(context.Background(), json.RawMessage(`{"taskId":"seed_missing"}`)); err == nil {
		t.Fatal("missing task should fail")
	}
}
