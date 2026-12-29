package throughput

// 文件职责：检验大图余量复核的叶子消元与通用残量图完全一致。
// 使用：用确定性森林覆盖跨支路供需、反向边与不可达端点。
// 边界：只验证整数流，实际配方、设备和变档规则仍由其他测试处理。

import (
	"context"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// TestBranchFlowAgreesWithNetwork 职责：对随机森林核对成功、失败和每条弧的最终残量。
// 使用：由已知流反推供需，再删减部分容量制造瓶颈。
// 边界：森林上任意两个可行流之差为零，故可逐边比较。失败时原图必须未动。
func TestBranchFlowAgreesWithNetwork(t *testing.T) {
	random := rand.New(rand.NewPCG(173, 527))
	var okCount, badCount int
	for trial := range 1800 {
		n := 2 + random.IntN(51)
		g := newNetwork(n)
		supply := make([]int64, n+2)
		for i := 2; i < len(supply); i++ {
			g.node()
			if i == 2 || i > 3 && random.IntN(7) == 0 {
				continue
			}
			a, b := i, 2+random.IntN(i-2)
			if random.IntN(2) == 0 {
				a, b = b, a
			}
			f := int64(random.IntN(12))
			if i == 3 {
				f++
			}
			c := f + int64(random.IntN(4))
			if trial%2 != 0 && f > 0 && (i == 3 || random.IntN(4) == 0) {
				c = f - 1
			}
			g.add(a, b, c, 0)
			supply[a] += f
			supply[b] -= f
		}
		for i := 2; i < len(supply); i++ {
			// 同一点允许同时取料和供料，源汇弧都必须满载。
			extra := int64(random.IntN(4))
			if n := max(supply[i], 0) + extra; n > 0 {
				g.add(g.source, i, n, 0)
			}
			if n := max(-supply[i], 0) + extra; n > 0 {
				g.add(i, g.sink, n, 0)
			}
		}
		before := slices.Clone(g.edges)
		baseline := *g
		baseline.edges = slices.Clone(before)
		_, want := baseline.solve(t.Context())
		ok, decided := g.branchFlow(t.Context())
		if !decided || ok != want || ok != (trial%2 == 0) {
			t.Fatalf("森林 %d 的判断不一致 %v/%v，通用流 %v", trial, ok, decided, want)
		}
		if ok {
			okCount++
			if !g.balanced() || !slices.Equal(g.edges, baseline.edges) {
				t.Fatalf("森林 %d 的可行流不一致", trial)
			}
		} else {
			badCount++
			if !slices.Equal(g.edges, before) {
				t.Fatalf("失败的森林 %d 改写了残量", trial)
			}
		}
	}
	if okCount == 0 || badCount == 0 {
		t.Fatal("没有覆盖两种结果")
	}
}

// TestBranchFlowDeclinesSafely 职责：保护非树、异常拓扑与大整数的通用复核路径。
// 使用：确认中止、未知和确定失败都不污染已有网络。边界：预算中断不作为不可行的证据。
func TestBranchFlowDeclinesSafely(t *testing.T) {
	for _, name := range []string{"cycle", "parallel", "upgrade", "used", "self", "reverse", "overflow", "cancel", "aggregate", "disconnected", "backwards"} {
		t.Run(name, func(t *testing.T) {
			g := newNetwork(4)
			a, b, c := g.node(), g.node(), g.node()
			g.add(g.source, a, 4, 0)
			g.add(a, b, 8, 0)
			g.add(b, c, 8, 0)
			g.add(c, g.sink, 4, 0)
			ctx := t.Context()
			known := false
			switch name {
			case "cycle":
				g.add(c, a, 1, 0)
			case "parallel":
				g.add(a, b, 2, 0)
			case "upgrade":
				g.add(a, c, 1, 1)
			case "used":
				g.edges[3].remaining = 1
			case "self":
				g.add(a, a, 1, 0)
			case "reverse":
				g.add(a, g.source, 2, 0)
			case "overflow":
				g.add(g.source, a, math.MaxInt64, 0)
			case "cancel":
				next, cancel := context.WithCancel(ctx)
				cancel()
				ctx = next
			case "aggregate":
				g.add(g.source, b, math.MaxInt64, 0)
			case "disconnected":
				g.add(g.node(), g.sink, 3, 0)
				known = true
			case "backwards":
				g.add(g.source, c, 6, 0)
				g.add(a, g.sink, 6, 0)
				known = true
			}
			before := slices.Clone(g.edges)
			ok, decided := g.branchFlow(ctx)
			if ok || decided != known || !slices.Equal(before, g.edges) {
				t.Fatalf("未安全保留残量或结论 %v/%v", ok, decided)
			}
		})
	}
}
