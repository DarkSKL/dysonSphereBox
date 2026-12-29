package exact

// 文件职责：验证精确数的文本读写和舍入边界。使用：将快速路径与大整数余数及标准库的舍入结果对照。边界：测试仅生成受控有理数，不依赖导出格式自身计算期望值。

import (
	"math"
	"math/big"
	"math/rand"
	"strings"
	"testing"
)

// decimalOracle 职责：构造独立的十进制期望值；使用：以整除检测求有限小数位数，再按约定舍入；边界：只对规范分数与较小展示位数使用。
func decimalOracle(v *big.Rat, scale int) string {
	if v == nil || v.Sign() == 0 {
		return "0"
	}
	rem := new(big.Int).Abs(v.Num())
	for i := 0; i <= MaxTerminatingDecimalScale; i++ {
		if rem.Mod(rem, v.Denom()).Sign() == 0 {
			scale = i
			break
		}
		rem.Mul(rem, big.NewInt(10))
	}
	s := v.FloatString(max(scale, 0))
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}

// TestStoredDecimalAgainstOracle 职责：覆盖循环小数、有限展开、跨越小数点的进位和大数；使用：对照独立算法并回读规范分数字段；边界：正负数、零值均不修改输入。
func TestStoredDecimalAgainstOracle(t *testing.T) {
	cases := []*big.Rat{nil, new(big.Rat), big.NewRat(0, 1), big.NewRat(math.MinInt64, 3), big.NewRat(math.MaxInt64, 11), big.NewRat(1, 1<<36), big.NewRat(1, 1<<37), big.NewRat(1, 1<<61), big.NewRat(7, 3125), big.NewRat(1, 3), big.NewRat(-1, 333333), big.NewRat(9999998, 9999999), big.NewRat(-9999998, 9999999), big.NewRat(99999998, 9999999)}
	for _, s := range []string{"199999999999999999999999/200000000000000000000000", "-987654321012345678901234567890123456789/10000000000000000000000000000000000001", "-5/18446744073709551616", "5/1844674407370955161", "13/1844674407370955162", "11/18446744073709551615"} {
		n, ok := new(big.Rat).SetString(s)
		if !ok {
			t.Fatal(s)
		}
		cases = append(cases, n)
	}
	rng := rand.New(rand.NewSource(82621))
	for i := 0; i < 1200; i++ {
		cases = append(cases, big.NewRat(rng.Int63n(20001)-10000, rng.Int63n(4096)+1), big.NewRat(int64(rng.Uint64()), rng.Int63n(1<<60)+1))
	}
	for _, v := range cases {
		old := Clone(v)
		for _, scale := range []int{-3, 0, 1, 2, 7, 18, 35, 36, 37, 58} {
			if a, b := FormatDecimal(v, scale), decimalOracle(old, scale); a != b {
				t.Fatalf("%s 精度 %d：得到 %q，预期 %q", old, scale, a, b)
			}
		}
		dto := FromRat(v)
		if dto.Numerator != old.Num().String() || dto.Denominator != old.Denom().String() || dto.Decimal != decimalOracle(old, DecimalDisplayScale) {
			t.Fatalf("快照发生漂移：%v", dto)
		}
		back, err := ParseRational(dto)
		if err != nil || back.Cmp(old) != 0 {
			t.Fatalf("无法还原 %v：%v", dto, err)
		}
		back.SetInt64(-712)
		if v != nil && v.Cmp(old) != 0 {
			t.Fatalf("回读修改了原分数 %v", old)
		}
	}
}

// TestStoredRationalRejectsNonCanonical 职责：阻止快速回读接受未约分及不一致文本；使用：小整数与跨越位宽限制的异常样本；边界：字段两端空白及缺省十进制仍按契约放行。
func TestStoredRationalRejectsNonCanonical(t *testing.T) {
	for _, bad := range []*Rational{
		nil, {}, {"0", "0", "0"}, {"1", "-2", ""}, {"1", "02", "0.5"}, {"-0", "1", ""}, {"-", "1", ""}, {"01", "1", "1"}, {"+2", "1", "2"}, {"1", "2", "0.50"}, {"1", "2", "0.49"}, {"2", "4", "0.5"}, {"10_000", "1", "10000"}, {"５", "1", "5"},
		{"999999999999999999", "999999999999999999", "1"}, {"1020304050607080901230", "10", ""}, {strings.Repeat("8", MaxStoredDigits), "1", ""}, {"1", strings.Repeat("9", MaxStoredDigits+1), ""},
	} {
		if _, err := ParseRational(bad); err == nil {
			t.Fatalf("错误放行 %v", bad)
		}
	}
	for _, dto := range []*Rational{{" 1 ", " 2 ", " 0.5 "}, {"-1", "2", ""}, {"999999999999999999", "1", ""}, {"-9223372036854775808", "1", ""}} {
		if _, err := ParseRational(dto); err != nil {
			t.Fatalf("不应拒绝 %v：%v", dto, err)
		}
	}
}

// BenchmarkStoredRational 职责：独立观察序列化和校验开销；使用：循环处理原料、百分率、成本及极大分数；边界：无共享数值缓存，不计网络与求解耗时。
func BenchmarkStoredRational(b *testing.B) {
	values := []*big.Rat{big.NewRat(60, 1), big.NewRat(19, 20), big.NewRat(1035, 8), big.NewRat(-900, 7), big.NewRat(1, 3), big.NewRat(math.MinInt64, 13)}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := ParseRational(FromRat(values[i%len(values)])); err != nil {
			b.Fatal(err)
		}
	}
}
