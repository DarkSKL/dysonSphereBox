package quant

// 文件职责：校验稀疏枢轴与目标回代的精确性。使用：与按分式定义逐格求值的独立对照比较。边界：测试不共用求解器临时对象，不改变生产迭代顺序。

import (
	"context"
	"math/big"
	"math/rand"
	"testing"
)

// TestExactSparsePivot 职责：对照主行、其他行和右端项的逐格枢轴结果；使用：固定随机种子覆盖正负单位、分数和稀疏行；边界：逐项复核目标值及约化成本，不用近似比较。
func TestExactSparsePivot(t *testing.T) {
	rng := rand.New(rand.NewSource(6935))
	value := func() *big.Rat {
		if rng.Intn(4) != 0 {
			return new(big.Rat)
		}
		return big.NewRat(int64(rng.Intn(51)-25), int64(rng.Intn(17)+1))
	}
	for k := 0; k < 256; k++ {
		m, n := 1+rng.Intn(9), 10+rng.Intn(20)
		p, q := rng.Intn(m), rng.Intn(n)
		tab := exactTableau{ctx: context.Background(), rows: make([][]*big.Rat, m), basic: make([]int, m), totalCols: n}
		old := make([][]*big.Rat, m)
		for i := range tab.rows {
			tab.basic[i] = i
			tab.rows[i] = make([]*big.Rat, n+1)
			old[i] = make([]*big.Rat, n+1)
			for j := range old[i] {
				v := value()
				if i == p && j == q {
					v = []*big.Rat{big.NewRat(1, 1), big.NewRat(-1, 1), big.NewRat(37, 9), big.NewRat(-29, 17)}[k%4]
				}
				old[i][j] = v
				tab.rows[i][j] = new(big.Rat).Set(v)
			}
		}
		if err := tab.pivot(p, q); err != nil {
			t.Fatal(err)
		}
		if tab.basic[p] != q || tab.iterations != 1 {
			t.Fatal("基变量或迭代计数错误")
		}
		for i, row := range tab.rows {
			for j, actual := range row {
				expected := new(big.Rat).Quo(old[p][j], old[p][q])
				if i != p {
					expected.Sub(old[i][j], expected.Mul(expected, old[i][q]))
				}
				if actual.Cmp(expected) != 0 {
					t.Fatalf("第 %d 轮 (%d,%d) 得到 %s，期望 %s", k, i, j, actual, expected)
				}
			}
		}
		costs := make([]*big.Rat, n)
		for j := range costs {
			costs[j] = value()
		}
		objective, rc := tab.computeObjective(costs)
		for j := 0; j <= n; j++ {
			sum := new(big.Rat)
			for i, col := range tab.basic {
				sum.Add(sum, new(big.Rat).Mul(costs[col], tab.rows[i][j]))
			}
			if j == n {
				if sum.Cmp(objective) != 0 {
					t.Fatal("目标值不符")
				}
			} else if sum.Sub(costs[j], sum).Cmp(rc[j]) != 0 {
				t.Fatal("约化成本不符")
			}
		}
	}
}

// TestExactTableauIndependentCosts 职责：核对两阶段求解、精确次级择优和调用间隔离；使用：含大于等于、负右端、重复等式及松弛变量；边界：返回值和输入均不得与工作表共享可写分数。
func TestExactTableauIndependentCosts(t *testing.T) {
	one, zero := big.NewRat(1, 1), new(big.Rat)
	target := big.NewRat(13, 7)
	problem := exactLPSpec{
		varCount: 2,
		constraints: []exactLPConstraint{
			{name: "总量", coeffs: []*big.Rat{one, one}, sense: senseEQ, rhs: target},
			{name: "非负界", coeffs: []*big.Rat{one, zero}, sense: senseGE, rhs: zero},
			{name: "下界", coeffs: []*big.Rat{big.NewRat(-1, 1), zero}, sense: senseLE, rhs: big.NewRat(-1, 7)},
			{name: "总量副本", coeffs: []*big.Rat{one, one}, sense: senseEQ, rhs: target},
			{name: "上界", coeffs: []*big.Rat{zero, one}, sense: senseLE, rhs: big.NewRat(2, 1)},
		},
		primaryCost: []*big.Rat{one, one}, secondaryCost: []*big.Rat{one, zero},
	}
	for i := 0; i < 3; i++ {
		r, err := solveExactLP(context.Background(), problem)
		if err != nil {
			t.Fatal(err)
		}
		if r.primaryObj.RatString() != "13/7" || r.values[0].RatString() != "1/7" || r.values[1].RatString() != "12/7" {
			t.Fatalf("错误的最优解 %v", r)
		}
		r.values[0].SetInt64(91)
		r.primaryObj.SetInt64(16)
	}
	if one.RatString() != "1" || zero.Sign() != 0 || target.RatString() != "13/7" {
		t.Fatal("求解污染输入")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := solveExactLP(ctx, problem); err == nil {
		t.Fatal("已取消请求继续求解")
	}
}

// TestSparsePivotBoundaries 职责：确认枢轴仍执行零值、位宽、迭代和取消保护；使用：构造极端单行表；边界：仅要求失败，不复用半成品。
func TestSparsePivotBoundaries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		pivot, rhs *big.Rat
		ctx        context.Context
		iters      int
	}{
		{ratZero(), ratOne(), context.Background(), 0},
		{ratOne(), new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), 8192)), context.Background(), 0},
		{ratOne(), ratOne(), context.Background(), maxExactSimplexIterations},
		{ratOne(), ratOne(), ctx, 0},
	} {
		tab := exactTableau{rows: [][]*big.Rat{{tc.pivot, tc.rhs}}, basic: []int{0}, ctx: tc.ctx, totalCols: 1, iterations: tc.iters}
		if err := tab.pivot(0, 0); err == nil {
			t.Fatal("错误放行非法或已取消的枢轴")
		}
	}
}

// TestExactValidationNeverSkipsChangedText 职责：重复字段校验只允许命中完全相同的文本；使用：复核不同分母、错误小数与容量用尽后的异常；边界：不跨请求复用已经通过的结果。
func TestExactValidationNeverSkipsChangedText(t *testing.T) {
	for _, n := range []int{1, 300} {
		sample := Result{}
		for i := 1; i <= n; i++ {
			dto := exactFromRat(big.NewRat(int64(i), 2))
			sample.Targets = append(sample.Targets, Target{Exact: dto}, Target{Exact: dto})
		}
		if err := validateResultDTO(sample); err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []*ExactNumber{
			{Numerator: "1", Denominator: "2", Decimal: "0.6"},
			{Numerator: "1", Denominator: "3", Decimal: "0.5"},
			{Numerator: "2", Denominator: "2", Decimal: "0.5"},
		} {
			sample.PowerMWExact = nil
			sample.RawInputs = []ItemRate{{Exact: invalid}}
			if err := validateResultDTO(sample); err == nil {
				t.Fatalf("重复检查误放非法字段 %v", invalid)
			}
		}
	}
}
