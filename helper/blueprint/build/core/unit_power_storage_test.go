package build

// 文件职责：复核预置供电的格点顺序、分批临时存储和拒绝路径。
// 使用：核心包测试。边界：与独立的新建求解器逐项对照，不用耗时差异替代几何检查。

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"
)

// TestUnitPowerOffsetOrder 职责：复核不同半径下的候选偏移和并列顺序。
// 使用：对照从前的逐环全平面枚举。边界：原有二十处优先位置在半径不足时也保留。
func TestUnitPowerOffsetOrder(t *testing.T) {
	var batch unitPowerStorage
	for _, radius := range []float64{0, .001, 4.5, 7, 7, 8, 9.01, 4.5} {
		want := []vector{{4, 4, 0}, {-4, 4, 0}, {4, -4, 0}, {-4, -4, 0}, {0, 4, 0}, {0, -4, 0}, {4, 0, 0}, {-4, 0, 0}, {6, 0, 0}, {-6, 0, 0}, {0, 6, 0}, {0, -6, 0}, {5, 3, 0}, {-5, 3, 0}, {5, -3, 0}, {-5, -3, 0}, {3, 5, 0}, {-3, 5, 0}, {3, -5, 0}, {-3, -5, 0}}
		seen := map[vector]bool{}
		for _, v := range want {
			seen[v] = true
		}
		limit := int(math.Ceil(radius / planarGridLength * 2))
		for ring := 0; ring <= limit; ring++ {
			for x := -ring; x <= ring; x++ {
				for y := -ring; y <= ring; y++ {
					if absInt(x) != ring && absInt(y) != ring {
						continue
					}
					v := vector{float64(x) / 2, float64(y) / 2, 0}
					if seen[v] || math.Hypot(v.x, v.y)*planarGridLength > radius-1e-4 {
						continue
					}
					seen[v] = true
					want = append(want, v)
				}
			}
		}
		if got := batch.offsetsFor(radius); !reflect.DeepEqual(got, want) {
			t.Fatalf("半径 %g 格点或顺序不一致", radius)
		}
	}
}

// TestUnitPowerIndependentDomains 职责：对照不同规模、不同坐标及不同半径下的完整选择域、互斥表和最终塔位。
// 使用：在相邻成功批次间插入取消、过期和无可行位置的批次。边界：比较所有候选而非只检查选中塔数。
func TestUnitPowerIndependentDomains(t *testing.T) {
	run := func(ctx context.Context, batch *unitPowerStorage, k int) (*connectedPowerSolver, error) {
		t.Helper()
		policy := DefaultLayoutSearchPolicy()
		b := &builder{models: map[int]int16{2201: 44}, generationCtx: ctx, policy: &assemblyPolicy{search: &policy}}
		idx, err := newConnectedPowerIndex(ctx, b)
		if err != nil {
			return nil, err
		}
		idx.units = batch
		if k%2 == 0 {
			idx.coverRadius *= .9
		}
		var consumers []connectedPowerConsumer
		for i := 0; i < 1+(k+8)%5; i++ {
			v := vector{x: float64(i*9 + k), y: float64(k - 3)}
			world, err := connectedPowerWorld(v)
			if err != nil {
				t.Fatal(err)
			}
			consumers = append(consumers, connectedPowerConsumer{center: v, world: world, entity: &placed{}})
		}
		offsets := batch.offsetsFor(idx.coverRadius)
		if k == 4 {
			offsets = nil
		}
		solver, err := findConnectedPower(idx, consumers, offsets)
		if solver != nil {
			solver.index = nil
		}
		return solver, err
	}
	var batch unitPowerStorage
	for k := 0; k < 9; k++ {
		ctx := context.Background()
		switch k {
		case 2:
			c, stop := context.WithCancel(ctx)
			stop()
			ctx = c
		case 5:
			c, stop := context.WithDeadline(ctx, time.Unix(0, 0))
			defer stop()
			ctx = c
		}
		want, err0 := run(ctx, nil, k)
		got, err1 := run(ctx, &batch, k)
		if fmt.Sprint(err0) != fmt.Sprint(err1) || !reflect.DeepEqual(got, want) {
			t.Fatalf("批次 %d 求解域或返回错误变化 %v / %v", k, err0, err1)
		}
		expectedFailure := k == 2 || k == 4 || k == 5
		if (err1 != nil) != expectedFailure {
			t.Fatalf("批次 %d 返回错误 %v", k, err1)
		}
	}
}

// TestUnitPowerSeparatePages 职责：验证临时冲突页在同一轮只会借出一次。
// 使用：页面填充、重新借用和扩容。边界：复用的是可写空间，旧值不作为候选结果。
func TestUnitPowerSeparatePages(t *testing.T) {
	var storage unitPowerStorage
	for _, n := range []int{32, 64, 31, 2048, 128} {
		storage.used = 0
		a := append(storage.conflictPage(n), 1)
		b := append(storage.conflictPage(n), 2)
		if a[0] != 1 || b[0] != 2 || cap(a) < n || cap(b) < n {
			t.Fatalf("容量 %d 的页面互相覆盖", n)
		}
	}
}
