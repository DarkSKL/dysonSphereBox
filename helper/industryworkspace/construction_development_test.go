package industryworkspace

import (
	"context"
	"testing"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

func TestWarmDevelopmentKeyAndCommitScope(t *testing.T) {
	sel := Selection{SnapshotID: "save-a", Tick: 100, GameVersion: "version"}
	req := Request{SnapshotID: sel.SnapshotID, Planning: industryplan.Request{DevelopFully: true, Quant: quant.Request{
		Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 10000}},
	}}}
	key, ok := warmDevelopmentKey(req, sel)
	if !ok {
		t.Fatal("有效充分开发订单必须生成键")
	}
	for _, tc := range []struct {
		change func(*Request, *Selection)
		same   bool
	}{
		{func(_ *Request, _ *Selection) {}, true},
		{func(r *Request, _ *Selection) { r.Options.UseGPU = true }, false},
		{func(r *Request, _ *Selection) {
			r.Planning.Quant.Targets = []quant.Target{{ItemID: 6006, RatePerMinute: 6000}}
		}, false},
		{func(r *Request, _ *Selection) { r.Planning.DevelopFully = false }, false},
		{func(r *Request, s *Selection) { s.SnapshotID = "save-b"; r.SnapshotID = s.SnapshotID }, false},
		{func(_ *Request, s *Selection) { s.Tick++ }, false},
		{func(_ *Request, s *Selection) { s.GameVersion = "version-b" }, false},
	} {
		r, s := req, sel
		tc.change(&r, &s)
		got, ok := warmDevelopmentKey(r, s)
		if (ok && got == key) != tc.same {
			t.Fatalf("错误热复用：%+v / %+v", r, s)
		}
	}
	var session ConstructionSession
	ctx, task := WithConstructionTask(t.Context(), &session)
	hint := &industryplan.DevelopmentWarmHint{}
	task.development = constructionWarmEntry{key: key, hint: hint}
	if session.development.load(key) != nil {
		t.Fatal("未提交任务泄露提示")
	}
	task.Commit(ctx)
	_, small := WithConstructionTask(t.Context(), &session)
	small.Commit(t.Context())
	if session.development.load(key) != hint {
		t.Fatal("普通热身擦除了充分开发的提示")
	}
	_, other := WithConstructionTask(t.Context(), &session)
	ctx, cancel := context.WithCancel(t.Context())
	other.development = constructionWarmEntry{key: key, hint: &industryplan.DevelopmentWarmHint{}}
	cancel()
	other.Commit(ctx)
	if session.development.load(key) != hint {
		t.Fatal("取消后的任务覆盖了成功提示")
	}
	if (&ConstructionSession{}).development.load(key) != nil {
		t.Fatal("换档新会话借旧提示")
	}
}
