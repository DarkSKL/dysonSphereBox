package quant

// 文件职责：定义量化求解的制造、能力和交付结果。使用：生成桥梁与统计接口。边界：精确分数为准，浮点值仅作兼容投影。

import (
	"DysonSphereBox/helper/factory/statistics"
)

// Production 职责：承载量化到生成的产线桥梁；使用：量化边界；边界：兼容既有浮点字段并提供无损精确字段，不访问系统资源。
type Production struct {
	// ProliferatorMode 职责：保存量化喷涂模式 0..4；使用：显示原方案；边界：区别蓝图 acceleratorMode。
	ProliferatorMode int `json:"proliferatorMode"`
	// RecipeID 职责：保存原型配方；使用：引擎传递；边界：同一方案内每条配方至多一行。
	RecipeID int `json:"recipeId"`
	// MachineCount 职责：保存精确向上取整后的整数机器数；使用：引擎传递；边界：由精确有理数分子分母向上取整。
	MachineCount int `json:"machineCount"`
	// ExactMachineCount 职责：保存精确机器数浮点投影；使用：兼容调用方；边界：精确无损值见 ExactMachineCountExact。
	ExactMachineCount float64 `json:"exactMachineCount"`
	// ExactMachineCountExact 职责：保存精确机器数无损分数与十进制；使用：精确核验与展示；边界：与 MachineCount 一致。
	ExactMachineCountExact *ExactNumber `json:"exactMachineCountExact,omitempty"`
	// RoundingMargin 职责：保存取整余量浮点投影；使用：兼容调用方；边界：精确无损值见 RoundingMarginExact。
	RoundingMargin float64 `json:"roundingMargin"`
	// RoundingMarginExact 职责：保存取整余量无损分数与十进制；使用：精确核验；边界：等于 MachineCount - ExactMachineCount。
	RoundingMarginExact *ExactNumber `json:"roundingMarginExact,omitempty"`
	// RunsPerMinuteExact 职责：保存本产线每分钟精确配方执行次数；使用：精确守恒核验与台数换算；边界：严格为正。
	RunsPerMinuteExact *ExactNumber `json:"runsPerMinuteExact,omitempty"`
	// MachineType 职责：保存参考机器枚举；使用：引擎传递；边界：不隐式改变单位。
	MachineType int `json:"machineType"`
	// MachineLv 职责：保存机器等级；使用：引擎传递；边界：不隐式改变单位。
	MachineLv int `json:"machineLv"`
	// BeltLv 职责：保存传送带等级；使用：引擎传递；边界：不隐式改变单位。
	BeltLv int `json:"beltLv"`
	// MachineID 职责：保存设施原型；使用：引擎传递；边界：不隐式改变单位。
	MachineID int `json:"machineId"`
	// OutputCount 职责：保存期望的主产物每分钟净产出浮点投影；使用：需求守恒及蓝图节点计划；边界：精确无损值见 OutputExact。
	OutputCount float64 `json:"outputCount"`
	// OutputExact 职责：保存期望的主产物每分钟净产出无损值；使用：精确核验与界面精准显示；边界：不随机器取整扩大。
	OutputExact *ExactNumber `json:"outputExact,omitempty"`
	// MainItemID 职责：保存主产物原型；使用：引擎传递；边界：必须属于该配方 Results 且净系数为正。
	MainItemID int `json:"mainItemId"`
	// ProductionMode 职责：保存参考喷涂模式；使用：引擎传递；边界：不隐式改变单位。
	ProductionMode int `json:"productionMode"`
	// IncreaseLv 职责：保存喷涂等级；使用：引擎传递；边界：不隐式改变单位。
	IncreaseLv int `json:"increaseLv"`
	// IncreasePoints 职责：保存实际点数；使用：引擎传递；边界：不隐式改变单位。
	IncreasePoints int `json:"increasePoints"`
	// Inputs 职责：保存本产线每分钟净消耗（含增产剂）；使用：节点图入边；边界：同一物品出入相抵后只出现在一侧。
	Inputs []ItemRate `json:"inputs"`
	// Outputs 职责：保存本产线每分钟净产出（主产物与副产物）；使用：节点图出边；边界：主产物等于 OutputCount/OutputExact。
	Outputs []ItemRate `json:"outputs"`
	// PowerMW 职责：保存本产线制造工作功耗 MW 浮点投影；使用：节点功耗显示；边界：精确值见 PowerMWExact。
	PowerMW float64 `json:"powerMw"`
	// PowerMWExact 职责：保存本产线制造工作功耗无损值；使用：精确核验与汇总；边界：合计精确等于 Result.PowerMWExact。
	PowerMWExact *ExactNumber `json:"powerMwExact,omitempty"`
	// Capacity 职责：保存配置下整数机器的满负荷能力；使用：区分期望净流与额定能力；边界：旧快照可缺省，不代表游戏实测或整线供料保证。
	Capacity *ProductionCapacity `json:"capacity,omitempty"`
	// TargetItemIDs 职责：保存本产线服务的目标物品（按目标顺序）；使用：蓝图按目标分区与节点流着色；边界：多于一个即为共用产线，空表示只供副产物剩余。
	TargetItemIDs []int `json:"targetItemIds"`
}

// ProductionCapacity 职责：承载已选设备、配方和喷涂的整数机器满负荷能力；使用：能力展示及物理端口规划；边界：全部由精确有理数引擎计算，不代表游戏实测速率。
type ProductionCapacity struct {
	// Basis 职责：标识能力来自配置计算；使用：前端区分测产与额定值；边界：configured-full-load 不证明蓝图运输或外部供给足额。
	Basis string `json:"basis"`
	// OutputPerMinute 职责：保存全线主产物满负荷净产出浮点投影；使用：与 OutputCount 并列；边界：精确值见 OutputPerMinuteExact。
	OutputPerMinute float64 `json:"outputPerMinute"`
	// OutputPerMinuteExact 职责：保存全线主产物满负荷净产出无损值；使用：精确能力校验；边界：同物品循环原料已抵消。
	OutputPerMinuteExact *ExactNumber `json:"outputPerMinuteExact,omitempty"`
	// OutputPerMachinePerMinute 职责：保存单机主产物满负荷净产出浮点投影；使用：整数设备能力解释；边界：精确值见 OutputPerMachinePerMinuteExact。
	OutputPerMachinePerMinute float64 `json:"outputPerMachinePerMinute"`
	// OutputPerMachinePerMinuteExact 职责：保存单机主产物满负荷净产出无损值；使用：精确台数计算与能力校验；边界：严格按原版精确分数计算。
	OutputPerMachinePerMinuteExact *ExactNumber `json:"outputPerMachinePerMinuteExact,omitempty"`
	// CyclesPerMinute 职责：保存单机每分钟等效配方执行次数浮点投影；使用：解释周期与每次产出；边界：精确值见 CyclesPerMinuteExact。
	CyclesPerMinute float64 `json:"cyclesPerMinute"`
	// CyclesPerMinuteExact 职责：保存单机每分钟精确配方执行次数；使用：精确能力复核；边界：不乘每次产物件数。
	CyclesPerMinuteExact *ExactNumber `json:"cyclesPerMinuteExact,omitempty"`
	// Inputs 职责：保存全线满负荷净消耗；使用：条件供料能力展示；边界：不能替换期望流图的 Inputs。
	Inputs []ItemRate `json:"inputs"`
	// Outputs 职责：保存全线满负荷净产出；使用：主副产物能力展示；边界：不能替换期望流图的 Outputs。
	Outputs []ItemRate `json:"outputs"`
	// GrossInputs 职责：保存全线满负荷毛消耗；使用：包含循环物料及增产剂的设备端口规划；边界：与 GrossOutputs 同物品时必须保留两侧。
	GrossInputs []ItemRate `json:"grossInputs"`
	// GrossOutputs 职责：保存全线满负荷毛产出；使用：包含循环及副产物的设备端口规划；边界：毛产出不全部等于可对外净供给。
	GrossOutputs []ItemRate `json:"grossOutputs"`
	// Utilization 职责：保存期望负荷占整数机器能力的比例浮点投影；使用：解释取整余量；边界：精确值见 UtilizationExact。
	Utilization float64 `json:"utilization"`
	// UtilizationExact 职责：保存期望负荷占比无损分数；使用：精确能力复核；边界：范围 (0, 1]。
	UtilizationExact *ExactNumber `json:"utilizationExact,omitempty"`
	// PowerMW 职责：保存全线整数机器满负荷工作功耗 MW 浮点投影；使用：与期望功耗对照；边界：精确值见 PowerMWExact。
	PowerMW float64 `json:"powerMw"`
	// PowerMWExact 职责：保存全线整数机器满负荷工作功耗无损值；使用：精确核验；边界：不含待机、电网与运输设施。
	PowerMWExact *ExactNumber `json:"powerMwExact,omitempty"`
}

// ItemRate 职责：承载每分钟物品量；使用：量化边界；边界：精确核验与流图优先使用 Exact。
type ItemRate struct {
	// ItemID 职责：保存物品原型；使用：引擎传递；边界：不隐式改变单位。
	ItemID int `json:"itemId"`
	// Name 职责：保存物品名；使用：引擎传递；边界：不隐式改变单位。
	Name string `json:"name"`
	// RatePerMinute 职责：保存每分钟速率浮点投影；使用：兼容调用方与蓝图引擎；边界：精确值见 Exact。
	RatePerMinute float64 `json:"ratePerMinute"`
	// Exact 职责：保存每分钟速率无损分数与十进制；使用：精确守恒核验与金融精度展示；边界：严格为正。
	Exact *ExactNumber `json:"exact,omitempty"`
}

// Result 职责：承载已求解方案；使用：量化边界；边界：所有核心数值由精确有理数求得后再投影兼容浮点字段，不访问系统资源。
type Result struct {
	// Statistics 职责：提供派生分析数据；使用：后续分析页；边界：可重算，旧快照可缺省，不能作为生成权威输入。
	Statistics *statistics.Report `json:"statistics,omitempty"`
	// Targets 职责：保存最终交付目标（原显式目标与派生交付按物品合并）；使用：总线区分净导出与内部流量；边界：不从产线顺序推测。
	Targets []Target `json:"targets"`
	// ByproductTargets 职责：保存实际做出的额外净目标；使用：产业规划区分原订单与余料加工；边界：不重复写入量化 JSON，完整净交付见 Targets。
	ByproductTargets []Target `json:"-"`
	// DerivedTargetItemIDs 职责：标识含正算派生交付的目标物品 ID 集合；使用：画布区分原目标锚点与正算产出；边界：已排序去重，子集于 Targets。
	DerivedTargetItemIDs []int `json:"derivedTargetItemIds"`
	// DeliverItemIDs 职责：回显规范化后的显式交付选择；使用：快照复核与工作区回放；边界：升序去重，零余量的有效选择仍保留。
	DeliverItemIDs []int `json:"deliverItemIds,omitempty"`
	// DerivedTargets 职责：保存每项派生交付的精确增量明细；使用：当同物品兼有显式目标与派生增量时区分两部分来源；边界：不重复入账物料守恒。
	DerivedTargets []DerivedTarget `json:"derivedTargets"`
	// Dataset 职责：保存数据集键；使用：引擎传递；边界：不隐式改变单位。
	Dataset string `json:"dataset"`
	// DataVersion 职责：保存数据指纹；使用：引擎传递；边界：不隐式改变单位。
	DataVersion string `json:"dataVersion"`
	// GameVersion 职责：保存游戏版本；使用：引擎传递；边界：不隐式改变单位。
	GameVersion string `json:"gameVersion"`
	// PlanID 职责：保存精确请求指纹；使用：服务快照缓存与篡改校验；边界：区分投影到同一 float64 的不同精确输入。
	PlanID string `json:"planId"`
	// Productions 职责：保存制造产线；使用：引擎传递；边界：同配方至多一行。
	Productions []Production `json:"productions"`
	// RawInputs 职责：保存原矿或外部输入；使用：引擎传递；边界：只记录实际取用量大于零的条目。
	RawInputs []ItemRate `json:"rawInputs"`
	// ExternalInputItemIDs 职责：标识显式外供而非纯原矿的 RawInputs；使用：流图与边界诊断；边界：去重且每一项均对应正数 RawInputs。
	ExternalInputItemIDs []int `json:"externalInputItemIds"`
	// UnsupportedInputs 记录因设施不受支持而被迫停止展开的原料，跨星分工不能将其视作玩家主动声明的外供。
	UnsupportedInputs []ItemRate `json:"-"`
	// FlowGraph 职责：保存后端生成的规范供需边和 SCC 顺序；使用：画板展示与蓝图规划共用；边界：生成时必须由可信物料字段重建，不信任请求中任意修改的边。
	FlowGraph *FlowGraph `json:"flowGraph,omitempty"`
	// Leftovers 职责：保存净溢出副产物；使用：引擎传递；边界：不访问系统资源。
	Leftovers []ItemRate `json:"leftovers"`
	// Byproducts 职责：提供联产物料的内部利用、目标交付和持续过剩；使用：运行规划与界面；边界：旧方案可缺省，不能替代规范流图。
	Byproducts []ByproductBalance `json:"byproducts"`
	// PowerMW 职责：保存制造工作能耗 MW 浮点投影；使用：引擎传递；边界：精确值见 PowerMWExact。
	PowerMW float64 `json:"powerMw"`
	// PowerMWExact 职责：保存制造工作能耗无损汇总；使用：精确核验；边界：等于全部 Productions.PowerMWExact 之和。
	PowerMWExact *ExactNumber `json:"powerMwExact,omitempty"`
	// MachineCount 职责：保存制造建筑总数；使用：引擎传递；边界：等于全部 Productions.MachineCount 之和。
	MachineCount int `json:"machineCount"`
	// LPCost 职责：保存 LP 诊断目标浮点投影；使用：引擎传递；边界：精确值见 LPCostExact。
	LPCost float64 `json:"lpCost"`
	// LPCostExact 职责：保存 LP 主目标精确无损值（含固定列常数项）；使用：精确核验；边界：不代表真实游戏功耗。
	LPCostExact *ExactNumber `json:"lpCostExact,omitempty"`
	// KeyItems 职责：保存循环关键物品；使用：引擎传递；边界：不隐式改变单位。
	KeyItems []int `json:"keyItems"`
	// Warnings 职责：保存明确警告（含过剩、自喷忽略与闭环冷启动预填提示）；使用：界面提示；边界：不替代错误处理。
	Warnings []string `json:"warnings"`
	// Amounts 职责：保存按物品汇总的每分钟净执行/外供量，供兼容对拍；使用：引擎传递；边界：多配方合产同一物品时为该物品总净产出。
	Amounts map[string]float64 `json:"amounts"`
}
