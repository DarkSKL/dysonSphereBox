package seed

// 文件职责：维护种子计算版本、阈值与参数白名单。使用：引擎、调度器和调用方共享。边界：不保存扫描状态。

// 参数 职责：约定协议与调度边界。使用：供输入校验及资源投影。边界：版本单独演进。
const (
	// EngineVersion 职责：标识原生计算版本。使用：供生成或扫描使用。边界：仅定义稳定取值。
	EngineVersion = "dsbox-go-seed-v1"
	// RuleVersion 职责：标识规则兼容版本。使用：供生成或扫描使用。边界：仅定义稳定取值。
	RuleVersion = 2
	// ProtocolVersion 职责：标识输出契约版本。使用：供生成或扫描使用。边界：仅定义稳定取值。
	ProtocolVersion = 1
	// MinStarCount 职责：限制最小星数。使用：供生成或扫描使用。边界：仅定义稳定取值。
	MinStarCount = 32
	// MaxStarCount 职责：限制最大星数。使用：供生成或扫描使用。边界：仅定义稳定取值。
	MaxStarCount = 64
	// MinSeed 职责：限制种子下界。使用：供生成或扫描使用。边界：仅定义稳定取值。
	MinSeed = 0
	// MaxSeed 职责：限制种子上界。使用：供生成或扫描使用。边界：仅定义稳定取值。
	MaxSeed = 99_999_999
	// MaxSeedListLength 职责：限制列表输入长度。使用：供生成或扫描使用。边界：仅定义稳定取值。
	MaxSeedListLength = 1_000_000
	// OilRuleMultiplier 职责：还原原油规则单位。使用：供生成或扫描使用。边界：仅定义稳定取值。
	OilRuleMultiplier = 25_000
	// OilRate 职责：输出原油每秒产量。使用：供生成或扫描使用。边界：仅定义稳定取值。
	OilRate = 0.00004
	// MaxRuleDepth 职责：限制逻辑组层数。使用：供生成或扫描使用。边界：仅定义稳定取值。
	MaxRuleDepth = 3
	// MaxRuleLeaves 职责：限制叶子数量。使用：供生成或扫描使用。边界：仅定义稳定取值。
	MaxRuleLeaves = 16
	// MaxRuleNodes 职责：限制节点总数。使用：供生成或扫描使用。边界：仅定义稳定取值。
	MaxRuleNodes = 40
	// DefaultWorkers 职责：选择当前可用并发度。使用：供生成或扫描使用。边界：仅定义稳定取值。
	DefaultWorkers = 0
	// CheapBatch 职责：分配恒星规则批次。使用：供生成或扫描使用。边界：仅定义稳定取值。
	CheapBatch = 2048
	// PlanetBatch 职责：分配行星规则批次。使用：供生成或扫描使用。边界：仅定义稳定取值。
	PlanetBatch = 256
	// EstimateBatch 职责：分配估算批次。使用：供生成或扫描使用。边界：仅定义稳定取值。
	EstimateBatch = 128
	// ActualBatch 职责：分配模拟批次。使用：供生成或扫描使用。边界：仅定义稳定取值。
	ActualBatch = 16
	// MaxBatch 职责：限制单个任务批次。使用：供生成或扫描使用。边界：仅定义稳定取值。
	MaxBatch = 4096
	// SpeedPoints 职责：限制速率采样长度。使用：供生成或扫描使用。边界：仅定义稳定取值。
	SpeedPoints = 24
	// ProgressMillis 职责：设置默认节流毫秒数。使用：供生成或扫描使用。边界：仅定义稳定取值。
	ProgressMillis = 200
)

// ResourceMultipliers 职责：提供资源倍率。使用：供校验和选项显示。边界：每次返回副本。
func ResourceMultipliers() [10]float64 { return [...]float64{.1, .5, .8, 1, 1.5, 2, 3, 5, 8, 100} }

// HiveInitialColonies 职责：提供初始占领系数。使用：校验黑雾参数。边界：每次返回副本。
func HiveInitialColonies() [7]float64 { return [...]float64{.01, .25, .5, .75, 1, 1.5, 2} }

// HiveMaxDensities 职责：提供巢穴密度。使用：校验黑雾参数。边界：每次返回副本。
func HiveMaxDensities() [5]float64 { return [...]float64{1, 1.5, 2, 2.5, 3} }

// MaxCompositeDepth 职责：限制统计树深度。使用：两层统计组与计数条件包裹恒星规则。边界：包含叶子。
const MaxCompositeDepth = 6

// MaxCompositeLeaves 职责：限制统计树叶子。使用：分组搜索。边界：每组仍受恒星规则限制。
const MaxCompositeLeaves = 256

// MaxCompositeNodes 职责：限制统计节点总量。使用：拒绝过大的输入。边界：包括逻辑组。
const MaxCompositeNodes = MaxRuleNodes*16 + 33

// MaxWorkers 职责：限制工作区总内存。使用：并发度校验。边界：默认仍取可用处理器数。
const MaxWorkers = 256

// PageSize 职责：指定命中分页大小。使用：后端查询和页面分页器。边界：导出单独分块。
const PageSize = 20

// FileLimit 职责：限制导入字节数。使用：规则与列表文件。边界：多选文件合计计算。
const FileLimit = 10 << 20
