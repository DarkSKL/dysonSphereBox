package industryplan

import (
	"DysonSphereBox/helper/quant"
	"context"
)

// Request 职责：定义全新产线与全球规划设置；使用：调用 Plan；边界：固定量化配方与设备。
type Request struct {
	// byproductTrial 职责：保存可选加工当轮的仓位与量化证据；使用：失败后选择低一档；边界：不限制普通主订单。
	byproductTrial *byproductTrial
	// retainDevelopmentSeed 让普通基准额外留存其实际配方和分工，供本次同产量撤站试排。
	retainDevelopmentSeed bool
	// organicOpeningSurvey 只给先行的新工艺设置联合矿源让步，不改变普通或完整复验的限制。
	organicOpeningSurvey *organicOpeningSurvey
	// retainedMiningCapacity 仅在同一快照的获选分工中承认此前实装矿口的下界。
	retainedMiningCapacity map[resourceSite]float64
	// coalMiningUpper 仅在获选域与当前施工设置通过校验后参与逐星派矿，零值也是已证上界。
	coalMiningUpper map[int64]float64
	// autoExpansionCenter 保留首轮自动选址的语义。扩产锁定同一交付中心时，制造仍可在获选旱星间分担。
	autoExpansionCenter bool
	energySupply        []quant.ItemRate
	// preferLowPhotonPower 只在外供光子超额时优先比较耗光子更少的自动电源。
	preferLowPhotonPower bool
	// conserveFuelRaw 仅在常规分工耗尽时标出与制造争用的直燃原料。固定电源仍按原合同执行。
	conserveFuelRaw int
	// 原炼油配方施工后备只运行一次，避免联产或裂解失败后再次选择同一配方。
	keepOilRecipe bool
	// 光栅石支路施工失败后，恢复仅用可燃冰联产的版本。
	keepLatticeRecipe bool
	// 只在本次能源迭代回收过量辅助生产后，优先继续使用已选中的可行自动电源。
	settledAutoPower map[int64]int
	// 仅当前候选在重复循环中记录自动燃料机组，对反复变化的星球尝试已出现过的较高台数。
	cyclePlants *fuelPlantCycle
	// autoPlantFloor 保存当前报价的自动机组下限，来自本轮配平循环或同合同迁厂释放的同型设备。
	autoPlantFloor map[resourceSite]int
	// 仅给实际蓝图复核的单星试排或已确认总量不足的矿种开放共享上界。
	probeSharedMining bool
	sharedMiningItems map[int]bool
	// 补计发电燃料、透镜与副产物在定电源之后才分配的外运负荷。
	postPowerShipping map[int64]float64
	// ConstructionInserterLevel 由施工入口按存档设定，用于估算各配方必须安装的分拣器功耗。
	ConstructionInserterLevel int `json:"-"`
	// ConstructionBeltLevel 由施工入口按存档设定，用于按单带容量估算机器行与喷涂机。
	ConstructionBeltLevel int `json:"-"`
	// ConstructionDroneCargo 携带实档单架无人机载量，供大单初排预估本地配送；零表示没有科技依据。
	ConstructionDroneCargo int `json:"-"`
	// Energy、Dyson 职责：保存电源和光子前提；使用：完整规划；边界：只对本次快照生效。
	Energy EnergySettings `json:"energy"`
	Dyson  DysonSettings  `json:"dyson"`
	// DevelopFully 在原始交付量下尽量合并施工星球，最终工包通过核验后才可交付。
	DevelopFully            bool          `json:"developFully"`
	Quant                   quant.Request `json:"quant"`
	CenterPlanetID          int64         `json:"centerPlanetId"`
	DeliveryPlanetIDs       map[int]int64 `json:"deliveryPlanetIds"`
	TargetPlanetIDs         []int64       `json:"targetPlanetIds,omitempty"`
	Preference              string        `json:"preference"`
	Profile                 string        `json:"profile"`
	EnableMining            *bool         `json:"enableMining"`
	EnableOrbitalCollectors *bool         `json:"enableOrbitalCollectors"`
	EnableLogistics         *bool         `json:"enableLogistics"`
	EnableStorage           *bool         `json:"enableStorage"`
	EnablePower             bool          `json:"enablePower"`
	EnableFuel              bool          `json:"enableFuel"`
	StoragePlanetID         int64         `json:"storagePlanetId"`
	AllowDistributedStorage bool          `json:"allowDistributedStorage,omitempty"`
	// ByproductProductIDs 按选择顺序用主订单的净余料加工成品；空列表关闭加工。
	ByproductProductIDs      []int             `json:"byproductProductIds,omitempty"`
	AllowByproductSupplement bool              `json:"allowByproductSupplement,omitempty"`
	StorageMinutes           float64           `json:"storageMinutes"`
	Mining                   MiningSettings    `json:"mining"`
	Logistics                LogisticsSettings `json:"logistics"`
}

// canDistributeStorage 仅在玩家允许分仓且未指定仓储星时启用产地暂存。
func (r Request) canDistributeStorage() bool {
	return enabled(r.EnableStorage, true) && r.StoragePlanetID == 0 && r.AllowDistributedStorage
}

// deliveryPlanet 优先使用交付行指定的星球，兼容按物品设置目的地的规划请求。
func (r Request) deliveryPlanet(index int, itemID int) int64 {
	if len(r.TargetPlanetIDs) > 0 {
		return r.TargetPlanetIDs[index]
	}
	return r.DeliveryPlanetIDs[itemID]
}

// MiningSettings 职责：描述固体矿设备与科技；使用：由资源点数估算新建设备；边界：速率采用件/分钟。
type MiningSettings struct {
	// MaximizeOutput 职责：启用已用固矿矿堆的扩采；使用：逐星施工时核对出矿带；边界：旧请求按目标布矿。
	MaximizeOutput     bool    `json:"maximizeOutput,omitempty"`
	FacilityID         int     `json:"facilityId"`
	CoveredVeins       float64 `json:"coveredVeins"`
	SpeedMultiplier    float64 `json:"speedMultiplier"`
	FacilityMultiplier float64 `json:"facilityMultiplier"`
}

// LogisticsSettings 职责：定义固定舰船物流参数；使用：估算线路运力；边界：速度采用游戏米/秒。
type LogisticsSettings struct {
	// WarpEnabled 由科技或模拟设置决定曲速航行；nil 沿用调用方以速度配置曲速的旧行为。
	WarpEnabled          *bool   `json:"warpEnabled,omitempty"`
	CargoPerVessel       float64 `json:"cargoPerVessel"`
	CruiseSpeed          float64 `json:"cruiseSpeed"`
	WarpSpeed            float64 `json:"warpSpeed"`
	WarpDistance         float64 `json:"warpDistance"`
	TurnaroundSeconds    float64 `json:"turnaroundSeconds"`
	SpeedMultiplier      float64 `json:"speedMultiplier"`
	CargoMultiplier      float64 `json:"cargoMultiplier"`
	VesselsPerStation    int     `json:"vesselsPerStation"`
	MaxStationsPerPlanet int     `json:"maxStationsPerPlanet"`
}

// World 职责：提供同一存档时刻的星球快照；使用：全局分工；边界：规划后不访问存档。
type World struct {
	// FactoryLandShare 估算候选星可容纳连续制造工区的陆面比例。仅分担大单时采样，未知地形仍可进入实际施工。
	FactoryLandShare func(context.Context, int64) (float64, bool) `json:"-"`
	// LayoutWorkers 由线程安全的施工入口指定可并行核验的星球数；未指定的校验器继续逐星调用。
	LayoutWorkers int `json:"-"`
	// LayoutVerificationWorkers 仅提高初次施工批次实际派工上限，提前反馈的分支条件仍按 LayoutWorkers，采集及改善批次仍使用原工位。
	LayoutVerificationWorkers int `json:"-"`
	// CheckSourceSites 在多星制造前检查实档采集、接收器和该分工的供电下限。逐星缺口交给同一分工修复流程。
	CheckSourceSites func(context.Context, PlanetPlan) error `json:"-"`
	// FixedMiningUpper 核对本次选定星域的新采固矿上界；无完整覆盖时保持未知。
	FixedMiningUpper func(context.Context, []Planet, int, MiningSettings) (map[int64]float64, error) `json:"-"`
	RemoteRules      func(from, to, item int64) (routed, banned bool)                                `json:"-"`
	RecipeUnlocked   func(id int) bool                                                               `json:"-"`
	SnapshotID       string                                                                          `json:"snapshotId"`
	Planets          []Planet                                                                        `json:"planets"`
	// ResolveResources 按需要精算一个候选星球，不在页面选档时展开整个星系的地形。
	ResolveResources func(context.Context, int64) ([]Resource, bool, error) `json:"-"`
	// CachedResources 职责：读取当前快照已精算的资源；使用：跨任务复用；边界：可选，found 表示完成，known 表示有可用的确定数据。
	CachedResources func(planetID int64) (resources []Resource, known bool, found bool) `json:"-"`
}

// Planet 职责：描述候选星球；使用：分工和距离估算；边界：位置采用存档的游戏米。
type Planet struct {
	Orbit          *PlanetOrbit `json:"-"` // 快照的只读轨道范围，手工世界可留空。
	Radius         float64      `json:"radius,omitempty"`
	ID             int64        `json:"id"`
	StarID         int64        `json:"starId"`
	Name           string       `json:"name"`
	Position       [3]float64   `json:"position"`
	Buildable      bool         `json:"buildable"`
	HasFactory     bool         `json:"hasFactory"`
	ResourcesKnown bool         `json:"resourcesKnown"`
	Resources      []Resource   `json:"resources"`
	WindFactor     float64      `json:"windFactor"`
	Lava           bool         `json:"lava"`
	// DrySurface 仅在固态星主题确认没有液面时为真，用于制造溢出的选址顺序。
	DrySurface bool `json:"-"`
	// resourcesChecked 标出本快照尝试过的星球，精算后仍未知的来源保留为未知。
	resourcesChecked bool
}

// Resource 职责：描述单星球单物品的采集依据；使用：外供与新采集分配；边界：零速率表示缺少可用速率。
type Resource struct {
	ItemID            int      `json:"itemId"`
	Kind              string   `json:"kind"`
	Source            string   `json:"source"`
	Count             float64  `json:"count"`
	RemainingItems    *float64 `json:"remainingItems"`
	BaseRatePerMinute float64  `json:"baseRatePerMinute"`
	CapacityPerMinute float64  `json:"capacityPerMinute"`
	UnitRatePerMinute float64  `json:"unitRatePerMinute"`
	// OilWellRatesPerMinute 保存存档可用井的基础速率；单井出带核对只在新建采集分工中使用。
	OilWellRatesPerMinute []float64 `json:"-"`
}

// Port 职责：描述星球边界净流量；使用：布局验证；边界：速率采用件/分钟，星际角色保留对端星球。
type Port struct {
	ItemID        int     `json:"itemId"`
	Kind          string  `json:"kind"`
	RatePerMinute float64 `json:"ratePerMinute"`
	StorageItems  int     `json:"storageItems"`
	PeerPlanetID  int64   `json:"peerPlanetId"`
}

// Mine 职责：记录外部布置的矿产采集设施；使用：逐星球交付与复核；边界：记录速率依据与可知的耗尽时间。
type Mine struct {
	// minimumCoverageMinutes 只用于本地矿替代后的两端复验。取调拨前两星较短可采时长，零表示无此限制。
	minimumCoverageMinutes float64
	// ConnectedCapacityPerMinute 汇总启用矿区扩采后所有矿机的实际出带额定能力，计划消耗仍取 RatePerMinute。
	ConnectedCapacityPerMinute float64 `json:"connectedCapacityPerMinute,omitempty"`

	ItemID        int     `json:"itemId"`
	Kind          string  `json:"kind"`
	Source        string  `json:"source"`
	FacilityID    int     `json:"facilityId"`
	Count         int     `json:"count"`
	RatePerMinute float64 `json:"ratePerMinute"`
	CoveredItems  *int64  `json:"coveredItems,omitempty"`
	// AvailableMinutes 按实际覆盖储量与目标产量折算，假设采出一件消耗一份矿，不预测单矿枯竭时刻。
	AvailableMinutes   *float64 `json:"availableMinutes,omitempty"`
	SpeedMultiplier    float64  `json:"speedMultiplier"`
	FacilityMultiplier float64  `json:"facilityMultiplier"`
}

// PlanetPlan 职责：传递一颗星球的可信制造切片和出入口；使用：逐星球蓝图；边界：可能只有采集或交付。
type PlanetPlan struct {
	// OrbitRoutes 只在正式施工时提供按轨道复算的出站明细。原始物料试排仍按快照优选。
	OrbitRoutes []Route `json:"-"`
	// materialQuote 表示正在选择工地，专用补给和在途分流尚未施工。不能作为最终图纸复用。
	materialQuote bool
	// DirectChargeMW 仅供报价核对纯带路直供的整轨道充电下限，正式配船由实装货槽重新计算。
	DirectChargeMW float64 `json:"-"`
	// Inbound 按物品累计各发货星去程的整船订单，供单星收货落位与重签使用。
	Inbound []InboundCargo `json:"-"`
	// WarpDisabled 标明派船规划未启用曲速，供塔参数与物理合同复核使用。
	WarpDisabled bool `json:"-"`
	// PackStorage 职责：允许大宗自动仓的纯进口余料使用独立槽共塔；使用：单星装配；边界：不变更货物角色或指定仓。
	PackStorage bool `json:"-"`
	// OutboundVesselMW 为本星按满载发船且不抵扣回程带货的平均派船用电。
	OutboundVesselMW float64 `json:"outboundVesselMw,omitempty"`
	// OutboundFleet 按货种列出本星发船的并发船时；每座实际远供塔共享其全部船位。
	OutboundFleet     []FleetCargo `json:"outboundFleet,omitempty"`
	VesselsPerStation int          `json:"vesselsPerStation,omitempty"`
	FleetStationLimit int          `json:"fleetStationLimit,omitempty"`
	// CanRelocate 是本次单星核验的搜索提示。另有已开工星球可承接时，可先反馈拥挤地带，完整纬区仍保留后备。
	CanRelocate bool `json:"-"`
	// NearbyExportRelays 仅为本轮报价优先就近安排直发后的剩余外销，不绑定实装货槽。
	NearbyExportRelays bool `json:"-"`
	// SplitFreightQuote 仅在报价中按最新进口需求试排收发分离，正式施工仍按完整轨道货单重新核验。
	SplitFreightQuote bool `json:"-"`
	// CenterRegionsOnly 先恢复前四档中心的完整选优，剩余纬区仍能以原分工重试。
	CenterRegionsOnly bool `json:"-"`
	// DeferFactoryFallback 仅由具有原分工后备的验证器打开。
	DeferFactoryFallback bool `json:"-"`
	// RetryFactoryTemplates 恢复同一选区原模板，停用初次限时模板。
	RetryFactoryTemplates bool `json:"-"`
	// SinglePlanet 标记整次分工仅在本星施工，允许单星直连组合复用同轮的另一种已验证形状。
	SinglePlanet bool `json:"-"`
	// BlockIDs 职责：关联稳定生产模块；使用：局部重排；边界：与 Productions 逐项对应。
	BlockIDs     []string     `json:"-"`
	Photons      *PhotonPlan  `json:"photons,omitempty"`
	ManualRoutes bool         `json:"manualRoutes,omitempty"`
	PlanetID     int64        `json:"planetId"`
	Plan         quant.Result `json:"plan"`
	Ports        []Port       `json:"ports"`
	Mines        []Mine       `json:"mines"`
	StationCount int          `json:"stationCount"`
	VesselCount  int          `json:"vesselCount"`
	// WarpDistance 将估算所用的曲速启用距离写入本星新塔，单位游戏米。
	WarpDistance float64    `json:"warpDistance"`
	Power        *PowerPlan `json:"power,omitempty"`
}

// PowerPlan 职责：定义逐星供电、储能和燃料合同；使用：蓝图发电设施；边界：额定发电与实际负荷分别记录。
type PowerPlan struct {
	// Sources 职责：保存混合电源及储能设备；使用：新规划；边界：旧字段仅回显第一种燃料设备。
	Sources           []PowerSource `json:"sources,omitempty"`
	FacilityID        int           `json:"facilityId"`
	FuelItemID        int           `json:"fuelItemId"`
	Count             int           `json:"count"`
	FuelRatePerMinute float64       `json:"fuelRatePerMinute"`
	PowerMW           float64       `json:"powerMw"`
	ExternalGridMW    float64       `json:"externalGridMw,omitempty"`
	RequiredMW        float64       `json:"requiredMw"`
}

// PlanetActual 职责：回传蓝图可验证吞吐与缓存；使用：规划终检；边界：只填实际支持的角色。
type PlanetActual struct {
	// SailingShares 按整星塔号、货物和收货星记录分航程实配份额。存在时需逐条重验船时、曲速和补能。
	SailingShares map[int32]map[int]map[int64]float64 `json:"-"`
	// Charging 保留已落位星际塔的充电凭证，拆图后按坐标与原始参数复核。
	Charging []StationCharge `json:"-"`
	// StartupReserveMW 计算预充时另留的非塔待机与供料功率，不改变稳态负荷。
	StartupReserveMW float64 `json:"-"`
	// PlanetaryChargeJoules 记录行星物流站同时充电的每帧焦耳，不能挪作星际塔预充余量。
	PlanetaryChargeJoules int64 `json:"-"`
	// WarperFeed 标识实际为本星船队补给的物流塔，仅使用其编号和坐标。
	WarperFeed *FleetStation `json:"-"`
	// InboundCapacity 记录实物远程需求槽逐槽取整后能接收的船次，供换线和扩采再验。
	InboundCapacity map[int]int `json:"-"`
	// InboundSinks 保存直接进料和中转槽可消纳的速率及相应整船容量。
	InboundSinks []InboundSink `json:"-"`
	// ConnectedMining 记录施工实体接入物流塔的固矿额定速率，仅为下一档试算选起点。
	ConnectedMining map[int]float64 `json:"-"`
	// CoveredMining 按固矿物品保存实装矿机去重覆盖的储量。缺项表示没有已知的有限储量。
	CoveredMining map[int]int64  `json:"-"`
	Fleet         []FleetStation `json:"fleet,omitempty"`
	Ports         []Port         `json:"ports"`
	Warnings      []string       `json:"warnings"`
	Artifact      any            `json:"-"`
	Power         *PowerPlan     `json:"power,omitempty"`
	// LocalFreight 为实摆的本地配送预算。用于同次补电试价及导出原值核对，nil 表示没有计量结果。
	LocalFreight []quant.ItemRate `json:"-"`
	// FuelFeedMW 记录实际燃料机组附带的分拣器和塔等耗电，换机组的试价会先扣除这部分。
	FuelFeedMW float64 `json:"-"`
}

// Validator 职责：在父任务下生成和复核一颗星球；使用：Plan；边界：取消随父任务传播。
type Validator func(context.Context, PlanetPlan) (PlanetActual, error)

// FleetCargo 给出一种远供货物的等效在途船数，船时可由多座实际具有此货槽的塔承担。
type FleetCargo struct {
	// DirectRatePerMinute 仅在保留直供出带量、重签实际航向后填写，不能用改变后的船时占比反推原带速。
	DirectRatePerMinute float64 `json:"-"`
	// MaxTripEnergyMJ 是该货种最耗电的一次派船，用于核对储电下降时的充电速率。
	MaxTripEnergyMJ float64 `json:"-"`
	// TripsPerShipSecond 按该货物总发船频率除以总船时得到，乘逐塔船时即该塔每秒满载发船数。
	TripsPerShipSecond float64 `json:"-"`
	// FlowVesselMW 为固定槽口发运速率与船时后，各可行航向组合的耗电上界，零表示沿用单航向上界。
	FlowVesselMW float64 `json:"-"`
	// WarperRatePerMinute 在整星合同中为该货全部航线用量，在逐塔回执中为按派船比例分摊的用量。
	WarperRatePerMinute float64 `json:"-"`
	ItemID              int     `json:"itemId"`
	VesselLoad          float64 `json:"vesselLoad"`
	// MaxVesselMW 是该货种各出航路线中每艘占用船时的最大平均扣电，用于逐塔核对充电档位。
	MaxVesselMW float64 `json:"maxVesselMw,omitempty"`
}

// FleetStation 是玩家在实物远供塔上装船的清单。经纬度为度，建筑索引取整星蓝图拆分前的编号。
type FleetStation struct {
	BuildingIndex int32        `json:"buildingIndex"`
	Longitude     float64      `json:"longitude"`
	Latitude      float64      `json:"latitude"`
	Vessels       int          `json:"vessels"`
	Cargo         []FleetCargo `json:"cargo"`
}

// Route 职责：说明星际物品运输与船队负载；使用：全局复核和界面；边界：速率和航时是固定参数下的估计。
type Route struct {
	// OrbitMinMeters、OrbitMaxMeters 包含两端天体半径，供实物塔复核派遣门槛。Distance 保留计价中心距。
	OrbitMinMeters float64 `json:"-"`
	OrbitMaxMeters float64 `json:"-"`
	// OutboundSeconds 由同次派船报价计算，不含返航和周转。
	OutboundSeconds float64 `json:"-"`
	// VesselEnergyMJ 与 VesselPowerMW 分别是一次派遣扣电与本行满载船次的平均用电。
	VesselEnergyMJ      float64 `json:"vesselEnergyMj,omitempty"`
	VesselPowerMW       float64 `json:"vesselPowerMw,omitempty"`
	FromPlanetID        int64   `json:"fromPlanetId"`
	ToPlanetID          int64   `json:"toPlanetId"`
	ItemID              int     `json:"itemId"`
	RatePerMinute       float64 `json:"ratePerMinute"`
	Distance            float64 `json:"distance"`
	RoundTripSeconds    float64 `json:"roundTripSeconds"`
	VesselLoad          float64 `json:"vesselLoad"`
	WarperRatePerMinute float64 `json:"warperRatePerMinute"`
	Interstellar        bool    `json:"interstellar"`
}

// External 职责：说明需要调用方补充的前提；使用：结果展示与验收；边界：按地点、物品和真实缺口记录。
type External struct {
	PlanetID      int64   `json:"planetId"`
	PeerPlanetID  int64   `json:"peerPlanetId,omitempty"`
	ItemID        int     `json:"itemId"`
	RatePerMinute float64 `json:"ratePerMinute"`
	PowerMW       float64 `json:"powerMw,omitempty"`
	Kind          string  `json:"kind"`
	// OrbitalSupply 职责：补充轨道采集指引；使用：工作区根据获选缺口和存档资源添加；边界：缺省时沿用普通外供语义。
	OrbitalSupply *OrbitalSupply `json:"orbitalSupply,omitempty"`
}

// OrbitalSupply 职责：记录可供玩家挑选的轨道采集星；使用：报告与施工说明；边界：规划未分配采集星或远程收货运力。
type OrbitalSupply struct {
	// Candidates 职责：列出存档中有资源依据且未发现禁运的气态星；使用：玩家自行选择；边界：缺省表示无可列出的候选，不表示已选源或已接通。
	Candidates []OrbitalCandidate `json:"candidates,omitempty"`
}

// OrbitalCandidate 职责：标识有自然产出证据的巨星；使用：星图定位及导出说明；边界：不代表采集器已放置或吞吐已核验。
type OrbitalCandidate struct {
	// PlanetID 职责：关联选档时的星球；使用：与星图站点匹配；边界：不是已分配的供货端。
	PlanetID int64 `json:"planetId"`
	// Name 职责：提供存档中的星系与星球名称；使用：游戏内查找；边界：没有名称时可显示编号。
	Name string `json:"name,omitempty"`
}

// Progress 职责：报告候选和验证进度；使用：父任务进度；边界：调用在任务主协程串行执行。
type Progress struct {
	Phase     string `json:"phase"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
	PlanetID  int64  `json:"planetId"`
	// WorkDone 和 WorkTotal 为本次分工的布局工作量，仅供任务估时使用。
	WorkDone     int  `json:"-"`
	WorkTotal    int  `json:"-"`
	SimpleLayout bool `json:"-"`
	// RepairReason 保留真实存档验收需要的首个布局失败原因，不作为界面文案。
	RepairReason string `json:"-"`
	// Trace 只在有明确决策或回执时携带展示信息，不影响估时及核验。
	Trace *ProgressTrace `json:"-"`
}

// ResourceGap 说明全星区采集能力与原料需求的差额，供布局前判断；可用速率仍须通过矿机落位复核。
type ResourceGap struct {
	ItemID              int      `json:"itemId"`                        // 所需原料。
	RequiredPerMinute   float64  `json:"requiredPerMinute"`             // 量化后的净需求。
	AvailablePerMinute  float64  `json:"availablePerMinute"`            // 已查明矿点按当前矿速估算的采集上限。
	ShortfallPerMinute  float64  `json:"shortfallPerMinute"`            // 需求减已查采速上限；调查完成后才是确定缺口下界。
	KnownRemainingItems *float64 `json:"knownRemainingItems,omitempty"` // 已查空闲固矿点剩余件数，液体、无限或数量尚不明时省略。
	PendingPlanets      int      `json:"pendingPlanets"`                // 可能供给该原料、尚可精算的星球。
	UnknownPlanets      int      `json:"unknownPlanets"`                // 已查询但仍无法确认供给的星球。
}

// ExpansionRange 记录同一批建设星实际通过和试算失败的目标倍率，供施工包复核充分开发的收敛情况。
type ExpansionRange struct {
	VerifiedFactor float64 `json:"verifiedFactor"`
	RejectedFactor float64 `json:"rejectedFactor,omitempty"`
	RejectedStatus string  `json:"rejectedStatus,omitempty"`
	Converged      bool    `json:"converged"` // 已实际收敛到目标区间，不包括仍未查清的试算。
}

// DevelopmentReport 记录同一订单的已验工地集合与合并搜索结果，供展示和导出复核。
// 次数描述本次候选搜索，不能作为所有可能分工中的最优性证明。
type DevelopmentReport struct {
	// Relocations 按验收顺序列出整站合并时由哪颗星接手原工序和矿量。
	Relocations       []DevelopmentRelocation `json:"relocations,omitempty"`
	BaselinePlanetIDs []int64                 `json:"baselinePlanetIds"` // 普通方案通过施工复核的星球。
	BaselinePlanets   int                     `json:"baselinePlanets"`   // 普通方案的施工星数。
	FinalPlanets      int                     `json:"finalPlanets"`      // 最终已验工包的施工星数。
	RemovedPlanetIDs  []int64                 `json:"removedPlanetIds"`  // 普通方案有施工、最终方案无需施工的星球。
	Attempts          int                     `json:"attempts"`          // 实际尝试的撤站分工数。
	UnresolvedTrials  int                     `json:"unresolvedTrials"`  // 未取得完整施工证明的试排数。
	Completed         bool                    `json:"completed"`         // 本轮候选处理完毕，且最终方案已通过核验。
}

// DevelopmentRelocation 是一笔通过整星施工复核的迁移；矿量取撤出星在原合同中的供量。
type DevelopmentRelocation struct {
	FromPlanetID int64            `json:"fromPlanetId"`    // 本次撤出的工地。
	ToPlanetID   int64            `json:"toPlanetId"`      // 接手本项工序或分摊矿量的在用星。
	Machines     int              `json:"machines"`        // 转移的制造设备台数。
	Mines        []quant.ItemRate `json:"mines,omitempty"` // 转移的矿种与额定供量，单位件/分钟。
}

// Result 职责：返回完整全局路线与经核对的星球切片；使用：规划调用方；边界：带前提的交付必须显示条件。
type Result struct {
	developmentSeed *developmentSeed
	// shipmentBackup 只在换线报价到首次实装之间保留互换、直送前的同档原合同，交付时清空。
	shipmentBackup *shipmentQuote
	// Development 只在启用固定目标工地合并时提供，普通订单没有撤站回执。
	Development      *DevelopmentReport `json:"development,omitempty"`
	miningSnapshotID string
	expansionSeed    *assignment
	// autoWarehouseID 保存本候选试排的单仓星，供优先核验与未通过航路预检时寻找备选。
	autoWarehouseID   int64
	postPowerShipping map[int64]float64
	settledAutoPower  map[int64]int
	// fuelSurvey 仅供同一分工在自动选源全部失败后补勘，不能当成已落实的燃料或玩家外供。
	fuelSurvey        []quant.ItemRate
	AchievedTargets   []quant.Target  `json:"achievedTargets"`
	ExtraTargets      []quant.Target  `json:"extraTargets"`
	ByproductProducts []quant.Target  `json:"byproductProducts,omitempty"`
	ExpansionNote     string          `json:"expansionNote"`
	ExpansionRange    *ExpansionRange `json:"expansionRange,omitempty"`
	// EnergyNeeds 职责：回传发电燃料与透镜的制造需求；使用：能源供应链闭合；边界：不作为玩家净交付。
	EnergyNeeds        []quant.ItemRate       `json:"-"`
	ResourcesInspected int                    `json:"resourcesInspected"`
	LimitStage         string                 `json:"limitStage,omitempty"`   // 达到本轮上限的阶段。
	ResourceGaps       []ResourceGap          `json:"resourceGaps,omitempty"` // 还没有足够供给依据的原料。
	CenterPlanetID     int64                  `json:"centerPlanetId"`
	StoragePlanetID    int64                  `json:"storagePlanetId,omitempty"`
	Plan               quant.Result           `json:"plan"`
	Planets            []PlanetPlan           `json:"planets"`
	Routes             []Route                `json:"routes"`
	External           []External             `json:"external"`
	Status             string                 `json:"status"`
	Verified           bool                   `json:"verified"`
	Warnings           []string               `json:"warnings"`
	Preference         string                 `json:"preference"`
	Score              float64                `json:"score"`
	ScoreBasis         string                 `json:"scoreBasis"`
	Logistics          LogisticsSettings      `json:"logistics"`
	Candidates         int                    `json:"candidates"`
	Repairs            int                    `json:"repairs"`
	Actuals            map[int64]PlanetActual `json:"-"`

	// ExternalPhotonSupply 职责：报告各星合计的光子外供；使用：工作区摘要；边界：非外供模式省略。
	ExternalPhotonSupply *ExternalPhotonSupply `json:"externalPhotonSupply,omitempty"`
}
