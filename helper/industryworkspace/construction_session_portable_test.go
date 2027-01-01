package industryworkspace

import (
	"context"
	"testing"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

func TestConstructionSessionMergedPortWitness(t *testing.T) {
	first := industryplan.Port{Kind: "export", ItemID: 1001, PeerPlanetID: 2102, RatePerMinute: 100, StorageItems: 200}
	second := first
	second.RatePerMinute, second.StorageItems = 200, 300
	required := first
	required.RatePerMinute, required.StorageItems = 300, 500
	plan := industryplan.PlanetPlan{Ports: []industryplan.Port{required}}
	built := planet.ProductionResult{Actual: industryplan.PlanetActual{Ports: []industryplan.Port{first, second}}}
	built.Blueprint = "测试编码"
	if err := industryplan.CheckSiteWitness(plan, built.Actual); err != nil {
		t.Fatal(err)
	}
	key := constructionKey{1}
	_, task := WithConstructionTask(t.Context(), &ConstructionSession{})
	task.remember(t.Context(), key, verifiedConstruction{layout: built, parts: []ConstructionPart{{Code: built.Blueprint, Kind: "whole"}}})
	task.Commit(t.Context())
	actual, ok := task.load(t.Context(), key, false)
	if !ok || industryplan.CheckSiteWitness(plan, actual.layout.Actual) != nil {
		t.Fatal("合法的组合端口无法重新核验")
	}
}

func TestConstructionSessionCancelledAndBounded(t *testing.T) {
	session := &ConstructionSession{}
	ctx, cancel := context.WithCancel(t.Context())
	_, task := WithConstructionTask(ctx, session)
	key := constructionKey{255}
	task.pending.store(constructionEntry{key: key, encoded: []byte("cancelled"), bytes: len("cancelled")})
	cancel()
	task.Commit(ctx)
	if got := session.committed.load(key, false); got.bytes != 0 {
		t.Fatal("取消订单的回执已提交")
	}
	for i := 0; i <= constructionSessionEntries; i++ {
		session.committed.store(constructionEntry{key: constructionKey{byte(i)}, encoded: []byte("verified"), bytes: len("verified")})
	}
	if session.committed.order.Len() != constructionSessionEntries || session.committed.load(constructionKey{}, false).bytes != 0 {
		t.Fatal("数量上限没有淘汰早期条目")
	}
}
