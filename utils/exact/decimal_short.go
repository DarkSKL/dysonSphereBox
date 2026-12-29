package exact

// 文件职责：减少物流账本中小整数分数的解析和十进制格式化分配。使用：只由精确数值契约的读写入口调用。边界：不接收浮点近似，超出本机整数范围由任意精度路径处理。

import (
	"math"
	"math/big"
	"strconv"
)

// storedRat 职责：从校验过字符的十进制分子分母构造分数；使用：ParseRational 的分数读取阶段；边界：仍须在外部核对位宽、规范文本和小数，分母非正时返回 nil。
func storedRat(n, d string) *big.Rat {
	if len(n) <= 18 && len(d) <= 18 {
		a, err1 := strconv.ParseInt(n, 10, 64)
		b, err2 := strconv.ParseInt(d, 10, 64)
		if err1 != nil || err2 != nil || b <= 0 {
			return nil
		}
		return big.NewRat(a, b)
	}
	a, ok1 := new(big.Int).SetString(n, 10)
	b, ok2 := new(big.Int).SetString(d, 10)
	if !ok1 || !ok2 || b.Sign() <= 0 {
		return nil
	}
	return new(big.Rat).SetFrac(a, b)
}

// integerText 职责：输出规范有符号十进制；使用：常见小整数的快照、规范键与回读校验；边界：先验证 int64 可表示性，大整数交还标准库。
func integerText(v *big.Int) string {
	if v.IsInt64() {
		return strconv.FormatInt(v.Int64(), 10)
	}
	return v.String()
}

// shortDecimal 职责：用整数长除法输出有界分数的小数文本；使用：FormatDecimal 已排除零和整数；边界：不截断有限小数，余数乘十或显示位数超出缓冲上限时退回大数实现。
// 逻辑流：1. 预留符号和进位 => 2. 逐位求余，优先输出完整有限小数 => 3. 其余结果依照指定精度舍入、去尾零并消除负零。
func shortDecimal(v *big.Rat, scale int) (string, bool) {
	if !v.Num().IsInt64() || !v.Denom().IsUint64() {
		return "", false
	}
	d := v.Denom().Uint64()
	if d > math.MaxUint64/10 || d <= 1 {
		return "", false
	}
	// 先转无符号再取反，最小 int64 的绝对值也可精确表示。
	n := uint64(v.Num().Int64())
	if v.Sign() < 0 {
		n = -n
	}
	// 两位前缀、至多 20 位整数、小数点和有限展开上限。
	var space [2 + 20 + 1 + MaxTerminatingDecimalScale]byte
	buf := strconv.AppendUint(space[:2], n/d, 10)
	dot := len(buf)
	buf = append(buf, '.')
	rem := n % d
	for i := 0; i < MaxTerminatingDecimalScale && rem != 0; i++ {
		rem *= 10
		buf = append(buf, '0'+byte(rem/d))
		rem %= d
	}
	start := 2
	if rem != 0 {
		if scale > MaxTerminatingDecimalScale {
			return "", false
		}
		end := dot + 1 + max(scale, 0)
		round := rem*2 >= d
		if end < len(buf) {
			round = buf[end] >= '5'
		}
		buf = buf[:end]
		if round {
			start = incrementDecimal(buf, dot, start)
		}
	}
	for len(buf) > dot+1 && buf[len(buf)-1] == '0' {
		buf = buf[:len(buf)-1]
	}
	if len(buf) == dot+1 {
		buf = buf[:dot]
	}
	if v.Sign() < 0 && !(len(buf) == start+1 && buf[start] == '0') {
		start--
		buf[start] = '-'
	}
	return string(buf[start:]), true
}

// incrementDecimal 职责：执行无符号十进制进位；使用：仅处理 shortDecimal 预留了前导空位的工作缓冲区；边界：跨过小数点，所有数位均为 9 时向左扩展一位。
func incrementDecimal(buf []byte, dot, start int) int {
	for i := len(buf) - 1; i >= start; i-- {
		if i == dot {
			continue
		}
		if buf[i] < '9' {
			buf[i]++
			return start
		}
		buf[i] = '0'
	}
	buf[start-1] = '1'
	return start - 1
}
