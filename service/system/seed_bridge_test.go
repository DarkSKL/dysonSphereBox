package system

// 文件职责：覆盖种子桥接服务的请求完成、失败、进度回传与关闭清理逻辑。
// 使用：go test ./service/system；边界：不依赖 Wails 运行时，直接操作挂起表测试回调语义。

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSeedBridgeCompleteAndProgress(t *testing.T) {
	service := &SeedService{}
	pending := &seedBridgePending{done: make(chan seedBridgeOutcome, 1)}
	var progressPayload string
	pending.progress = func(raw json.RawMessage) { progressPayload = string(raw) }
	service.pending = map[string]*seedBridgePending{"req-1": pending}

	if err := service.ReportSeedBridgeProgress("req-1", `{"queried":32,"total":64}`); err != nil {
		t.Fatal(err)
	}
	if progressPayload != `{"queried":32,"total":64}` {
		t.Fatalf("progress payload = %q", progressPayload)
	}
	if err := service.ReportSeedBridgeProgress("missing", `{"queried":1}`); err != nil {
		t.Fatalf("stale progress should be ignored: %v", err)
	}
	if err := service.ReportSeedBridgeProgress("req-1", `{bad`); err == nil {
		t.Fatal("invalid progress JSON should fail")
	}
	if err := service.CompleteSeedBridgeRequest("req-1", `{"summary":"ok"}`); err != nil {
		t.Fatal(err)
	}
	outcome := <-pending.done
	if string(outcome.result) != `{"summary":"ok"}` || outcome.err != nil {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	if err := service.CompleteSeedBridgeRequest("req-1", `{"summary":"again"}`); err == nil {
		t.Fatal("duplicate completion should fail")
	}
}

func TestSeedBridgeRejectsInvalidResultAndHandlesFailure(t *testing.T) {
	service := &SeedService{}
	pending := &seedBridgePending{done: make(chan seedBridgeOutcome, 1)}
	service.pending = map[string]*seedBridgePending{"req-2": pending}
	if err := service.CompleteSeedBridgeRequest("req-2", "not json"); err == nil {
		t.Fatal("invalid result should be rejected")
	}
	if err := service.CompleteSeedBridgeRequest("req-2", strings.Repeat("x", seedBridgeMaxResultBytes+1)); err == nil {
		t.Fatal("oversized result should be rejected")
	}
	if err := service.FailSeedBridgeRequest("req-2", " 计算失败 "); err != nil {
		t.Fatal(err)
	}
	outcome := <-pending.done
	if outcome.err == nil || outcome.err.Error() != "计算失败" {
		t.Fatalf("unexpected failure outcome: %+v", outcome)
	}
}

func TestSeedBridgeShutdownReleasesPending(t *testing.T) {
	service := &SeedService{}
	pending := &seedBridgePending{operation: seedBridgeOperationSearch, done: make(chan seedBridgeOutcome, 1)}
	pending2 := &seedBridgePending{operation: seedBridgeOperationQuery, done: make(chan seedBridgeOutcome, 1)}
	service.pending = map[string]*seedBridgePending{"a": pending, "b": pending2}
	service.Shutdown()
	for _, item := range []*seedBridgePending{pending, pending2} {
		outcome := <-item.done
		if outcome.err == nil || !strings.Contains(outcome.err.Error(), "关闭") {
			t.Fatalf("unexpected shutdown outcome: %+v", outcome)
		}
	}
	if len(service.pending) != 0 {
		t.Fatalf("pending requests remain: %d", len(service.pending))
	}
}
