package build

// 文件职责：检验多工艺组球面迁移与真实带口的轴向连接。
// 使用：用坐标相近却归属不同的端点核对经线，用独立内外接头检验切线。边界：不取消后续球面或产能检查。

import (
	"DysonSphereBox/helper/blueprint"
	"testing"
)

// TestStripGroupReferenceMeridian 职责：核查记录和货物采样点共享分组依据。使用：让两个工艺组的经向投影交错。
// 边界：零标识、非直构、换格距、半周、编号或实体不一致时不使用分组经线。
func TestStripGroupReferenceMeridian(t *testing.T) {
	b := builder{policy: &assemblyPolicy{stripCasimir: true}}
	var records []blueprint.Building
	for i, x := range []float64{2, 4, 50, 8, 18, 21} {
		p := conveyorTestBelt(vector{x, 2, 1})
		p.stripBlock = []uint8{1, stripMaxPairs, 0, stripMaxPairs, 1, 1}[i]
		p.record.ModelIndex = 35
		b.all = append(b.all, p)
		records = append(records, p.geometryRecord(int32(i)))
	}
	m := denseSurfaceRelocation{sourceAnchor: -18, targetAnchor: 16, sourceSegments: 200, targetSegments: 200}
	m.meridians = b.stripGroupMeridians(records, &m)
	if m.meridians == nil || m.meridians[0] != 0 || m.meridians[1] != 11.5 || m.meridians[stripMaxPairs] != 6 {
		t.Fatalf("按所属组取中心失败 %v", m.meridians)
	}
	q := blueprint.Point{X: 5, Y: 2.5, Z: 1}
	a, ya := m.mapBlockPoint(q, 10, 1)
	c, yc := m.mapBlockPoint(q, 10, stripMaxPairs)
	r, yr := m.mapPoint(q, 10)
	if a == c || a == r || c == r || ya == yc || a.Z != q.Z || c.Z != q.Z {
		t.Fatalf("不同组共用采样基准 %v %v %v", a, c, r)
	}
	if p, y := m.mapBlockPoint(q, 10, 255); p != r || y != yr {
		t.Fatal("未知分组不能使用局部基准")
	}
	for _, change := range []func(*denseSurfaceRelocation){
		func(x *denseSurfaceRelocation) { x.halfTurn = true },
		func(x *denseSurfaceRelocation) { x.orthogonal = true },
		func(x *denseSurfaceRelocation) { x.targetSegments = 160 },
	} {
		v := m
		change(&v)
		if b.stripGroupMeridians(records, &v) != nil {
			t.Fatal("不适用的变换仍保留组经线")
		}
	}
	bad := func() {
		t.Helper()
		if b.stripGroupMeridians(records, &m) != nil {
			t.Fatal("部分工艺组在无效映射中残留")
		}
	}
	i := len(records) - 1
	b.policy.stripCasimir = false
	bad()
	b.policy.stripCasimir = true
	b.all[i].stripBlock = stripMaxPairs + 1
	bad()
	b.all[i].stripBlock = 1
	records[i].ModelIndex++
	bad()
	records[i].ModelIndex--
	records[i].ItemID++
	bad()
	records[i].ItemID--
	records[i].Index--
	bad()
	records[i].Index++
	b.all[i] = nil
	bad()
	b.all = b.all[:i]
	bad()
}

// TestStripAxisCandidates 职责：验证跨高、错位和同轴直达的工艺接线。使用：从真实内侧带节提供方向。边界：不把同一平面轴上的升降判成平面斜穿。
func TestStripAxisCandidates(t *testing.T) {
	w := stripWire{from: stripPort{inner: conveyorTestBelt(vector{1, 2, 0}), tip: conveyorTestBelt(vector{2, 2, 0})}}
	for _, v := range []vector{{12, 2, 0}, {12, 4, 0}, {12, 7.5, 2}} {
		w.to = stripPort{tip: conveyorTestBelt(v), inner: conveyorTestBelt(vector{v.x + 1, v.y, v.z})}
		list := stripCurveChoices(w, false)
		if len(list) == 0 {
			t.Fatalf("漏掉可连端头 %v", v)
		}
		if v.y == 2 && len(list[0].via) != 2 {
			t.Fatalf("同轴端口无故绕行 %v", list[0])
		}
		for _, choice := range list {
			ps := stripCurveParts(choice.via)
			if ps[0] != w.from.tip.a || ps[len(ps)-1] != v || !stripAxisAligned(ps) || !stripStraightEnds(w.from, w.to, ps) {
				t.Fatalf("朝向、端点或轴线异常 %v", ps)
			}
		}
	}
	if stripAxisAligned([]vector{{0, 0, 0}, {1, 1, 2}}) {
		t.Fatal("漏掉平面斜带")
	}
}
