package exact

// 文件职责：把共享精确运算与标准库任意精度结果对照，并核对所有权。
// 使用：覆盖 nil、负数、极大分数和溢出单字的交叉乘积；边界：压力数据使用固定种子，不改变运行时计算。

import (
	"math/big"
	"math/rand"
	"sync"
	"testing"
)

// TestExactCompareCrossProducts 职责：核对包含高位进位与符号的比较；使用：逐对与独立副本比较；边界：64 位边缘、超长分母和有符号值都需精确。
func TestExactCompareCrossProducts(t *testing.T) {
	values := []*big.Rat{nil, Zero(), Int(0), Int(-1), One(), Frac(19, 20), Frac(20, 19)}
	for _, s := range []string{"18446744073709551615/18446744073709551614", "18446744073709551614/18446744073709551613", "18446744073709551616/123", "1/340282366920938463463374607431768211457", "-9999999999999999999999999999999/29"} {
		v, ok := new(big.Rat).SetString(s)
		if !ok {
			t.Fatal(s)
		}
		values = append(values, v)
	}
	check := func(a, b *big.Rat) {
		expected := Clone(a).Cmp(Clone(b))
		if actual := Cmp(a, b); actual != expected || Cmp(b, a) != -expected || Equal(a, b) != (expected == 0) {
			t.Fatalf("比较 %v 与 %v，得到 %d，预期 %d", a, b, actual, expected)
		}
	}
	for _, a := range values {
		for _, b := range values {
			check(a, b)
		}
	}
	r := rand.New(rand.NewSource(23619))
	makeRate := func() *big.Rat {
		n := new(big.Int).SetUint64(r.Uint64())
		d := new(big.Int).SetUint64(r.Uint64() | 1)
		if r.Intn(12) == 0 {
			n.Lsh(n, uint(r.Intn(600)))
		}
		if r.Intn(9) == 0 {
			d.Lsh(d, uint(r.Intn(100)))
		}
		if r.Intn(5) == 0 {
			n.Neg(n)
		}
		return new(big.Rat).SetFrac(n, d)
	}
	for i := 0; i < 15000; i++ {
		check(makeRate(), makeRate())
	}
}

// TestExactOperandsIndependent 职责：检查返回对象的深度独立性；使用：覆盖入参相同、零值和结果再次修改；边界：复用只读参数不能复用返回对象。
func TestExactOperandsIndependent(t *testing.T) {
	xs := []*big.Rat{nil, Zero(), Int(0), Int(1), Int(-5), Frac(7, 8), Frac(-23, 5), new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(19), 200))}
	for _, x := range xs {
		for _, y := range xs {
			a, b := Clone(x), Clone(y)
			check := func(got, want *big.Rat) {
				t.Helper()
				if got == nil || got.Cmp(want) != 0 {
					t.Fatalf("计算结果 %v 期望 %v", got, want)
				}
				got.SetFrac64(101, 23)
				if Clone(x).Cmp(a) != 0 || Clone(y).Cmp(b) != 0 {
					t.Fatalf("入参被回写 %v %v", x, y)
				}
			}
			check(Add(x, y), new(big.Rat).Add(a, b))
			check(Sub(x, y), new(big.Rat).Sub(a, b))
			check(Mul(x, y), new(big.Rat).Mul(a, b))
			check(Neg(x), new(big.Rat).Neg(a))
			check(Abs(x), new(big.Rat).Abs(a))
			if a.Cmp(b) <= 0 {
				check(Min(x, y), a)
				check(Max(x, y), b)
			} else {
				check(Min(x, y), b)
				check(Max(x, y), a)
			}
			z, err := Quo(x, y)
			if b.Sign() == 0 {
				if err == nil || z != nil {
					t.Fatal("零除未拒绝")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				check(z, new(big.Rat).Quo(a, b))
				check(MustQuo(x, y), new(big.Rat).Quo(a, b))
			}
		}
	}
	for i := -700; i <= 700; i++ {
		x := Frac(int64(i), 8)
		if CeilInt(x).Int64() != int64((i+800+7)/8-100) || FloorInt(x).Int64() != int64((i+800)/8-100) {
			t.Fatalf("取整错误 %v", x)
		}
		rounded := (i + 4) / 8
		if i < 0 {
			rounded = (i - 4) / 8
		}
		if RoundHalfAwayFromZeroInt(x).Int64() != int64(rounded) || x.Cmp(Frac(int64(i), 8)) != 0 {
			t.Fatalf("四舍五入或输入错误 %v", x)
		}
	}
}

// TestExactConcurrentOperands 职责：并发读取同一批精确流量；使用：配合竞态检查捕捉共享写入；边界：调用方仍需保证发布后输入不可变。
func TestExactConcurrentOperands(t *testing.T) {
	a, b := Frac(189, 8), Frac(81, 25)
	var workers sync.WaitGroup
	for range 12 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for range 1000 {
				if Cmp(MustQuo(Mul(a, b), b), a) != 0 || Cmp(a, b) != 1 {
					t.Error("并发读取得到错误值")
					return
				}
			}
		}()
	}
	workers.Wait()
}

// BenchmarkExactRateCompare 职责：测量常用分数比较的分配；使用：固定非整数比例；边界：大分数仍按任意精度处理。
func BenchmarkExactRateCompare(b *testing.B) {
	a, c := Frac(243, 8), Frac(2197, 36)
	b.ReportAllocs()
	for b.Loop() {
		if Cmp(a, c) >= 0 {
			b.Fatal("顺序错误")
		}
	}
}
