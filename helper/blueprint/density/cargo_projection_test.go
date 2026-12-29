package density

// 文件职责：对照重建与复用两条球面采样路径，覆盖多输入合流、坏坐标和失败缓存。
// 使用：固定不同坐标系、稀疏记录和非带记录；边界：只检验离线采样和邻接一致性，不表示游戏实测。

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"sync"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// projectionFixture 职责：创建固定编号的侧入与正向带；使用：交换两条输入的世界位置；边界：入口连接身份不随坐标交换。
func projectionFixture() ([]blueprint.Building, []CargoPoint) {
	ids := []int32{9000, 11, 480, 2, 18, 90, 103, 505, 167, 78, 2805, 619}
	records := make([]blueprint.Building, len(ids))
	points := make([]CargoPoint, len(ids))
	for i, id := range ids {
		records[i] = blueprint.Building{Index: id, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: -1}
		if i < len(ids)-1 {
			records[i].OutputObjIdx = ids[i+1]
		}
		points[i] = CargoPoint{float64(i - 5), 200, 0}
	}
	records[10].OutputObjIdx = ids[5]
	points[10] = CargoPoint{0, 200, -1}
	records[11].ItemID, records[11].ModelIndex = 2201, 44
	points[11] = CargoPoint{}
	return records, points
}

// TestCargoProjectionMatchesFresh 职责：确认位置缓存和主路重判一致；使用：轮换正入、侧入、歧义及非有限坏点；边界：重新生成失败时上一轮不得部分更新。
func TestCargoProjectionMatchesFresh(t *testing.T) {
	records, x := projectionFixture()
	p, err := NewCargoProjection(records, x)
	if err != nil {
		t.Fatal(err)
	}
	old := p.sampler.belt(90).path
	var switched, ambiguous bool
	for step := 0; step < 40; step++ {
		pts := append([]CargoPoint(nil), x...)
		switch step % 4 {
		case 1:
			pts[4], pts[10] = pts[10], pts[4]
		case 2:
			pts[10] = pts[4]
		case 3:
			for i := 0; i < 10; i++ {
				pts[i][1] += .2
				pts[i][2] = .1 * float64(i)
			}
		}
		if err = p.Reproject(pts); err != nil {
			t.Fatal(err)
		}
		ref, e := NewCargoSampler(records, pts)
		if e != nil {
			t.Fatal(e)
		}
		for _, r := range records[:11] {
			a, ae := p.sampler.PathIdentity(r.Index)
			b, be := ref.PathIdentity(r.Index)
			if !reflect.DeepEqual(a, b) || fmt.Sprint(ae) != fmt.Sprint(be) {
				t.Fatalf("落点 %d 带 %d 的主路改变", step, r.Index)
			}
			for off := -4; off <= 4; off += 2 {
				v, ve := p.ResolveAt(r.Index, off)
				w, we := ref.ResolveAt(r.Index, off)
				if v != w || fmt.Sprint(ve) != fmt.Sprint(we) {
					t.Fatalf("落点 %d 带 %d 偏移 %d 单点不一致", step, r.Index, off)
				}
				l, le := p.PickupWindowAt(r.Index, off)
				m, me := ref.PickupWindowAt(r.Index, off)
				if l != m || fmt.Sprint(le) != fmt.Sprint(me) {
					t.Fatalf("落点 %d 带 %d 偏移 %d 取货窗口不一致", step, r.Index, off)
				}
			}
		}
		current := p.sampler.belt(90).path
		switched = switched || current.err == nil && old.err == nil && old.previous != current.previous
		ambiguous = ambiguous || current.err != nil
	}
	if !switched || !ambiguous {
		t.Fatalf("主路切换=%v，歧义覆盖=%v", switched, ambiguous)
	}
	first, e := p.ResolveAt(480, 0)
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range []CargoPoint{{}, {math.NaN(), 1, 1}, {1, math.Inf(1), 1}} {
		pts := append([]CargoPoint(nil), x...)
		pts[1][1] = 190
		pts[9] = bad
		if err = p.Reproject(pts); !errors.Is(err, ErrCargoGeometry) {
			t.Fatalf("错误坐标未拒绝 %v", bad)
		}
		if next, err := p.ResolveAt(480, 0); err != nil || next != first {
			t.Fatalf("失败投影污染有效状态 %v", err)
		}
	}
	if err = p.Reproject(x[:10]); !errors.Is(err, ErrCargoGeometry) {
		t.Fatalf("漏检记录数 %v", err)
	}
}

// TestCargoProjectionIsolation 职责：确保切换和读取状态互斥；使用：并发检查单个结果来自完整投影；边界：不跨落点组合证据。
func TestCargoProjectionIsolation(t *testing.T) {
	records, a := projectionFixture()
	b := append([]CargoPoint(nil), a...)
	for i := range b {
		b[i][1] += 3
	}
	p, err := NewCargoProjection(records, a)
	if err != nil {
		t.Fatal(err)
	}
	ref, e := NewCargoSampler(records, b)
	if e != nil {
		t.Fatal(e)
	}
	x, xe := p.ResolveAt(480, 0)
	y, ye := ref.ResolveAt(480, 0)
	if xe != nil || ye != nil || x == y {
		t.Fatal("独立投影没有区分度")
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 70; j++ {
				if i%2 == 0 {
					pts := a
					if j%2 == 1 {
						pts = b
					}
					if err := p.Reproject(pts); err != nil {
						t.Error(err)
						return
					}
				} else {
					sample, err := p.ResolveAt(480, 0)
					if err != nil || sample != x && sample != y {
						t.Error("混合落点")
						return
					}
				}
			}
		}()
	}
	wg.Wait()
}

// BenchmarkCargoProjection 职责：测量单图多落点在同一硬件下的重建成本；使用：等量记录、坐标和采样请求；边界：不包含上层几何检查。
func BenchmarkCargoProjection(b *testing.B) {
	const n = 2048
	records := make([]blueprint.Building, n)
	var pts [2][]CargoPoint
	pts[0], pts[1] = make([]CargoPoint, n), make([]CargoPoint, n)
	for i := range records {
		next := int32(i + 1)
		if i%32 == 31 {
			next = -1
		}
		records[i] = blueprint.Building{Index: int32(i), ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: next}
		for k := range pts {
			pts[k][i] = CargoPoint{float64(i % 32), 200, float64(i/32 + k)}
		}
	}
	b.Run("fresh", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			s, err := NewCargoSampler(records, pts[i%2])
			if err != nil {
				b.Fatal(err)
			}
			for j := int32(8); j < n; j += 32 {
				if _, err := s.PickupWindowAt(j, 0); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("reproject", func(b *testing.B) {
		p, err := NewCargoProjection(records, pts[0])
		if err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := p.Reproject(pts[i%2]); err != nil {
				b.Fatal(err)
			}
			for j := int32(8); j < n; j += 32 {
				if _, err := p.PickupWindowAt(j, 0); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}
