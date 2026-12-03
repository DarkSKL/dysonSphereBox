package exact

// 文件职责：独立验证 utils/exact 的词法解析、最简分数校验、无损取整、边界限幅与 1-ULP 兼容投影一致性。
// 使用：由 go test ./utils/exact 运行；边界：纯单元测试，不依赖任何业务模块。

import (
	"math"
	"math/big"
	"strings"
	"testing"
)

// TestParseAndFormatRational 职责：覆盖常见整数、有限小数、无限循环分数、科学计数法及非法词法拒绝场景。
func TestParseAndFormatRational(t *testing.T) {
	valid := []struct {
		in      string
		wantNum string
		wantDen string
		wantDec string
	}{
		{"0", "0", "1", "0"},
		{"-0.000", "0", "1", "0"},
		{"59/60", "59", "60", "0.983333333333333333"},
		{"1/60", "1", "60", "0.016666666666666667"},
		{"3600/7", "3600", "7", "514.285714285714285714"},
		{"1e-12", "1", "1000000000000", "0.000000000001"},
		{"+15.0000000000000000001", "150000000000000000001", "10000000000000000000", "15.0000000000000000001"},
		{"-0.125", "-1", "8", "-0.125"},
	}
	for _, tc := range valid {
		r, err := ParseRat(tc.in)
		if err != nil {
			t.Fatalf("ParseRat(%q) failed: %v", tc.in, err)
		}
		dto := FromRat(r)
		if dto.Numerator != tc.wantNum || dto.Denominator != tc.wantDen || dto.Decimal != tc.wantDec {
			t.Fatalf("ParseRat(%q) => %+v, want %s/%s (%s)", tc.in, dto, tc.wantNum, tc.wantDen, tc.wantDec)
		}
		roundTrip, err := ParseRational(dto)
		if err != nil || roundTrip.Cmp(r) != 0 {
			t.Fatalf("ParseRational round-trip failed for %q: %v", tc.in, err)
		}
	}

	invalid := []string{"", " ", "1p2", "0x10", "1_000", "1/0", "1/-2", "1/2/3", "1e101", "abc", strings.Repeat("1", MaxTextLength+1)}
	for _, bad := range invalid {
		if _, err := ParseRat(bad); err == nil {
			t.Fatalf("ParseRat(%q) expected error, got nil", bad)
		}
	}
}

// TestRoundingAndBounds 职责：核验纯 big.Int 向上、向下、四舍五入取整在精确整数与 1e-19 扰动边界的零漂移性。
func TestRoundingAndBounds(t *testing.T) {
	if got := CeilInt(Frac(360, 360)); got.Int64() != 1 {
		t.Fatalf("CeilInt(1) = %v, want 1", got)
	}
	tinyOver, _ := ParseRat("360.000000000001")
	lanes := CeilInt(MustQuo(tinyOver, Int(360)))
	if lanes.Int64() != 2 {
		t.Fatalf("CeilInt((360+1e-12)/360) = %v, want 2", lanes)
	}
	reformingOver, _ := ParseRat("15.0000000000000000001")
	machines := CeilInt(MustQuo(reformingOver, Int(15)))
	if machines.Int64() != 2 {
		t.Fatalf("CeilInt((15+1e-19)/15) = %v, want 2", machines)
	}
	if got := FloorInt(MustQuo(Int(360), Int(30))); got.Int64() != 12 {
		t.Fatalf("FloorInt(360/30) = %v, want 12", got)
	}
	if got := FloorInt(MustQuo(Int(360), MustQuo(tinyOver, Int(12)))); got.Int64() != 11 {
		t.Fatalf("FloorInt(360/(30+eps)) = %v, want 11", got)
	}
	if got := FloorInt(Frac(-1, 2)); got.Int64() != -1 {
		t.Fatalf("FloorInt(-1/2) = %v, want -1", got)
	}
	if got := CeilInt(Frac(-1, 2)); got.Int64() != 0 {
		t.Fatalf("CeilInt(-1/2) = %v, want 0", got)
	}
	// 监测器 0.05 * 10 = 0.5 远离零进一为 1；0.0499999999999 * 10 < 0.5 为 0。
	if got, err := RoundHalfAwayFromZeroInt32(Frac(1, 2)); err != nil || got != 1 {
		t.Fatalf("RoundHalfAwayFromZeroInt32(1/2) = %d, %v", got, err)
	}
	if got, err := RoundHalfAwayFromZeroInt32(Frac(499999999999, 1000000000000)); err != nil || got != 0 {
		t.Fatalf("RoundHalfAwayFromZeroInt32(<0.5) = %d, %v", got, err)
	}
	if _, err := CeilInt32(Int(math.MaxInt32 + 1)); err == nil {
		t.Fatalf("CeilInt32 expected overflow error")
	}
}

// TestFloatMatchesAndMinCap 职责：核验 1-ULP 兼容投影、±MaxFloat64 有限边界及无哨兵 MinCap。
func TestFloatMatchesAndMinCap(t *testing.T) {
	// 59/60 与 1/60 的 15-ULP 蓝图旧漂移必须被严格拒绝。
	margin := Frac(1, 60)
	if !FloatMatches(Float64(margin), margin) {
		t.Fatalf("exact projection of 1/60 must match")
	}
	a, b := 59.0, 60.0
	drifted := 1.0 - a/b
	if FloatMatches(drifted, margin) {
		t.Fatalf("15-ULP drifted float %g must not match 1/60", drifted)
	}
	maxRat, err := FromFloat(math.MaxFloat64)
	if err != nil {
		t.Fatalf("FromFloat(MaxFloat64): %v", err)
	}
	if !FloatMatches(math.MaxFloat64, maxRat) || !FloatMatches(math.Nextafter(math.MaxFloat64, 0), maxRat) {
		t.Fatalf("MaxFloat64 1-ULP check failed")
	}
	if FloatMatches(math.Inf(1), maxRat) || FloatMatches(math.NaN(), maxRat) {
		t.Fatalf("non-finite float must never match")
	}
	// MinCap 替代 math.Inf(1) 哨兵。
	var capLimit *big.Rat
	capLimit = MinCap(capLimit, Frac(3600, 7))
	capLimit = MinCap(capLimit, Int(1800))
	if !Equal(capLimit, Frac(3600, 7)) {
		t.Fatalf("MinCap = %v, want 3600/7", capLimit)
	}
	if CanonicalKey(nil) != "0/1" || CanonicalKey(Frac(2, 4)) != "1/2" {
		t.Fatalf("CanonicalKey unexpected")
	}
	// CloneRational / EqualRational
	orig := FromRat(Frac(59, 60))
	cp := CloneRational(orig)
	if cp == orig || !EqualRational(orig, cp) {
		t.Fatalf("CloneRational must deep copy")
	}
	cp.Numerator = "58"
	if EqualRational(orig, cp) {
		t.Fatalf("EqualRational must detect mutation")
	}
}
