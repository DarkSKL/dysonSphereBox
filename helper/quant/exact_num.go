package quant

// 文件职责：提供金融级无损有理数解析、十进制格式化、精确向上取整与喷涂精确系数；使用：求解器全链路替代中间 float64 运算；边界：仅依赖 Go 标准库 math/big，限制文本长度与位宽以防止异常输入耗尽内存。

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// 精确数值安全边界常量组：区分外部请求文本限额、内部序列化分数字长限额与有理数位宽上限，防止超长指数或位宽膨胀。
const (
	// maxExactTextLength 职责：限制单个外部请求精确数值文本最大字符数；使用：parseExactRat 入口校验；边界：超过即拒绝请求。
	maxExactTextLength = 256
	// maxExactStoredDigits 职责：限制已序列化 ExactNumber 分子分母十进制最大位数；使用：ratFromExact 回读校验；边界：与 8192 位二进制上限对齐（8192*log10(2)≈2466），确保求解器自身输出的合法有理数皆可无损回读。
	maxExactStoredDigits = 2600
	// maxExactExponent 职责：限制科学计数法指数绝对值上限；使用：parseExactRat 预检；边界：避免大指数直接膨胀 big.Int。
	maxExactExponent = 100
	// maxExactBitLen 职责：限制输入或中间有理数分子分母最大位宽；使用：输入校验与有理数单纯形保护；边界：超过即终止求解并返回错误。
	maxExactBitLen = 8192
	// exactDecimalDisplayScale 职责：定义无限循环小数展示时的十进制四舍五入精度位数；使用：formatExactDecimal；边界：仅用于 Decimal 展示字段，无损核验仍以分子分母为准。
	exactDecimalDisplayScale = 18
	// maxTerminatingDecimalScale 职责：定义有限小数完整精确输出的最大小数位数；使用：formatExactDecimal；边界：超过此位数退回高精度舍入文本。
	maxTerminatingDecimalScale = 36
	// maxAllowedMachineCount 职责：限制单条产线允许的最大整数机器数；使用：ceilMachineCount 与锁定台数校验；边界：超过 100 万台报错。
	maxAllowedMachineCount = 1000000
)

// ratZero 职责：返回新的有理数 0；使用：精确初始化；边界：每次分配独立对象，禁止共享可变 *big.Rat。
func ratZero() *big.Rat { return new(big.Rat) }

// ratOne 职责：返回新的有理数 1；使用：单位系数初始化；边界：每次分配独立对象。
func ratOne() *big.Rat { return big.NewRat(1, 1) }

// ratInt 职责：从 int64 创建精确有理数；使用：整数常量与原型数量构造；边界：不经由浮点转换。
func ratInt(v int64) *big.Rat { return big.NewRat(v, 1) }

// ratClone 职责：深拷贝有理数；使用：防止就地修改污染其他矩阵单元；边界：nil 视为 0。
func ratClone(r *big.Rat) *big.Rat {
	if r == nil {
		return ratZero()
	}
	return new(big.Rat).Set(r)
}

// ratAdd 职责：返回 a + b 的新有理数；使用：精确累加；边界：不修改入参，nil 视为 0。
func ratAdd(a, b *big.Rat) *big.Rat {
	return new(big.Rat).Add(ratClone(a), ratClone(b))
}

// ratSub 职责：返回 a - b 的新有理数；使用：精确差值；边界：不修改入参，nil 视为 0。
func ratSub(a, b *big.Rat) *big.Rat {
	return new(big.Rat).Sub(ratClone(a), ratClone(b))
}

// ratMul 职责：返回 a * b 的新有理数；使用：精确乘法；边界：不修改入参，nil 视为 0。
func ratMul(a, b *big.Rat) *big.Rat {
	return new(big.Rat).Mul(ratClone(a), ratClone(b))
}

// ratQuo 职责：返回 a / b 的新有理数；使用：精确除法；边界：调用方须先确保 b 非零。
func ratQuo(a, b *big.Rat) *big.Rat {
	return new(big.Rat).Quo(ratClone(a), ratClone(b))
}

// ratNeg 职责：返回 -a 的新有理数；使用：约束翻转与净耗表达；边界：不修改入参。
func ratNeg(a *big.Rat) *big.Rat {
	return new(big.Rat).Neg(ratClone(a))
}

// ratAbs 职责：返回 |a| 的新有理数；使用：残差与大小比较；边界：不修改入参。
func ratAbs(a *big.Rat) *big.Rat {
	return new(big.Rat).Abs(ratClone(a))
}

// ratMin 职责：返回两者中较小的有理数副本；使用：精确流图贪心配对与自循环抵消；边界：不修改入参。
func ratMin(a, b *big.Rat) *big.Rat {
	left, right := ratClone(a), ratClone(b)
	if left.Cmp(right) <= 0 {
		return left
	}
	return right
}

// ratBitLenOk 职责：检查有理数分子分母位宽是否仍在安全阈值内；使用：单纯形枢轴与输入校验；边界：nil 视为合法。
func ratBitLenOk(r *big.Rat) bool {
	if r == nil {
		return true
	}
	return r.Num().BitLen() <= maxExactBitLen && r.Denom().BitLen() <= maxExactBitLen
}

// ratFloat64 职责：将精确有理数投影到最近 IEEE-754 float64；使用：最终 DTO 兼容边界；边界：禁止在中间计算链路中调用。
func ratFloat64(r *big.Rat) float64 {
	if r == nil || r.Sign() == 0 {
		return 0
	}
	v, _ := r.Float64()
	return v
}

// ratFromFloat 职责：按最短往返十进制文本把有限 float64 转为精确有理数；使用：兼容旧浮点请求和 JSON 原型字段；边界：NaN/Inf 直接返回错误，拒绝二进制浮点尾数噪声。
func ratFromFloat(value float64) (*big.Rat, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, qerror("Q_E_BAD_REQUEST", "数值必须为有限数")
	}
	if value == 0 {
		return ratZero(), nil
	}
	text := strconv.FormatFloat(value, 'g', -1, 64)
	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil, qerror("Q_E_BAD_REQUEST", "无法解析有限数值: "+text)
	}
	return r, nil
}

// isFiniteFloat 职责：判定 float64 是否为有限实数；使用：DTO 投影与序列化防溢出核验；边界：NaN 与 ±Inf 返回 false。
func isFiniteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// exactFloatMatches 职责：校验兼容 float64 投影是否与权威精确有理数一致（允许最多 1 ULP 序列化舍入）；使用：新精确快照防篡改校验；边界：拒绝任何量级偏离或非有限值。
func exactFloatMatches(actual float64, r *big.Rat) bool {
	if !isFiniteFloat(actual) {
		return false
	}
	expected := ratFloat64(r)
	if !isFiniteFloat(expected) {
		return false
	}
	if actual == expected {
		return true
	}
	absExp := math.Abs(expected)
	if absExp == 0 {
		return false
	}
	var ulp float64
	if absExp == math.MaxFloat64 {
		// 最大有限浮点处向正无穷步进会得到 +Inf，须向零方向取有限 ULP。
		ulp = absExp - math.Nextafter(absExp, 0)
	} else {
		ulp = math.Nextafter(absExp, math.Inf(1)) - absExp
	}
	return math.Abs(actual-expected) <= ulp
}

// isASCIIDigits 职责：校验字符串全部为非空十进制数字 0-9；使用：parseExactRat 严格十进制词法解析；边界：不接受空格、符号、下划线或进制前缀。
func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// parseExactRat 职责：按严格十进制语法解析外部请求整数、小数、十进制科学计数法或十进制分数为无损有理数；使用：精确请求入参解析；边界：外部文本限长 256 字符，拒绝非十进制指数（如 1p2）、前缀、下划线、超大指数与零分母。
func parseExactRat(text string) (*big.Rat, error) {
	return parseExactRatWithMaxLen(text, maxExactTextLength)
}

// parseExactRatWithMaxLen 职责：在指定最大文本长度内按严格十进制语法解析无损有理数；使用：区分外部手输文本（256 字符）与已序列化规范结果回放（对齐 8192 位）；边界：最终有理数始终受 maxExactBitLen 约束。
func parseExactRatWithMaxLen(text string, maxLen int) (*big.Rat, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, qerror("Q_E_BAD_REQUEST", "精确数值文本不能为空")
	}
	if len(trimmed) > maxLen {
		return nil, qerror("Q_E_BAD_REQUEST", "精确数值文本长度超出限制")
	}
	neg := false
	body := trimmed
	switch body[0] {
	case '+':
		body = body[1:]
	case '-':
		neg = true
		body = body[1:]
	}
	if body == "" {
		return nil, qerror("Q_E_BAD_REQUEST", "精确数值格式无效: "+trimmed)
	}

	var r *big.Rat
	if slash := strings.IndexByte(body, '/'); slash >= 0 {
		numStr := body[:slash]
		denStr := body[slash+1:]
		if !isASCIIDigits(numStr) || !isASCIIDigits(denStr) {
			return nil, qerror("Q_E_BAD_REQUEST", "精确分数格式无效: "+trimmed)
		}
		num, ok1 := new(big.Int).SetString(numStr, 10)
		den, ok2 := new(big.Int).SetString(denStr, 10)
		if !ok1 || !ok2 || den.Sign() <= 0 {
			return nil, qerror("Q_E_BAD_REQUEST", "精确分数的分子或分母无效: "+trimmed)
		}
		r = new(big.Rat).SetFrac(num, den)
	} else {
		// 仅接受十进制整数、小数与十进制指数 [eE]，显式禁止十六进制/二进制指数 [pP] 等非十进制语法。
		mantissa := body
		expVal := 0
		if eIdx := strings.IndexAny(body, "eE"); eIdx >= 0 {
			mantissa = body[:eIdx]
			expStr := body[eIdx+1:]
			if expStr == "" {
				return nil, qerror("Q_E_BAD_REQUEST", "精确数值指数格式无效: "+trimmed)
			}
			expNeg := false
			switch expStr[0] {
			case '+':
				expStr = expStr[1:]
			case '-':
				expNeg = true
				expStr = expStr[1:]
			}
			if !isASCIIDigits(expStr) {
				return nil, qerror("Q_E_BAD_REQUEST", "精确数值指数格式无效: "+trimmed)
			}
			parsedExp, err := strconv.Atoi(expStr)
			if err != nil || parsedExp > maxExactExponent {
				return nil, qerror("Q_E_BAD_REQUEST", "精确数值指数超出允许范围: "+trimmed)
			}
			if expNeg {
				expVal = -parsedExp
			} else {
				expVal = parsedExp
			}
		}
		intPart, fracPart := mantissa, ""
		if dot := strings.IndexByte(mantissa, '.'); dot >= 0 {
			intPart = mantissa[:dot]
			fracPart = mantissa[dot+1:]
			if strings.IndexByte(fracPart, '.') >= 0 {
				return nil, qerror("Q_E_BAD_REQUEST", "精确数值格式无效: "+trimmed)
			}
		}
		if (intPart != "" && !isASCIIDigits(intPart)) || (fracPart != "" && !isASCIIDigits(fracPart)) || (intPart == "" && fracPart == "") {
			return nil, qerror("Q_E_BAD_REQUEST", "精确数值格式无效: "+trimmed)
		}
		digits := intPart + fracPart
		mantInt, ok := new(big.Int).SetString(digits, 10)
		if !ok {
			return nil, qerror("Q_E_BAD_REQUEST", "精确数值格式无效: "+trimmed)
		}
		if mantInt.Sign() == 0 {
			return ratZero(), nil
		}
		totalExp := expVal - len(fracPart)
		if totalExp >= 0 {
			scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(totalExp)), nil)
			r = new(big.Rat).SetInt(new(big.Int).Mul(mantInt, scale))
		} else {
			scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(-totalExp)), nil)
			r = new(big.Rat).SetFrac(mantInt, scale)
		}
	}
	if neg && r.Sign() != 0 {
		r.Neg(r)
	}
	if !ratBitLenOk(r) {
		return nil, qerror("Q_E_BAD_REQUEST", "精确数值位宽超出限制")
	}
	return r, nil
}

// parseOptionalExactRat 职责：优先解析精确文本，空文本时回退到有限 float64；使用：兼容旧浮点与新精确文本的双通道入参；边界：文本非空且格式错误时直接失败，不静默回退。
func parseOptionalExactRat(exactText string, fallback float64) (*big.Rat, error) {
	if strings.TrimSpace(exactText) != "" {
		return parseExactRat(exactText)
	}
	return ratFromFloat(fallback)
}

// parseTargetExactRate 职责：统一解析并核验 Target 的双无损表示（Exact 与 RateExact）及兼容浮点投影；使用：Solve 请求入口、流图与统计校验；边界：同时携带 Exact 与 RateExact 时强制两者精确相等，strictExact 模式下禁止两者同时缺省或与 RatePerMinute 投影冲突。
func parseTargetExactRate(t Target, strictExact bool) (*big.Rat, error) {
	rateText := strings.TrimSpace(t.RateExact)
	if t.Exact != nil {
		var r *big.Rat
		var err error
		if strictExact || t.RatePerMinute != 0 {
			r, err = ratFromExactWithFloat(t.Exact, t.RatePerMinute)
		} else {
			r, err = ratFromExact(t.Exact)
		}
		if err != nil {
			return nil, err
		}
		if rateText != "" {
			rText, tErr := parseExactRatWithMaxLen(rateText, maxExactStoredDigits*2+2)
			if tErr != nil || rText.Cmp(r) != 0 {
				return nil, qerror("Q_E_BAD_REQUEST", "目标精确对象 Exact 与精确文本 RateExact 不一致")
			}
		}
		return r, nil
	}
	if rateText != "" {
		r, err := parseExactRat(rateText)
		if err != nil {
			return nil, err
		}
		if strictExact && !exactFloatMatches(t.RatePerMinute, r) {
			return nil, qerror("Q_E_BAD_REQUEST", "目标精确文本 RateExact 与兼容浮点字段不一致")
		}
		return r, nil
	}
	if strictExact {
		return nil, qerror("Q_E_BAD_REQUEST", "目标缺少精确速率字段")
	}
	return ratFromFloat(t.RatePerMinute)
}

// parseExactNumberInput 职责：优先使用已提供的 ExactNumber 并核对浮点投影，否则回退解析有限 float64；使用：流图重建与能力复核读取已序列化结果；边界：ExactNumber 非法或与浮点投影冲突时直接报错。
func parseExactNumberInput(exact *ExactNumber, fallback float64) (*big.Rat, error) {
	if exact != nil {
		return ratFromExactWithFloat(exact, fallback)
	}
	return ratFromFloat(fallback)
}

// ratFromExactWithFloat 职责：校验 ExactNumber 规范性并核对其与兼容 float64 投影一致；使用：新精确快照反序列化与防篡改边界；边界：任一项不一致立即报错。
func ratFromExactWithFloat(e *ExactNumber, compat float64) (*big.Rat, error) {
	r, err := ratFromExact(e)
	if err != nil {
		return nil, err
	}
	if !exactFloatMatches(compat, r) {
		return nil, qerror("Q_E_BAD_REQUEST", "精确数值与兼容浮点字段不一致")
	}
	return r, nil
}

// ratFromExact 职责：将 ExactNumber 还原为规范 *big.Rat 并验证最简分数与十进制一致性；使用：流图、统计与快照核验；边界：允许求解器 8192 位以内的合法最简分数回读，分母非正、未约分、格式非法或 Decimal 不一致均报错。
func ratFromExact(e *ExactNumber) (*big.Rat, error) {
	if e == nil {
		return nil, qerror("Q_E_BAD_REQUEST", "缺少精确数值对象")
	}
	numText := strings.TrimSpace(e.Numerator)
	denText := strings.TrimSpace(e.Denominator)
	if numText == "" || denText == "" || len(numText) > maxExactStoredDigits || len(denText) > maxExactStoredDigits {
		return nil, qerror("Q_E_BAD_REQUEST", "精确分数字段无效")
	}
	numBody := numText
	if numBody[0] == '-' {
		numBody = numBody[1:]
	}
	if !isASCIIDigits(numBody) || !isASCIIDigits(denText) {
		return nil, qerror("Q_E_BAD_REQUEST", "精确分数的分子或正分母格式无效")
	}
	num, ok1 := new(big.Int).SetString(numText, 10)
	den, ok2 := new(big.Int).SetString(denText, 10)
	if !ok1 || !ok2 || den.Sign() <= 0 {
		return nil, qerror("Q_E_BAD_REQUEST", "精确分数的分子或正分母格式无效")
	}
	r := new(big.Rat).SetFrac(num, den)
	if !ratBitLenOk(r) {
		return nil, qerror("Q_E_BAD_REQUEST", "精确分数位宽超出限制")
	}
	if r.Num().String() != numText || r.Denom().String() != denText {
		return nil, qerror("Q_E_BAD_REQUEST", "精确分数必须为规范约分形式")
	}
	if dec := strings.TrimSpace(e.Decimal); dec != "" && dec != formatExactDecimal(r, exactDecimalDisplayScale) {
		return nil, qerror("Q_E_BAD_REQUEST", "精确数值的十进制文本与分子分母不一致")
	}
	return r, nil
}

// exactFromRat 职责：将 *big.Rat 封装为规范约分的 ExactNumber；使用：所有求解输出字段构造；边界：nil 视为 0/1。
func exactFromRat(r *big.Rat) *ExactNumber {
	v := ratClone(r)
	return &ExactNumber{
		Numerator:   v.Num().String(),
		Denominator: v.Denom().String(),
		Decimal:     formatExactDecimal(v, exactDecimalDisplayScale),
	}
}

// formatExactDecimal 职责：把有理数格式化为无损有限十进制或半进高精度十进制文本；使用：ExactNumber.Decimal 及诊断消息；边界：对分母仅含因子 2 和 5 且小数位不超过阈值者输出精确有限小数，其余四舍五入至 maxScale 位并去除尾部零。
func formatExactDecimal(r *big.Rat, maxScale int) string {
	if r == nil || r.Sign() == 0 {
		return "0"
	}
	neg := r.Sign() < 0
	abs := ratAbs(r)
	num := new(big.Int).Set(abs.Num())
	den := new(big.Int).Set(abs.Denom())
	if den.Cmp(big.NewInt(1)) == 0 {
		if neg {
			return "-" + num.String()
		}
		return num.String()
	}
	// 判断是否为有限十进制小数：分母约去所有因子 2 和 5 后若为 1，则可无损展开。
	rem := new(big.Int).Set(den)
	two, five, zero, mod := big.NewInt(2), big.NewInt(5), big.NewInt(0), new(big.Int)
	twos, fives := 0, 0
	for {
		q, m := new(big.Int).QuoRem(rem, two, mod)
		if m.Cmp(zero) != 0 {
			break
		}
		rem = q
		twos++
	}
	for {
		q, m := new(big.Int).QuoRem(rem, five, mod)
		if m.Cmp(zero) != 0 {
			break
		}
		rem = q
		fives++
	}
	scale := maxScale
	if rem.Cmp(big.NewInt(1)) == 0 {
		exactScale := twos
		if fives > exactScale {
			exactScale = fives
		}
		if exactScale <= maxTerminatingDecimalScale {
			scale = exactScale
		}
	}
	if scale < 0 {
		scale = 0
	}
	pow10 := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	scaled := new(big.Int).Mul(num, pow10)
	q, rRem := new(big.Int).QuoRem(scaled, den, new(big.Int))
	// 金融常用四舍五入（Half Up）：2 * rem >= den 时进一。
	if new(big.Int).Lsh(rRem, 1).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	digits := q.String()
	var out string
	if scale == 0 {
		out = digits
	} else {
		if len(digits) <= scale {
			digits = strings.Repeat("0", scale-len(digits)+1) + digits
		}
		intPart := digits[:len(digits)-scale]
		fracPart := strings.TrimRight(digits[len(digits)-scale:], "0")
		if fracPart == "" {
			out = intPart
		} else {
			out = intPart + "." + fracPart
		}
	}
	if neg && out != "0" {
		return "-" + out
	}
	return out
}

// ceilMachineCount 职责：对正有理数精确台数执行无损整数向上取整；使用：Solve 机器数计算；边界：不经过 float64，超过 100 万台或非正值报错。
func ceilMachineCount(exact *big.Rat) (int, error) {
	if exact == nil || exact.Sign() <= 0 {
		return 0, qerror("Q_E_BAD_REQUEST", "设备精确台数必须为正数")
	}
	limit := ratInt(maxAllowedMachineCount)
	if exact.Cmp(limit) > 0 {
		return 0, qerror("Q_E_BAD_REQUEST", "单条产线机器数超过 100 万，请拆分目标")
	}
	q, rem := new(big.Int).QuoRem(new(big.Int).Set(exact.Num()), new(big.Int).Set(exact.Denom()), new(big.Int))
	if rem.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	if q.Cmp(big.NewInt(maxAllowedMachineCount)) > 0 {
		return 0, qerror("Q_E_BAD_REQUEST", "单条产线机器数超过 100 万，请拆分目标")
	}
	if q.Sign() <= 0 {
		return 1, nil
	}
	return int(q.Int64()), nil
}

// exactEffects 职责：按精确分数返回原版增产点数的额外产出、加速与功耗倍率；使用：配方事实、成本及功率计算；边界：0 点全为 1，1/2/4 点采用原版精确分母。
func exactEffects(points int) (increase, speed, power *big.Rat) {
	if points == 0 {
		return ratOne(), ratOne(), ratOne()
	}
	if points == 1 {
		return big.NewRat(9, 8), big.NewRat(5, 4), big.NewRat(13, 10)
	}
	return big.NewRat(int64(46+points), 40), big.NewRat(int64(4+points), 4), big.NewRat(int64(9+4*points), 10)
}

// exactSprayCost 职责：返回未自喷原版增产剂的物品编号、名称与每件原料消耗的精确分数；使用：配方事实构建；边界：仅支持 1、2、4 点档位，缺失原型立即报错。
func exactSprayCost(d *Dataset, points int) (int, string, *big.Rat, error) {
	var id int
	var times int64
	switch points {
	case 1:
		id, times = 1141, 12
	case 2:
		id, times = 1142, 24
	case 4:
		id, times = 1143, 60
	default:
		return 0, "", nil, qerror("Q_E_BAD_REQUEST", "当前数据集没有对应点数的增产剂，支持 1、2、4 点")
	}
	item, ok := d.ByID[id]
	if !ok {
		return 0, "", nil, qerror("Q_E_BAD_REQUEST", "数据集缺少增产剂")
	}
	return item.ID, item.Name, big.NewRat(1, times), nil
}

// exactRateLimitCheck 职责：校验用户输入的正速率或零速率是否在允许有界范围内；使用：目标、定量供给与锁定校验；边界：上限为 10 亿每分钟，不放行负值。
func exactRateLimitCheck(rate *big.Rat, allowZero bool, label string) error {
	if rate == nil {
		return qerror("Q_E_BAD_REQUEST", fmt.Sprintf("%s 不能为空", label))
	}
	if allowZero {
		if rate.Sign() < 0 {
			return qerror("Q_E_BAD_REQUEST", fmt.Sprintf("%s 不能为负数", label))
		}
	} else if rate.Sign() <= 0 {
		return qerror("Q_E_BAD_REQUEST", fmt.Sprintf("%s 必须为正数", label))
	}
	if rate.Cmp(ratInt(1000000000)) > 0 {
		return qerror("Q_E_BAD_REQUEST", fmt.Sprintf("%s 不能超过 10 亿", label))
	}
	return nil
}

// itemRateFromRat 职责：由物品编号、名称与精确速率构造兼容与无损并存的 ItemRate；使用：产线流、外供与剩余输出；边界：仅在最终 DTO 组装时调用 ratFloat64。
func itemRateFromRat(d *Dataset, itemID int, rate *big.Rat) ItemRate {
	return ItemRate{
		ItemID:        itemID,
		Name:          d.ByID[itemID].Name,
		RatePerMinute: ratFloat64(rate),
		Exact:         exactFromRat(rate),
	}
}
