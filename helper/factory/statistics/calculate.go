package statistics

// 文件职责：维护统计结果的数值投影、建筑分类和功率累加器；使用：量化统计和蓝图实体统计共用；边界：产线汇总由量化层完成，累加过程保留有理数精度。

import (
	"math/big"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/utils/exact"
)

// wattPerTickToMW 职责：表示戴森球每 tick 瓦数到 MW 的精确有理数换算系数（60 tick/s ÷ 1,000,000 W/MW = 3/50000）；使用：待机/工作/发电/燃料功率精确换算；边界：只读，使用时通过 exact.Mul 生成新值。
var wattPerTickToMW = exact.Frac(3, 50000)

// Number 职责：为可知浮点投影建立独立指针；使用：区分零与未知；边界：调用方不共享可变缓存。
func Number(v float64) *float64 { return &v }

// NewRate 职责：由精确有理数构造同时携带无损 Rational 与兼容浮点的 Rate；使用：统计产线、建筑与物料汇总；边界：仅在最终投影处调用 exact.Float64。
func NewRate(id int, name string, r *big.Rat) Rate {
	v := exact.Clone(r)
	return Rate{
		ItemID:        id,
		Name:          name,
		RatePerMinute: exact.Float64(v),
		Exact:         exact.FromRat(v),
	}
}

// optRat 职责：读取带精确伴随字段的标量有理数；使用：EnrichBlueprint 回读功率；边界：优先无损 Rational，旧报告回退有限浮点。
func optRat(e *exact.Rational, fallback float64) *big.Rat {
	if v, err := exact.ParseRationalInput(e, fallback); err == nil {
		return v
	}
	return exact.Zero()
}

// exactPowerAcc 职责：在功率汇总期间以纯 *big.Rat 累加各口径功率，彻底消除大规模建筑叠加浮点漂移；使用：EnrichBlueprint 汇总建筑功率；边界：仅包内累加，最终一次性投影为 Power DTO。
type exactPowerAcc struct {
	// idleMW 职责：累计待机功率精确值；使用：汇总；边界：单位 MW。
	idleMW *big.Rat
	// baseWorkMW 职责：累计未喷涂额定工作功率精确值；使用：汇总；边界：单位 MW。
	baseWorkMW *big.Rat
	// configuredWorkMW 职责：累计配置额定工作功率精确值；使用：汇总；边界：单位 MW。
	configuredWorkMW *big.Rat
	// knownExpectedMW 职责：累计可估算平均预测功率精确值；使用：汇总；边界：单位 MW。
	knownExpectedMW *big.Rat
	// unknownCount 职责：累计负载未知设备数；使用：决定 ExpectedMW 是否可预测；边界：非负。
	unknownCount int
	// missingCount 职责：累计原型功耗缺失设备数；使用：决定 ExpectedMW 是否可预测；边界：非负。
	missingCount int
}

// newExactPowerAcc 职责：构造全零精确功率累加器；使用：单线、建筑分组与全厂汇总初始化；边界：独立对象。
func newExactPowerAcc() exactPowerAcc {
	return exactPowerAcc{
		idleMW:           exact.Zero(),
		baseWorkMW:       exact.Zero(),
		configuredWorkMW: exact.Zero(),
		knownExpectedMW:  exact.Zero(),
	}
}

// add 职责：精确累加另一组功率；使用：分组与全厂汇总；边界：不修改入参。
func (a *exactPowerAcc) add(other exactPowerAcc) {
	a.idleMW = exact.Add(a.idleMW, other.idleMW)
	a.baseWorkMW = exact.Add(a.baseWorkMW, other.baseWorkMW)
	a.configuredWorkMW = exact.Add(a.configuredWorkMW, other.configuredWorkMW)
	a.knownExpectedMW = exact.Add(a.knownExpectedMW, other.knownExpectedMW)
	a.unknownCount += other.unknownCount
	a.missingCount += other.missingCount
}

// toDTO 职责：一次性将精确功率累加结果投影为 Power DTO（无损 Rational + 兼容浮点）；使用：所有统计功率出口；边界：存在未知或缺失设备时 ExpectedMW 与 ExpectedMWExact 均为 nil。
func (a exactPowerAcc) toDTO() Power {
	out := Power{
		IdleMW:                exact.Float64(a.idleMW),
		IdleMWExact:           exact.FromRat(a.idleMW),
		BaseWorkMW:            exact.Float64(a.baseWorkMW),
		BaseWorkMWExact:       exact.FromRat(a.baseWorkMW),
		ConfiguredWorkMW:      exact.Float64(a.configuredWorkMW),
		ConfiguredWorkMWExact: exact.FromRat(a.configuredWorkMW),
		KnownExpectedMW:       exact.Float64(a.knownExpectedMW),
		KnownExpectedMWExact:  exact.FromRat(a.knownExpectedMW),
		UnknownCount:          a.unknownCount,
		MissingCount:          a.missingCount,
	}
	if a.unknownCount == 0 && a.missingCount == 0 {
		out.ExpectedMW = Number(exact.Float64(a.knownExpectedMW))
		out.ExpectedMWExact = exact.FromRat(a.knownExpectedMW)
	}
	return out
}

// exactThermalAcc 职责：以纯 *big.Rat 累加物料热值通量与发电/燃料额定功率；使用：EnrichBlueprint 汇总热值；边界：仅包内累加。
type exactThermalAcc struct {
	// inputPotentialMW 职责：输入物料热值通量精确值；使用：汇总；边界：单位 MW。
	inputPotentialMW *big.Rat
	// outputPotentialMW 职责：输出物料热值通量精确值；使用：汇总；边界：单位 MW。
	outputPotentialMW *big.Rat
	// ratedGenerationMW 职责：额定发电功率精确值；使用：汇总；边界：单位 MW。
	ratedGenerationMW *big.Rat
	// ratedFuelUseMW 职责：额定燃料热消耗精确值；使用：汇总；边界：单位 MW。
	ratedFuelUseMW *big.Rat
}

// newExactThermalAcc 职责：构造全零精确热值累加器；使用：单线、建筑分组与全厂汇总；边界：独立对象。
func newExactThermalAcc() exactThermalAcc {
	return exactThermalAcc{
		inputPotentialMW:  exact.Zero(),
		outputPotentialMW: exact.Zero(),
		ratedGenerationMW: exact.Zero(),
		ratedFuelUseMW:    exact.Zero(),
	}
}

// add 职责：精确累加另一组热值指标；使用：分组与全厂汇总；边界：不修改入参。
func (t *exactThermalAcc) add(other exactThermalAcc) {
	t.inputPotentialMW = exact.Add(t.inputPotentialMW, other.inputPotentialMW)
	t.outputPotentialMW = exact.Add(t.outputPotentialMW, other.outputPotentialMW)
	t.ratedGenerationMW = exact.Add(t.ratedGenerationMW, other.ratedGenerationMW)
	t.ratedFuelUseMW = exact.Add(t.ratedFuelUseMW, other.ratedFuelUseMW)
}

// toDTO 职责：一次性投影为 Thermal DTO（无损 Rational + 兼容浮点）；使用：所有热值统计出口；边界：DissipationMW 保持 nil。
func (t exactThermalAcc) toDTO() Thermal {
	return Thermal{
		InputPotentialMW:       exact.Float64(t.inputPotentialMW),
		InputPotentialMWExact:  exact.FromRat(t.inputPotentialMW),
		OutputPotentialMW:      exact.Float64(t.outputPotentialMW),
		OutputPotentialMWExact: exact.FromRat(t.outputPotentialMW),
		RatedGenerationMW:      exact.Float64(t.ratedGenerationMW),
		RatedGenerationMWExact: exact.FromRat(t.ratedGenerationMW),
		RatedFuelUseMW:         exact.Float64(t.ratedFuelUseMW),
		RatedFuelUseMWExact:    exact.FromRat(t.ratedFuelUseMW),
	}
}

// Category 职责：按原版原型划分设施种类；使用：分类图表；边界：未知保留 other，不能误算成制造设施。
func Category(id int) string {
	switch {
	case id >= 2001 && id <= 2003:
		return "belt"
	case id >= 2011 && id <= 2014:
		return "inserter"
	case id == 2020:
		return "splitter"
	case id == 2030:
		return "monitor"
	case id == 2040:
		return "piler"
	case id == 2313:
		return "spray-coater"
	case id == 2101 || id == 2102 || id == 2106:
		return "storage"
	case id == 2103 || id == 2104 || id == 2105 || id == 2107:
		return "logistics"
	case id >= 2201 && id <= 2213:
		return "power"
	case id == 2901 || id == 2902:
		return "lab"
	case id >= 2302 && id <= 2319:
		return "manufacturing"
	default:
		return "other"
	}
}

// linePowerAcc 职责：以精确有理数计算制造产线按平均负载的工作/待机混合功率；使用：EnrichBlueprint 计算单台设备功率；边界：configured 已包含增产倍率，不再重复加成。
func linePowerAcc(c *facts.Catalog, id, count int, utilization, configured *big.Rat) exactPowerAcc {
	acc := newExactPowerAcc()
	acc.configuredWorkMW = exact.Clone(configured)
	f, ok := c.Lookup(id)
	if !ok || !f.PowerKnown || f.Power == nil {
		acc.missingCount = count
		return acc
	}
	countRat := exact.Int(int64(count))
	acc.idleMW = exact.Mul(exact.Mul(exact.Int(f.Power.Idle), wattPerTickToMW), countRat)
	acc.baseWorkMW = exact.Mul(exact.Mul(exact.Int(f.Power.Work), wattPerTickToMW), countRat)
	idleWeight := exact.Sub(exact.One(), utilization)
	acc.knownExpectedMW = exact.Add(exact.Mul(acc.configuredWorkMW, utilization), exact.Mul(acc.idleMW, idleWeight))
	return acc
}
