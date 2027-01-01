package industryplan

import (
	"fmt"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestRetainFactoryBlockOrder(t *testing.T) {
	const oldCount, newCount = 47, 52
	previous := make([]string, oldCount)
	for i := range previous {
		previous[i] = fmt.Sprintf("old-%02d", i)
	}
	added := []string{"new-00", "new-01", "new-02", "new-03", "new-04"}
	current := []string{added[0]}
	for i, id := range previous {
		current = append(current, id)
		if i%10 == 9 && len(current) < newCount-2 {
			current = append(current, added[i/10+1])
		}
	}
	if len(current) != newCount {
		t.Fatalf("constructed %d blocks, want %d", len(current), newCount)
	}
	productions := make([]quant.Production, len(current))
	values := make(map[string]quant.Production, len(current))
	for i, id := range current {
		productions[i] = quant.Production{MachineCount: i + 1, PowerMW: float64(i) + 0.75}
		values[id] = productions[i]
	}

	oldOrder := slices.Clone(previous)
	policy := expansionAssignment(Result{Planets: []PlanetPlan{{PlanetID: 1502, BlockIDs: previous}}}, quant.Result{})
	previous[0] = "modified after seed creation"
	site := PlanetPlan{PlanetID: 1502, BlockIDs: current, Plan: quant.Result{Productions: productions}}
	retainFactoryBlockOrder(&site, policy.previousBlocks[1502])
	want := append(oldOrder, added...)
	if !slices.Equal(site.BlockIDs, want) {
		t.Fatalf("expected %d original blocks followed by appended blocks, got %v", oldCount, site.BlockIDs)
	}
	for i, id := range site.BlockIDs {
		p := site.Plan.Productions[i]
		if p.MachineCount != values[id].MachineCount || p.PowerMW != values[id].PowerMW {
			t.Fatalf("block %s lost its new production values: got %+v", id, p)
		}
	}

	// 移走的前档块不会重新进场。迁入工地的块按当轮出现顺序放在后缀。
	retainFactoryBlockOrder(&site, []string{"absent", oldOrder[2], oldOrder[1]})
	if !slices.Equal(site.BlockIDs[:3], []string{oldOrder[2], oldOrder[1], oldOrder[0]}) ||
		slices.Contains(site.BlockIDs, "absent") || site.Plan.Productions[0].MachineCount != values[oldOrder[2]].MachineCount {
		t.Fatalf("moved or remaining blocks were not preserved: %v", site.BlockIDs)
	}
}
