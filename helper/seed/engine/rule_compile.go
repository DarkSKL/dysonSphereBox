package engine

// 文件职责：将规则树编译为扁平执行计划。使用：扫描前执行一次。边界：计划生成后只读，可供多核共享。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"DysonSphereBox/constant/seed"
	"math"
	"sort"
)

// opcode 职责：标识指令类型。使用：扫描按编号分派。边界：不在热循环比较名称。
type opcode uint8

// 指令表 职责：固定操作码。使用：由编译器和执行器共享。边界：不作为外部协议。
const (
	// opBirth 职责：区分 Birth 指令。使用：执行计划内使用。边界：编号不持久化。
	opBirth opcode = iota
	// opStarType 职责：区分 StarType 指令。使用：执行计划内使用。边界：编号不持久化。
	opStarType
	// opSpectr 职责：区分 Spectr 指令。使用：执行计划内使用。边界：编号不持久化。
	opSpectr
	// opLuminosity 职责：区分 Luminosity 指令。使用：执行计划内使用。边界：编号不持久化。
	opLuminosity
	// opDysonRadius 职责：区分 DysonRadius 指令。使用：执行计划内使用。边界：编号不持久化。
	opDysonRadius
	// opHiveCount 职责：区分 HiveCount 指令。使用：执行计划内使用。边界：编号不持久化。
	opHiveCount
	// opBirthDistance 职责：区分 BirthDistance 指令。使用：执行计划内使用。边界：编号不持久化。
	opBirthDistance
	// opXDistance 职责：区分 XDistance 指令。使用：执行计划内使用。边界：编号不持久化。
	opXDistance
	// opSpectrDistance 职责：区分 SpectrDistance 指令。使用：执行计划内使用。边界：编号不持久化。
	opSpectrDistance
	// opPlanetCount 职责：区分 PlanetCount 指令。使用：执行计划内使用。边界：编号不持久化。
	opPlanetCount
	// opSatelliteCount 职责：区分 SatelliteCount 指令。使用：执行计划内使用。边界：编号不持久化。
	opSatelliteCount
	// opTidalLockCount 职责：区分 TidalLockCount 指令。使用：执行计划内使用。边界：编号不持久化。
	opTidalLockCount
	// opPlanetInDysonCount 职责：区分 PlanetInDysonCount 指令。使用：执行计划内使用。边界：编号不持久化。
	opPlanetInDysonCount
	// opGasCount 职责：区分 GasCount 指令。使用：执行计划内使用。边界：编号不持久化。
	opGasCount
	// opThemeId 职责：区分 ThemeId 指令。使用：执行计划内使用。边界：编号不持久化。
	opThemeId
	// opOceanType 职责：区分 OceanType 指令。使用：执行计划内使用。边界：编号不持久化。
	opOceanType
	// opGasRate 职责：区分 GasRate 指令。使用：执行计划内使用。边界：编号不持久化。
	opGasRate
	// opVeinAmount 职责：区分 VeinAmount 指令。使用：执行计划内使用。边界：编号不持久化。
	opVeinAmount
	// opAnd 职责：区分 And 指令。使用：执行计划内使用。边界：编号不持久化。
	opAnd
	// opOr 职责：区分 Or 指令。使用：执行计划内使用。边界：编号不持久化。
	opOr
	// opComposite 职责：区分 Composite 指令。使用：执行计划内使用。边界：编号不持久化。
	opComposite
	// opCompositeAnd 职责：区分 CompositeAnd 指令。使用：执行计划内使用。边界：编号不持久化。
	opCompositeAnd
	// opCompositeOr 职责：区分 CompositeOr 指令。使用：执行计划内使用。边界：编号不持久化。
	opCompositeOr
)

// opcodes 职责：映射外部规则名称。使用：编译后不再查表。边界：旧矿量规则共享指令。
var opcodes = map[string]opcode{"Birth": opBirth, "StarType": opStarType, "Spectr": opSpectr, "Luminosity": opLuminosity, "DysonRadius": opDysonRadius, "HiveCount": opHiveCount, "BirthDistance": opBirthDistance, "XDistance": opXDistance, "SpectrDistance": opSpectrDistance, "PlanetCount": opPlanetCount, "SatelliteCount": opSatelliteCount, "TidalLockCount": opTidalLockCount, "PlanetInDysonCount": opPlanetInDysonCount, "GasCount": opGasCount, "ThemeId": opThemeId, "OceanType": opOceanType, "GasRate": opGasRate, "VeinAmount": opVeinAmount, "And": opAnd, "Or": opOr, "Composite": opComposite, "CompositeAnd": opCompositeAnd, "CompositeOr": opCompositeOr, "AverageVeinAmount": opVeinAmount}

// interval 职责：统一比较为闭区间或其补集。使用：计数和矿量预裁剪共用。边界：距离在编译期转换成平方边界。
type interval struct {
	lo, hi float64
	invert bool
}

// compileInterval 职责：固化比较边界。使用：将严格不等式推进一个单精度单位。边界：距离要考虑开方后舍入到最近偶数的边界。
func compileInterval(c Condition, distance bool) interval {
	x := float32(c.Value)
	lo, hi := x, x
	inv := false
	inf := float32(math.Inf(1))
	switch c.Type {
	case "Neq":
		inv = true
	case "Gt":
		lo, hi = math.Nextafter32(x, inf), inf
	case "Gte":
		hi = inf
	case "Lt":
		lo, hi = 0, math.Nextafter32(x, -inf)
	case "Lte":
		lo = 0
	case "Between", "NotBetween":
		hi = float32(c.Max)
		inv = c.Type == "NotBetween"
	}
	a, b := float64(lo), float64(hi)
	if distance {
		if lo > 0 && lo < inf {
			a = (a + float64(math.Nextafter32(lo, -inf))) * .5
			a *= a
			if math.Float32bits(lo)&1 != 0 {
				a = math.Nextafter(a, math.Inf(1))
			}
		}
		if hi >= 0 && hi < inf {
			b = (b + float64(math.Nextafter32(hi, inf))) * .5
			b *= b
			if math.Float32bits(hi)&1 != 0 {
				b = math.Nextafter(b, math.Inf(-1))
			}
		}
	}
	return interval{a, b, inv}
}

// match 职责：比较单个数值。使用：平方距离或已舍入标量。边界：区间含端点。
func (c interval) match(x float64) bool { return (x >= c.lo && x <= c.hi) != c.invert }

// decide 职责：判定整个可能区间是否已知。使用：逐星和逐行星短路。边界：部分相交时继续求值。
func (c interval) decide(lo, hi float64) (bool, bool) {
	if hi < c.lo || lo > c.hi {
		return c.invert, true
	}
	if lo >= c.lo && hi <= c.hi {
		return !c.invert, true
	}
	return false, false
}

// instruction 职责：压缩单个规则。使用：子节点通过下标区间访问。边界：标志位按操作码解释。
type instruction struct {
	op             opcode
	stage          uint8 // 从恒星骨架至模拟矿量共六阶段
	first, end     int   // 直接子节点的半开区间
	mask           uint8 // 恒星、光谱或海洋匹配
	themes         uint32
	cond, distance interval
	flag, filtered bool
	gas            GasItemID
	vein           VeinType
}

// Plan 职责：保存已排序的指令。使用：可由多个扫描协程共享。边界：原始草稿变化不会改动计划。
type Plan struct {
	code []instruction
	wasm bool
}

// Compile 职责：校验并编译规则。使用：所有扫描入口共用。边界：默认使用原生精度，可指定旧版浮点口径。
func Compile(r Rule, opts ...ViewOptions) (*Plan, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if len(opts) > 1 {
		return nil, invalid("INVALID_PARAMS", "options")
	}
	p := &Plan{code: make([]instruction, 1, seed.MaxRuleNodes), wasm: len(opts) > 0 && opts[0].WASMCompatible}
	p.emit(0, r)
	return p, nil
}

// Validate 职责：检查计划与星数兼容性。使用：扫描启动前调用。边界：不接受未初始化计划。
func (p *Plan) Validate(d GameDesc) error {
	if err := d.Validate(); err != nil {
		return err
	}
	if p == nil || len(p.code) == 0 {
		return invalid("INVALID_PLAN", "rule")
	}
	return nil
}

// Stage 职责：返回最高计算阶段。使用：调度器选择批大小。边界：只适用于编译成功的计划。
func (p *Plan) Stage() int { return int(p.code[0].stage) }

// emit 职责：递归平铺节点。使用：预留兄弟区间后追加后代。边界：稳定重排仅影响计划。
// 逻辑流：编码掩码和阈值，递归写入子区间，向父指令传播最高阶段并稳定排序。
func (p *Plan) emit(index int, r Rule) {
	n := instruction{op: opcodes[r.Type], cond: compileInterval(r.Condition, r.Type == "BirthDistance" || r.Type == "XDistance")}
	switch n.op {
	case opAnd, opOr, opCompositeAnd, opCompositeOr, opComposite:
		children := r.Rules
		if r.Rule != nil {
			children = []Rule{*r.Rule}
		}
		n.first = len(p.code)
		n.end = n.first + len(children)
		p.code = append(p.code, make([]instruction, len(children))...)
		for i, c := range children {
			p.emit(n.first+i, c)
			n.stage = max(n.stage, p.code[n.first+i].stage)
		}
		group := p.code[n.first:n.end]
		sort.SliceStable(group, func(i, j int) bool {
			a, b := group[i], group[j]
			if a.stage != b.stage {
				return a.stage < b.stage
			}
			return a.op < b.op
		})
	case opStarType:
		for _, v := range r.StarType {
			n.mask |= 1 << v
		}
	case opSpectr:
		for _, v := range r.Spectr {
			n.mask |= 1 << v
		}
	case opHiveCount:
		n.flag = r.Initial
		if r.Initial {
			n.stage = 1
		}
	case opBirthDistance, opXDistance:
		n.stage = 1
		n.flag = r.All
	case opSpectrDistance:
		n.stage = 1
		n.mask = 1 << r.Spectr[0]
		n.cond = compileInterval(r.CountCondition, false)
		n.distance = compileInterval(r.DistanceCondition, true)
	case opPlanetCount, opSatelliteCount, opTidalLockCount, opPlanetInDysonCount:
		n.stage = 2
		n.flag = r.ExcludeGiant || r.IncludeGiant
	case opGasCount:
		n.stage = 2
		if r.Ice != nil {
			n.stage = 3
			n.filtered = true
			n.flag = *r.Ice
		}
	case opThemeId:
		n.stage = 3
		n.flag = r.Negate
		for _, id := range r.ThemeIDs {
			n.themes |= 1 << (id - 1)
		}
	case opOceanType:
		n.stage = 3
		n.mask = oceanBit(r.OceanType)
	case opGasRate:
		n.stage = 3
		n.gas = r.GasType
	case opVeinAmount:
		n.stage = 4
		n.vein = r.Vein
		if r.UseActual {
			n.stage = 5
		}
	}
	p.code[index] = n
}
