package build

// 文件职责：差分验证供电采样、精确净空和跨域复用。
// 使用：固定种子与完整坐标索引对照；边界：只测试固定几何，最终供电由生成管线另行验收。

import (
	"context"
	"math"
	"math/rand"
	"testing"

	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestPowerPointIndexExactKeys 职责：区分地面半格、四分格及其相邻浮点值；使用：与原始坐标哈希逐次比较；边界：跨度大时不得按矩形面积分配。
func TestPowerPointIndexExactKeys(t *testing.T) {
	offsets := []vector{{-4, 1, 0}, {6, -.5, 0}}
	points := []connectedPowerConsumer{{center: vector{-9.7, -2, 0}}, {center: vector{10, 2, 0}}}
	p := newPowerPointIndex(points, offsets)
	if len(p.slots) == 0 {
		t.Fatal("未分配密集域")
	}
	if p.slot(vector{-6, -1.5, 0}) < 0 || p.slot(vector{-6, -1.25, 0}) >= 0 || p.slot(vector{math.Nextafter(-6, 0), -1.5, 0}) >= 0 || p.slot(vector{-6, -1.5, .1}) >= 0 {
		t.Fatal("不同采样点映射不正确")
	}
	points[1].center.y = 1e7
	sparse := newPowerPointIndex(points, offsets)
	if len(sparse.slots) != 0 {
		t.Fatal("跨度过大仍分配了密集域")
	}
	rng := rand.New(rand.NewSource(62408))
	ref := map[vector]int{}
	for i := 0; i < 10000; i++ {
		v := vector{float64(rng.Intn(104)-60) / 4, float64(rng.Intn(32)-16) / 4, 0}
		if i%6 == 0 {
			v.z = .125
		}
		old, ok := ref[v]
		for _, ix := range []*powerPointIndex{&p, &sparse} {
			got, found := ix.lookup(v)
			if ok != found || ok && old != got {
				t.Fatalf("位置%v期望%d %v，实际%d %v", v, old, ok, got, found)
			}
			ix.store(v, i%4-1)
		}
		ref[v] = i%4 - 1
	}
}

// TestConnectedPowerShapeAgainstUnfiltered 职责：验证点、短臂、斜带、生产建筑和现有电塔的保守过滤；使用：与关闭轴向排除的全桶精检逐项比较；边界：拒绝点不能进入获选盒集合。
func TestConnectedPowerShapeAgainstUnfiltered(t *testing.T) {
	b := &builder{models: map[int]int16{2201: 44, 2303: 65, 2001: 35, 2011: 41}}
	for x := -8; x <= 8; x += 4 {
		b.make(2303, float64(x), 0, 0)
		a := b.make(2001, float64(x), 3, 0)
		c := b.make(2001, float64(x)+1, 3.5, 1)
		connect(a, c)
		arm := b.make(2011, float64(x), -2, 0)
		arm.b.y = -4
	}
	b.make(2201, 5, 5, 0)
	ctx := context.Background()
	fast, err := newConnectedPowerIndex(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	slow, err := newConnectedPowerIndex(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	for i := range slow.obstacles {
		for k := range 3 {
			slow.obstacles[i].low[k] = math.Inf(-1)
			slow.obstacles[i].high[k] = math.Inf(1)
		}
	}
	accepted := 0
	for x := -60; x <= 60; x++ {
		for y := -28; y <= 28; y++ {
			v := vector{float64(x) / 4, float64(y) / 4, 0}
			got, err := fast.available(v)
			if err != nil {
				t.Fatal(err)
			}
			want, err := slow.available(v)
			if err != nil || got != want {
				t.Fatalf("点%v净空%v，原检查%v %v", v, got, want, err)
			}
			if got {
				accepted++
			}
		}
	}
	if accepted == 0 || accepted == 121*57 {
		t.Fatalf("没有覆盖允许与拒绝两种结果 %d", accepted)
	}
}

// TestPowerPointConsumerScope 职责：同一候选先无法覆盖高层消费者再覆盖另一消费者时不能被丢弃；使用：核对每个塔位的域成员；边界：提交复核仍由原索引完成。
func TestPowerPointConsumerScope(t *testing.T) {
	b := &builder{models: map[int]int16{2201: 44}}
	idx, err := newConnectedPowerIndex(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	consumers := []connectedPowerConsumer{{center: vector{0, 0, 0}, entity: &placed{}}, {center: vector{2, 0, 0}, entity: &placed{}}}
	for i := range consumers {
		consumers[i].world, err = connectedPowerWorld(consumers[i].center)
		if err != nil {
			t.Fatal(err)
		}
	}
	offsets := connectedPowerCandidateOffsets(idx.coverRadius)
	// 首个消费者在另一塔位的真实半径之外，后续消费者仍可用它。
	var v vector
	for _, o := range offsets {
		w, err := connectedPowerWorld(o)
		if err != nil {
			t.Fatal(err)
		}
		d := w.Sub(consumers[1].world)
		if d.Dot(d) < idx.coverRadius*idx.coverRadius && o.x > v.x {
			v = o
		}
	}
	consumers[0].world = consumers[0].world.Add(placement.Vector{-1.0, 0, 0})
	solver, err := newConnectedPowerSolver(idx, consumers, offsets)
	if err != nil {
		t.Fatal(err)
	}
	threshold := (idx.coverRadius - 1e-4) * (idx.coverRadius - 1e-4)
	found := false
	for _, choice := range solver.choices {
		if choice.point == v {
			found = true
		}
		for n, consumer := range consumers {
			delta := choice.world.Sub(consumer.world)
			ok := false
			for _, j := range choice.domains {
				ok = ok || j == n
			}
			if ok != (delta.Dot(delta) <= threshold) {
				t.Fatalf("塔位%v覆盖域%d错误", choice.point, n)
			}
		}
	}
	if !found {
		t.Fatalf("遗漏塔位%v", v)
	}
}
