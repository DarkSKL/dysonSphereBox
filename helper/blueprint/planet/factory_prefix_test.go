package planet

import (
	"testing"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

func TestFactoryPrefixRejectsBadMapping(t *testing.T) {
	whole := industryplan.PlanetPlan{BlockIDs: []string{"a", "b"}, Plan: quant.Result{Productions: make([]quant.Production, 2)}}
	parts := industryplan.PlanetPlan{BlockIDs: []string{"a", "b/工区1", "b/工区2"}, Plan: quant.Result{Productions: make([]quant.Production, 3)}}
	parents := []int{0, 1, 1}
	if got := factoryParentRow(whole, parts, parents, 2); got != 1 || !factoryTailCut(whole, got) {
		t.Fatalf("末子块应该从完整工序 b 开始迁移，返回 %d", got)
	}
	if factoryTailCut(whole, 0) || factoryTailCut(whole, -1) || factoryTailCut(whole, 2) {
		t.Fatal("候选必须含已放置的原工序前缀和可迁尾部")
	}
	for _, index := range []int{-1, 3} {
		if got := factoryParentRow(whole, parts, parents, index); got != -1 {
			t.Fatalf("坏子块索引 %d 映射为 %d", index, got)
		}
	}
	parts.BlockIDs[2] = "unknown"
	if got := factoryParentRow(whole, parts, parents, 2); got != -1 {
		t.Fatalf("缺少真实工序身份时不应迁移：%d", got)
	}
}
