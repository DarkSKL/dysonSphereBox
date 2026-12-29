package engine

// 文件职责：定义引擎输入与独立结果快照。使用：用于扫描参数和单星系查看。边界：投影不参与热循环。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

import (
	"DysonSphereBox/constant/seed"
	"slices"
)

// GameDesc 职责：描述种子之外的四个世界参数。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type GameDesc struct {
	// StarCount 恒星数量。
	StarCount int `json:"starCount"`
	// ResourceMultiplier 资源倍率。
	ResourceMultiplier float64 `json:"resourceMultiplier"`
	// HiveInitialColonize 初始占领系数。
	HiveInitialColonize float64 `json:"hiveInitialColonize"`
	// HiveMaxDensity 最大巢穴密度。
	HiveMaxDensity float64 `json:"hiveMaxDensity"`
}

// DefaultGameDesc 职责：构造游戏默认参数。使用：调用方按需覆盖。边界：不隐式修复非法参数。
func DefaultGameDesc() GameDesc { return GameDesc{64, 1, 1, 1} }

// Validate 职责：校验四个世界参数。使用：生成和扫描前调用。边界：拒绝非有限数及白名单之外的数值。
func (d GameDesc) Validate() error {
	r, c, h := seed.ResourceMultipliers(), seed.HiveInitialColonies(), seed.HiveMaxDensities()
	switch {
	case d.StarCount < seed.MinStarCount || d.StarCount > seed.MaxStarCount:
		return invalid("INVALID_PARAMS", "starCount")
	case !slices.Contains(r[:], d.ResourceMultiplier):
		return invalid("INVALID_PARAMS", "resourceMultiplier")
	case !slices.Contains(c[:], d.HiveInitialColonize):
		return invalid("INVALID_PARAMS", "hiveInitialColonize")
	case !slices.Contains(h[:], d.HiveMaxDensity):
		return invalid("INVALID_PARAMS", "hiveMaxDensity")
	}
	return nil
}

// ValidationError 职责：记录输入错误。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type ValidationError struct {
	// Code 稳定错误码。
	Code string `json:"code"`
	// Stage 出错字段或阶段。
	Stage string `json:"stage"`
	// Message 错误详情。
	Message string `json:"message"`
}

// Error 职责：格式化校验错误。使用：供日志调用。边界：业务判断使用错误码。
func (e *ValidationError) Error() string { return e.Code + " " + e.Message + " " + e.Stage }

// invalid 职责：构造输入错误。使用：标注非法参数位置。边界：不包含原始载荷。
func invalid(code, stage string) error {
	return &ValidationError{code, stage, "无效的种子引擎输入"}
}

// ResourceMode 职责：区分资源生成方式。使用：查看星系时选择。边界：扫描由各规则独立决定。
type ResourceMode string

// ResourceEstimate 职责：输出估算区间。使用：快速查看。边界：不模拟地形。
const ResourceEstimate ResourceMode = "estimate"

// ResourceActual 职责：输出精确矿量。使用：用于全量查看。边界：同时保留估算区间。
const ResourceActual ResourceMode = "actual"

// GalaxyView 职责：承载单个星系投影。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type GalaxyView struct {
	// WASMCompatible 标明采用的旧版资源与网格口径。
	WASMCompatible bool `json:"wasmCompatible"`
	// Seed 星系种子。
	Seed int32 `json:"seed"`
	// Params 生成参数。
	Params GameDesc `json:"params"`
	// EngineVersion 引擎版本。
	EngineVersion string `json:"engineVersion"`
	// RuleVersion 规则版本。
	RuleVersion int `json:"ruleVersion"`
	// ResourceMode 资源口径。
	ResourceMode ResourceMode `json:"resourceMode"`
	// Stars 恒星列表。
	Stars []StarView `json:"stars"`
	// Totals 估算汇总。
	Totals []VeinSummary `json:"totals"`
	// ActualTotals 模拟汇总。
	ActualTotals []ActualVeinView `json:"actualTotals,omitempty"`
}

// StarView 职责：承载恒星与所属行星。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type StarView struct {
	// Index 零基序号。
	Index int `json:"index"`
	// Position 以光年为单位的坐标。
	Position [3]float64 `json:"position"`
	// Name 去重后的名称。
	Name string `json:"name"`
	// Mass 质量。
	Mass float32 `json:"mass"`
	// Lifetime 寿命。
	Lifetime float32 `json:"lifetime"`
	// Age 年龄比。
	Age float32 `json:"age"`
	// Temperature 表面温度。
	Temperature float32 `json:"temperature"`
	// Type 恒星类型。
	Type StarType `json:"type"`
	// Spectr 光谱。
	Spectr SpectrType `json:"spectr"`
	// Luminosity 光度。
	Luminosity float32 `json:"luminosity"`
	// Radius 半径。
	Radius float32 `json:"radius"`
	// DysonRadius 戴森球半径。
	DysonRadius int `json:"dysonRadius"`
	// Color 颜色因子。
	Color float32 `json:"color"`
	// InitialHiveCount 初始巢穴数。
	InitialHiveCount int `json:"initialHiveCount"`
	// MaxHiveCount 最大巢穴数。
	MaxHiveCount int `json:"maxHiveCount"`
	// Planets 行星列表。
	Planets []PlanetView `json:"planets"`
	// Resources 估算汇总。
	Resources []VeinSummary `json:"resources"`
	// ActualResources 模拟汇总。
	ActualResources []ActualVeinView `json:"actualResources,omitempty"`
}

// PlanetView 职责：承载行星轨道、奇观与资源。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type PlanetView struct {
	// Index 零基行星序号。
	Index int `json:"index"`
	// OrbitAround 母行星序号，直接绕恒星时为空。
	OrbitAround *int `json:"orbitAround"`
	// OrbitIndex 轨道序号。
	OrbitIndex int `json:"orbitIndex"`
	// OrbitRadius 轨道半径。
	OrbitRadius float32 `json:"orbitRadius"`
	// OrbitInclination 轨道倾角。
	OrbitInclination float32 `json:"orbitInclination"`
	// OrbitLongitude 轨道经度。
	OrbitLongitude float32 `json:"orbitLongitude"`
	// OrbitalPeriod 公转周期。
	OrbitalPeriod float64 `json:"orbitalPeriod"`
	// OrbitPhase 公转相位。
	OrbitPhase float32 `json:"orbitPhase"`
	// Obliquity 地轴倾角。
	Obliquity float32 `json:"obliquity"`
	// RotationPeriod 自转周期。
	RotationPeriod float64 `json:"rotationPeriod"`
	// RotationPhase 自转相位。
	RotationPhase float32 `json:"rotationPhase"`
	// Type 主题决定的行星类型。
	Type PlanetType `json:"type"`
	// Luminosity 光度。
	Luminosity float32 `json:"luminosity"`
	// Theme 行星主题。
	Theme ThemeView `json:"theme"`
	// Singularity 行星奇观位。
	Singularity PlanetSingularity `json:"singularity"`
	// Singularities 奇观列表。
	Singularities []string `json:"singularities"`
	// LandPercent 适建百分比，未请求时省略。
	LandPercent *float64 `json:"landPercent,omitempty"`
	// Veins 估算区间。
	Veins []VeinView `json:"veins"`
	// ActualVeins 精确矿脉。
	ActualVeins []ActualVeinView `json:"actualVeins,omitempty"`
	// Gases 气体速率。
	Gases []GasView `json:"gases"`
}

// ThemeView 职责：描述主题公开字段。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type ThemeView struct {
	// ID 主题编号。
	ID int `json:"id"`
	// Name 主题名。
	Name string `json:"name"`
	// Wind 风力。
	Wind float32 `json:"wind"`
	// WaterItemID 海洋物品编号。
	WaterItemID OceanItemID `json:"waterItemId"`
}

// VeinView 职责：描述估算矿量区间。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type VeinView struct {
	// VeinType 矿物种类。
	VeinType VeinType `json:"veinType"`
	// MinGroup 最少矿群。
	MinGroup int `json:"minGroup"`
	// MaxGroup 最多矿群。
	MaxGroup int `json:"maxGroup"`
	// MinPatch 每群最少节点。
	MinPatch int `json:"minPatch"`
	// MaxPatch 每群最多节点。
	MaxPatch int `json:"maxPatch"`
	// MinAmount 单点最小储量。
	MinAmount int `json:"minAmount"`
	// MaxAmount 单点最大储量。
	MaxAmount int `json:"maxAmount"`
	// MinTotal 最小总量。
	MinTotal int64 `json:"minTotal"`
	// MaxTotal 最大总量。
	MaxTotal int64 `json:"maxTotal"`
	// AvgTotal 平均总量。
	AvgTotal float64 `json:"avgTotal"`
}

// ActualVeinView 职责：描述有效矿量与分布。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type ActualVeinView struct {
	// VeinType 矿物种类。
	VeinType VeinType `json:"veinType"`
	// Amount 原始储量。
	Amount int64 `json:"amount"`
	// GroupCount 至少有一节点的矿群数。
	GroupCount int `json:"groupCount"`
	// PatchCount 实际节点数。
	PatchCount int `json:"patchCount"`
	// OilRate 原油每秒产量。
	OilRate float64 `json:"oilRate,omitempty"`
}

// GasView 职责：描述气态行星产出。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type GasView struct {
	// GasType 气体物品编号。
	GasType GasItemID `json:"gasType"`
	// Rate 每秒速率。
	Rate float32 `json:"rate"`
}

// VeinSummary 职责：汇总估算矿量。使用：供规则和视图传输。边界：纯数据，不持有工作区引用。
type VeinSummary struct {
	// VeinType 矿物种类。
	VeinType VeinType `json:"veinType"`
	// Min 最小总量。
	Min int64 `json:"min"`
	// Avg 平均总量。
	Avg float64 `json:"avg"`
	// Max 最大总量。
	Max int64 `json:"max"`
}
