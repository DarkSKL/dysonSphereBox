package build

// 文件职责：核对密铺近邻的触发边界、联合错位及不可移动的接驳。
// 使用：核心包单测。边界：在统一复验前仅检查试排提案，不将局部通过算作蓝图验收。

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestClearanceThreshold 职责：保护普通规模与旧配置。使用：模拟工作流没有提供阈值、非正值和恰好到达大厂。边界：不自行补设默认配置。
func TestClearanceThreshold(t *testing.T) {
	var r Request
	r.Plan.MachineCount = 64
	if largeRailAdjustment(r) {
		t.Fatal("未配搜索策略不应启用")
	}
	for _, threshold := range []int{-1, 0, 63, 64, 65} {
		r.search = &LayoutSearchPolicy{LargeLayoutThreshold: threshold}
		if largeRailAdjustment(r) != (threshold > 0 && threshold <= 64) {
			t.Fatalf("阈值 %d 判定不符", threshold)
		}
	}
	for _, id := range []int16{2001, 2002, 2003, 2011, 2012, 2013, 2014, 2020, 2103, 2302} {
		expected := id == 2001 || id == 2002 || id == 2011 || id == 2012
		if railUpgradeAvailable([]blueprint.Building{{ItemID: 2003}, {ItemID: id}}) != expected {
			t.Fatalf("档位 %d 判定不符", id)
		}
	}
}

// clearancePairedPosts 职责：构造两根物料相异且平滑后同桶的升降柱。使用：验证必须联动柱两端、沿原直轨退让的情形。边界：不引用用户产品或固定图纸身份。
func clearancePairedPosts() (blueprint.Document, *LogisticsSummary) {
	var rows []blueprint.Building
	for _, seq := range [][][2]float32{{{3.3, 0}, {4.3, 0}, {4.3, 1}, {5.3, 1}}, {{5, 0}, {4, 0}, {4, 1}, {3, 1}}} {
		for k, site := range seq {
			i := int32(len(rows))
			next := i + 1
			if k == len(seq)-1 {
				next = -1
			}
			p := blueprint.Point{X: site[0], Y: 3, Z: site[1]}
			rows = append(rows, blueprint.Building{Index: i, InputObjIdx: -1, OutputObjIdx: next, ItemID: 2003, ModelIndex: 37, LocalOffset: p, LocalOffset2: p})
		}
	}
	d := blueprint.Document{Buildings: rows, Areas: []blueprint.Area{{Width: 10, Height: 6}}}
	s := &LogisticsSummary{Lanes: []TransportLane{{ItemID: 1001, BuildingIndices: []int{0, 1, 2, 3}}, {ItemID: 1002, BuildingIndices: []int{4, 5, 6, 7}}}}
	s.Metrics.localBeltRisk = true
	return d, s
}

// TestClearanceClosedRails 职责：检查两侧同时退让和等形移动。使用：对照无权限、同物料、重复扫描和取消。边界：不消除带间现有引用，不改变原始记录。
func TestClearanceClosedRails(t *testing.T) {
	d, s := clearancePairedPosts()
	ctx := context.Background()
	original := slices.Clone(d.Buildings)
	p, e := clearancePairs(ctx, d.Buildings, s.Lanes)
	if e != nil || len(p) != 1 || p[0] != [2]int{1, 5} {
		t.Fatalf("近邻集合 %v %v", p, e)
	}
	if len(planBeltClearance(ctx, d, s, false, false)) != 0 {
		t.Fatal("普通规模不可折移升降柱")
	}
	proposal := planBeltClearance(ctx, d, s, false, true)
	if len(proposal) == 0 || !reflect.DeepEqual(proposal, planBeltClearance(ctx, d, s, false, true)) || !reflect.DeepEqual(original, d.Buildings) {
		t.Fatal("候选不可复现或改写了输入")
	}
	for _, m := range proposal {
		b := &d.Buildings[m.index]
		if b.LocalOffset != m.before || b.LocalOffset2 != m.before || m.before.Z != m.after.Z || m.before.Y != m.after.Y || m.before.X == m.after.X {
			t.Fatalf("非原轴的变化 %v", m)
		}
		b.LocalOffset, b.LocalOffset2 = m.after, m.after
	}
	for _, i := range []int{1, 5} {
		if d.Buildings[i].LocalOffset.X != d.Buildings[i+1].LocalOffset.X {
			t.Fatal("升降柱两端没有一起移动")
		}
	}
	if _, _, found, e := denseLocalBeltPair(ctx, d.Buildings, s.Lanes); e != nil || found {
		t.Fatal("首轮仍有局部近邻")
	}
	d.Buildings = original
	dead, cancel := context.WithCancel(ctx)
	cancel()
	if len(planBeltClearance(dead, d, s, false, true)) != 0 {
		t.Fatal("取消后仍产生提案")
	}
	s.Lanes[1].ItemID = s.Lanes[0].ItemID
	if len(planBeltClearance(ctx, d, s, false, true)) != 0 {
		t.Fatal("已知同物料不应移动")
	}
}

// TestClearanceProtectedLinks 职责：验证显式端口、带标记、臂宿主和跨区边界。使用：为每个潜在移动点安装独立保护。边界：任一对无法消除，不提交半组。
func TestClearanceProtectedLinks(t *testing.T) {
	d, s := clearancePairedPosts()
	d.Buildings[1].Parameters = []int32{1001, 60}
	d.Buildings = append(d.Buildings, blueprint.Building{Index: 8, ItemID: 2013, InputObjIdx: 2, OutputObjIdx: -1})
	s.ExternalPorts = []BoundaryPort{{BuildingIndex: 5}}
	d.Buildings[7].AreaIndex = 1
	d.Areas = append(d.Areas, blueprint.Area{Index: 1, Width: 10, Height: 6})
	step := newClearanceSearch(d, s)
	for _, i := range []int{1, 2, 5, 6} {
		if step.enabled[i] {
			t.Fatalf("锚点 %d 被错误放开", i)
		}
	}
	if len(planBeltClearance(context.Background(), d, s, false, true)) != 0 {
		t.Fatal("不可动端点仍提交了位移")
	}
}

// TestClearanceConsecutiveCorners 职责：验证连续转角能分别沿两条直轨退让。使用：相邻两处碰桶共享一个转角。边界：转角只登记一次，始末连线都不新增对角线。
func TestClearanceConsecutiveCorners(t *testing.T) {
	var rows []blueprint.Building
	for i, p := range []blueprint.Point{{X: 13, Y: 89}, {X: 12, Y: 89}, {X: 12, Y: 90}, {X: 11, Y: 90}, {X: 11, Y: 91}, {X: 12.222113, Y: 89.238495}, {X: 11.199902, Y: 90.238495}} {
		next := int32(-1)
		if i < 4 {
			next = int32(i + 1)
		}
		rows = append(rows, blueprint.Building{Index: int32(i), InputObjIdx: -1, OutputObjIdx: next, ItemID: 2003, ModelIndex: 37, LocalOffset: p, LocalOffset2: p})
	}
	d := blueprint.Document{Buildings: rows, Areas: []blueprint.Area{{Width: 16, Height: 94}}}
	s := &LogisticsSummary{Lanes: []TransportLane{{ItemID: 1001, BuildingIndices: []int{0, 1, 2, 3, 4}}, {ItemID: 1002, BuildingIndices: []int{5, 6}}}}
	s.Metrics.localBeltRisk = true
	ctx := context.Background()
	pairs, err := clearancePairs(ctx, rows, s.Lanes)
	if err != nil || len(pairs) != 2 {
		t.Fatalf("相邻两处碰桶条件失效 %v %v", pairs, err)
	}
	moves := planBeltClearance(ctx, d, s, false, true)
	if len(moves) != 3 {
		t.Fatalf("共享转角应只改动三处 %v", moves)
	}
	seen := map[int]bool{}
	for _, m := range moves {
		if seen[m.index] || m.index < 1 || m.index > 3 || rows[m.index].LocalOffset != m.before || m.before.Z != m.after.Z {
			t.Fatalf("转角重复改动或越过带头 %v", m)
		}
		seen[m.index] = true
		rows[m.index].LocalOffset = m.after
		rows[m.index].LocalOffset2 = m.after
	}
	for i := 0; i < 4; i++ {
		a, b := rows[i].LocalOffset, rows[i+1].LocalOffset
		if a.X != b.X && a.Y != b.Y {
			t.Fatalf("出现斜接 %d", i)
		}
	}
	if _, _, found, err := denseLocalBeltPair(ctx, rows, s.Lanes); found || err != nil {
		t.Fatalf("仍有碰桶 %v", err)
	}
}

// TestClearanceInternalIcon 职责：只接受被同料物流与机排速率共同证明的纯图标。使用：在同一条进料链上逐项破坏证据。边界：端口、分支、跨区、机臂、混料和有数量的标记均不得移动。
func TestClearanceInternalIcon(t *testing.T) {
	fixture := func() (blueprint.Document, *LogisticsSummary) {
		d := blueprint.Document{Areas: []blueprint.Area{{Width: 12, Height: 8}}}
		for i := range 5 {
			p := blueprint.Point{X: float32(i + 2), Y: 3}
			d.Buildings = append(d.Buildings, blueprint.Building{Index: int32(i), ItemID: 2003, ModelIndex: 37, LocalOffset: p, LocalOffset2: p, InputObjIdx: -1, OutputObjIdx: int32(i + 1)})
		}
		d.Buildings[1].Parameters = []int32{1001, 0}
		d.Buildings[4].Parameters = []int32{1001, 60}
		d.Buildings[4].OutputObjIdx = -1
		s := &LogisticsSummary{Lanes: []TransportLane{{ItemID: 1001, BuildingIndices: []int{0}}}, RateAnnotations: []ProductionRateAnnotation{{BuildingIndex: 4, ItemID: 1001, Direction: "input"}}}
		return d, s
	}
	d, s := fixture()
	if !internalRailIcon(d, s, 1) || newClearanceSearch(d, s).enabled[1] || !slices.Equal(d.Buildings[1].Parameters, []int32{1001, 0}) {
		t.Fatal("普通直轨不可移动标记，专用提案必须保留图标")
	}
	type mutate func(*blueprint.Document, *LogisticsSummary)
	for name, change := range map[string]mutate{
		"外部端口": func(_ *blueprint.Document, s *LogisticsSummary) { s.ExternalPorts = []BoundaryPort{{BuildingIndex: 1}} },
		"显式数量": func(d *blueprint.Document, _ *LogisticsSummary) { d.Buildings[1].Parameters[1] = 1 },
		"额外参数": func(d *blueprint.Document, _ *LogisticsSummary) {
			d.Buildings[1].Parameters = append(d.Buildings[1].Parameters, 0)
		},
		"跨区": func(d *blueprint.Document, _ *LogisticsSummary) { d.Buildings[2].AreaIndex = 1 },
		"输入取料": func(d *blueprint.Document, _ *LogisticsSummary) {
			d.Buildings = append(d.Buildings, blueprint.Building{Index: 5, ItemID: 2013, InputObjIdx: 1, OutputObjIdx: -1})
		},
		"输出放料": func(d *blueprint.Document, _ *LogisticsSummary) {
			d.Buildings = append(d.Buildings, blueprint.Building{Index: 5, ItemID: 2013, InputObjIdx: -1, OutputObjIdx: 1})
		},
		"多路汇入": func(d *blueprint.Document, _ *LogisticsSummary) {
			d.Buildings = append(d.Buildings, blueprint.Building{Index: 5, ItemID: 2003, InputObjIdx: -1, OutputObjIdx: 1})
		},
		"中途取料": func(d *blueprint.Document, _ *LogisticsSummary) {
			d.Buildings = append(d.Buildings, blueprint.Building{Index: 5, ItemID: 2013, InputObjIdx: 3, OutputObjIdx: -1})
		},
		"来源不明": func(_ *blueprint.Document, s *LogisticsSummary) { s.Lanes = nil },
		"来源不符": func(_ *blueprint.Document, s *LogisticsSummary) { s.Lanes[0].ItemID = 1002 },
		"中途混料": func(_ *blueprint.Document, s *LogisticsSummary) {
			s.Lanes = append(s.Lanes, TransportLane{ItemID: 1002, BuildingIndices: []int{2}})
		},
		"无消耗证据": func(_ *blueprint.Document, s *LogisticsSummary) { s.RateAnnotations = nil },
		"产物端":   func(_ *blueprint.Document, s *LogisticsSummary) { s.RateAnnotations[0].Direction = "output" },
		"速率口": func(_ *blueprint.Document, s *LogisticsSummary) {
			s.RateAnnotations = append(s.RateAnnotations, ProductionRateAnnotation{BuildingIndex: 1, ItemID: 1001, Direction: "input"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			doc, summary := fixture()
			change(&doc, summary)
			if internalRailIcon(doc, summary, 1) {
				t.Fatal("证据被破坏仍许可移动")
			}
		})
	}
}

// TestClearancePreservesSlopedCrossing 职责：比较一条缓坡在另一带前、后起坡的差别。使用：单点调距只允许保留异高穿越。边界：不改写已获选的实物记录。
func TestClearancePreservesSlopedCrossing(t *testing.T) {
	var doc blueprint.Document
	for i, p := range []blueprint.Point{{Y: 1}, {X: 1, Y: 1}, {X: 2, Y: 1, Z: .5}, {X: 1.2}, {X: 1.2, Y: 2}} {
		next := int32(i + 1)
		if i == 2 || i == 4 {
			next = -1
		}
		doc.Buildings = append(doc.Buildings, blueprint.Building{Index: int32(i), InputObjIdx: -1, OutputObjIdx: next, ItemID: 2003, ModelIndex: 37, LocalOffset: p, LocalOffset2: p})
	}
	origin := doc.Buildings[1].LocalOffset
	safe := func(x float32) bool {
		return straightClearanceSafe(context.Background(), doc, []beltAdjustment{{1, origin, blueprint.Point{X: x, Y: 1}}})
	}
	if safe(1.375) || !safe(.75) || doc.Buildings[1].LocalOffset != origin {
		t.Fatal("同层穿越未拦截或原位置被改变")
	}
}

// TestClearanceRailSlack 职责：检查直线带节仅传递超限的余量。使用：一侧靠近短节，另一侧是沿主轴上坡的弯头。边界：转角不能拉斜，真实取放点不能挪动。
func TestClearanceRailSlack(t *testing.T) {
	var rows []blueprint.Building
	for i, p := range []blueprint.Point{{X: 1, Y: 1}, {X: 2, Y: 1}, {X: 3, Y: 1}, {X: 4.2, Y: 1, Z: .5}, {X: 4.2, Y: 2, Z: .5}, {X: 5.2, Y: 2, Z: .5}} {
		next := int32(i + 1)
		if i == 5 {
			next = -1
		}
		rows = append(rows, blueprint.Building{Index: int32(i), InputObjIdx: -1, OutputObjIdx: next, ItemID: 2003, ModelIndex: 37, LocalOffset: p, LocalOffset2: p})
	}
	doc := blueprint.Document{Buildings: rows, Areas: []blueprint.Area{{Width: 8, Height: 4}}}
	s := newClearanceSearch(doc, &LogisticsSummary{})
	shift := func() []beltAdjustment { return s.railShiftFor(2, vector{x: 1}, -.75, false).changes }
	if len(shift()) > 0 {
		t.Fatal("原有刚性候选意外吸收超长坡道")
	}
	s.stretch = true
	m := shift()
	if len(m) != 4 || m[0].index != 2 || m[0].before.X-m[0].after.X != .75 || m[1].index != 1 || m[1].before.X-m[1].after.X != .125 || m[2].index != 3 || m[2].before.X-m[2].after.X != .25 || m[3].index != 4 || m[3].after.X != m[2].after.X {
		t.Fatalf("相邻直轨和弯头的位移不符 %v", m)
	}
	s.enabled[4] = false
	if len(shift()) > 0 {
		t.Fatal("跨过了固定锚点")
	}
}
