package build

// 文件职责：回归跨行塔槽紧排和少塔择优；使用：塔布局修改后运行；边界：实体几何由公开生成矩阵另行核验。

import (
	"context"
	"testing"
)

// TestCompactStationFieldTowers 职责：验证四行端口共享库存；使用：复测原来分成三塔的组合；边界：每条路线必须恰好占用一个真实带口。
func TestCompactStationFieldTowers(t *testing.T) {
	inventory := stationInventory{slots: 3}
	var rows []*denseStationRow
	var routes []denseStationRoute
	for _, ids := range [][]int{{1001, 1002, 1003}, {1001, 1002, 1004}, {1001, 1002, 1004}, {1001, 1002, 1005}} {
		row := &denseStationRow{}
		for _, id := range ids {
			row.routes = append(row.routes, len(routes))
			routes = append(routes, denseStationRoute{row: row, stationRoute: stationRoute{item: id}})
		}
		rows = append(rows, row)
	}
	baseline, err := planDenseStationTowers(context.Background(), rows, routes, inventory)
	if err != nil {
		t.Fatal(err)
	}
	packed, err := compactStationFieldTowers(context.Background(), rows, routes, inventory, baseline)
	if err != nil || len(packed) != 2 {
		t.Fatalf("紧排后得到 %d 座塔，错误 %v", len(packed), err)
	}
	seen := make(map[int]bool)
	for i, tower := range packed {
		if !inventory.fits(tower.items) || len(tower.routes)+tower.leftovers > 12 {
			t.Fatalf("塔 %d 的库存或物理端口不足", i)
		}
		for _, index := range tower.routes {
			if seen[index] || routes[index].tower != i {
				t.Fatalf("路线 %d 的归属有误", index)
			}
			seen[index] = true
		}
	}
	if len(seen) != len(routes) {
		t.Fatalf("仅分配了 %d/%d 条路线", len(seen), len(routes))
	}
}

// TestStationLayoutPreference 职责：验证塔数、面积与形状门槛的顺序；使用：保护普通及超密度共用的归约；边界：节省一座塔仍须满足形状硬约束。
func TestStationLayoutPreference(t *testing.T) {
	base := LayoutMetrics{acceptedAspect: 2.5, preferredAspect: 1.4, EnvelopeArea: 100, EnvelopeAspectRatio: 1, entityCount: 100}
	smaller := base
	smaller.EnvelopeArea, smaller.entityCount = 80, 160
	better := func(a LayoutMetrics, n int, b LayoutMetrics, m int) bool {
		return BetterStationCandidate(StationCandidateSpec{}, n, a, StationCandidateSpec{}, m, b)
	}
	if !better(smaller, 1, base, 1) || !better(base, 1, smaller, 2) || better(smaller, 2, base, 1) {
		t.Fatal("达标布局应先节省塔数，同塔数时节省占地")
	}
	smaller.EnvelopeAspectRatio = 3
	if better(smaller, 1, base, 2) {
		t.Fatal("少塔不能越过形状验收门槛")
	}
}
