package throughput

// 文件职责：独立验证残量求流和分流保护。使用：与小图穷举割逐例比较。边界：不把可行流当作游戏模拟或最少换档证明。

import (
	"context"
	"math/big"
	"math/rand/v2"
	"testing"
)

// TestNetworkAgainstCuts 职责：验证有向图可行性与是否必须加档。使用：枚举所有源汇割，包括平行边、反边和环。边界：只比较可行性，不依赖某条增广路径。
func TestNetworkAgainstCuts(t *testing.T) {
	random := rand.New(rand.NewPCG(451, 937))
	for trial := 0; trial < 1000; trial++ {
		n := 2 + random.IntN(7)
		g := newNetwork(n)
		for range n {
			g.node()
		}
		need := int64(1 + random.IntN(17))
		g.add(g.source, 2, need, 0)
		g.add(n+1, g.sink, need, 0)
		for k := random.IntN(n * n * 2); k > 0; k-- {
			i, j := 2+random.IntN(n), 2+random.IntN(n)
			if i != j {
				g.add(i, j, int64(random.IntN(10)), random.IntN(2))
			}
		}
		feasible := [2]bool{true, true}
		for mask := 1; mask < 1<<(n-1); mask += 2 {
			var cut [2]int64
			for i := 4; i < len(g.edges); i += 2 {
				a, b := g.edges[i^1].to-2, g.edges[i].to-2
				if mask&(1<<a) != 0 && mask&(1<<b) == 0 {
					cut[g.edges[i].cost] += g.edges[i].remaining
				}
			}
			feasible[0] = feasible[0] && cut[0] >= need
			feasible[1] = feasible[1] && cut[0]+cut[1] >= need
		}
		paid, ok := g.solve(t.Context())
		if ok != feasible[1] || ok && (paid == feasible[0] || !g.balanced()) {
			t.Fatalf("第 %d 组源汇割 %v，增量 %v，可行 %v", trial, feasible, paid, ok)
		}
		for j := 2; j < n+2; j++ {
			var sum int64
			for i := g.head[j]; i >= 0; i = g.edges[i].next {
				if i&1 == 1 {
					sum += g.edges[i].remaining
				} else {
					sum -= g.edges[i^1].remaining
				}
			}
			if sum != 0 {
				t.Fatalf("第 %d 组节点 %d 未守恒", trial, j)
			}
		}
	}
}

// TestSharedProducerReserve 职责：保护两条生产支路。使用：同带 150 件分别供 60 与 90，局部翻倍会使前者仅分到 50。边界：对称升档仍可接受。
func TestSharedProducerReserve(t *testing.T) {
	a, b := new(withdrawal), new(withdrawal)
	a.load.SetInt64(60)
	b.load.SetInt64(90)
	for _, x := range []*withdrawal{a, b} {
		x.before.SetInt64(90)
		x.after.SetInt64(90)
	}
	if competing(map[int]*withdrawal{4: a}) {
		t.Fatal("单支路误判为争用")
	}
	branches := map[int]*withdrawal{4: a, 7: b}
	if competing(branches) {
		t.Fatal("原分流误判为争用")
	}
	b.after.SetInt64(180)
	if !competing(branches) {
		t.Fatal("漏报原支路份额下降")
	}
	a.after.SetInt64(180)
	if competing(branches) {
		t.Fatal("等比例升档不应降低支路份额")
	}
}

// TestScaleAndCancellation 职责：保护精确运算和取消。使用：检查超范围输入和提前取消。边界：不以近似流替代完整方案。
func TestScaleAndCancellation(t *testing.T) {
	c := &circuit{scale: 1}
	if !c.include(big.NewRat(1, 97)) || !c.include(big.NewRat(3, 14)) || c.units(big.NewRat(3, 14)) != 291 {
		t.Fatal("分母合并失败")
	}
	if c.include(new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Lsh(big.NewInt(1), 128))) || c.include(big.NewRat(1, 1<<61)) || c.units(big.NewRat(1<<60, 1)) != 0 {
		t.Fatal("大数被截断")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	g := newNetwork(2)
	g.add(0, 1, 1, 0)
	if _, ok := g.solve(ctx); ok {
		t.Fatal("已取消仍返回可行流")
	}
}

// TestSharedReserveEquality 职责：保护有余量的原支路不被压到临界线。使用：同带 240 件分给 60 与 180 两路。边界：不误拒绝所有分支保持同比的情况。
func TestSharedReserveEquality(t *testing.T) {
	a, b := new(withdrawal), new(withdrawal)
	a.load.SetInt64(60)
	b.load.SetInt64(180)
	a.before.SetInt64(90)
	a.after.SetInt64(90)
	b.before.SetInt64(180)
	b.after.SetInt64(270)
	branches := map[int]*withdrawal{1: a, 2: b}
	if !competing(branches) {
		t.Fatal("漏判从有余量到恰好满载的旧支路")
	}
	b.before.SetInt64(270)
	if competing(branches) {
		t.Fatal("原分流比例完全不变不应误拒")
	}
}
