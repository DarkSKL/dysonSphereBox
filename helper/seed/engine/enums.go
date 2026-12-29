package engine

// 文件职责：定义星体与资源协议枚举。使用：供规则和视图共享。边界：保留 Vocano 历史拼写。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

// StarType 职责：恒星类型编号。使用：按协议名称序列化。边界：内部顺序同时用于数组或掩码。
type StarType uint8

// 恒星类型 职责：标识恒星类型列表。使用：供生成与筛选使用。边界：不能打乱编号。
const (
	// MainSeqStar 职责：主序星恒星类型。使用：匹配协议 MainSeqStar。边界：只在同类枚举内比较。
	MainSeqStar StarType = iota
	// GiantStar 职责：巨星恒星类型。使用：匹配协议 GiantStar。边界：只在同类枚举内比较。
	GiantStar
	// WhiteDwarf 职责：白矮星恒星类型。使用：匹配协议 WhiteDwarf。边界：只在同类枚举内比较。
	WhiteDwarf
	// NeutronStar 职责：中子星恒星类型。使用：匹配协议 NeutronStar。边界：只在同类枚举内比较。
	NeutronStar
	// BlackHole 职责：黑洞恒星类型。使用：匹配协议 BlackHole。边界：只在同类枚举内比较。
	BlackHole
)

// starTypeNames 职责：维护恒星类型名称。使用：按索引转换协议。边界：全局只读。
var starTypeNames = [...]string{"MainSeqStar", "GiantStar", "WhiteDwarf", "NeutronStar", "BlackHole"}

// MarshalText 职责：导出恒星类型名称。使用：用于 JSON 编码。边界：非法编号返回错误。
func (v StarType) MarshalText() ([]byte, error) {
	if int(v) >= len(starTypeNames) {
		return nil, invalid("INVALID_ENUM", "StarType")
	}
	return []byte(starTypeNames[v]), nil
}

// UnmarshalText 职责：解析恒星类型编号。使用：用于 JSON 解码。边界：只接受协议大小写。
func (v *StarType) UnmarshalText(b []byte) error {
	for i, name := range starTypeNames {
		if string(b) == name {
			*v = StarType(i)
			return nil
		}
	}
	return invalid("INVALID_ENUM", "StarType")
}

// SpectrType 职责：光谱编号。使用：按协议名称序列化。边界：内部顺序同时用于数组或掩码。
type SpectrType uint8

// 光谱 职责：标识光谱列表。使用：供生成与筛选使用。边界：不能打乱编号。
const (
	// SpectrM 职责：红色光谱。使用：匹配协议 M。边界：只在同类枚举内比较。
	SpectrM SpectrType = iota
	// SpectrK 职责：橙色光谱。使用：匹配协议 K。边界：只在同类枚举内比较。
	SpectrK
	// SpectrG 职责：黄色光谱。使用：匹配协议 G。边界：只在同类枚举内比较。
	SpectrG
	// SpectrF 职责：黄白光谱。使用：匹配协议 F。边界：只在同类枚举内比较。
	SpectrF
	// SpectrA 职责：白色光谱。使用：匹配协议 A。边界：只在同类枚举内比较。
	SpectrA
	// SpectrB 职责：蓝白光谱。使用：匹配协议 B。边界：只在同类枚举内比较。
	SpectrB
	// SpectrO 职责：蓝色光谱。使用：匹配协议 O。边界：只在同类枚举内比较。
	SpectrO
	// SpectrX 职责：致密星光谱。使用：匹配协议 X。边界：只在同类枚举内比较。
	SpectrX
)

// spectrTypeNames 职责：维护光谱名称。使用：按索引转换协议。边界：全局只读。
var spectrTypeNames = [...]string{"M", "K", "G", "F", "A", "B", "O", "X"}

// MarshalText 职责：导出光谱名称。使用：用于 JSON 编码。边界：非法编号返回错误。
func (v SpectrType) MarshalText() ([]byte, error) {
	if int(v) >= len(spectrTypeNames) {
		return nil, invalid("INVALID_ENUM", "SpectrType")
	}
	return []byte(spectrTypeNames[v]), nil
}

// UnmarshalText 职责：解析光谱编号。使用：用于 JSON 解码。边界：只接受协议大小写。
func (v *SpectrType) UnmarshalText(b []byte) error {
	for i, name := range spectrTypeNames {
		if string(b) == name {
			*v = SpectrType(i)
			return nil
		}
	}
	return invalid("INVALID_ENUM", "SpectrType")
}

// VeinType 职责：矿脉编号。使用：按协议名称序列化。边界：内部顺序同时用于数组或掩码。
type VeinType uint8

// 矿脉 职责：标识矿脉列表。使用：供生成与筛选使用。边界：不能打乱编号。
const (
	// VeinNone 职责：无矿矿脉。使用：匹配协议 None。边界：只在同类枚举内比较。
	VeinNone VeinType = iota
	// VeinIron 职责：铁矿脉。使用：匹配协议 Iron。边界：只在同类枚举内比较。
	VeinIron
	// VeinCopper 职责：铜矿脉。使用：匹配协议 Copper。边界：只在同类枚举内比较。
	VeinCopper
	// VeinSilicium 职责：硅矿脉。使用：匹配协议 Silicium。边界：只在同类枚举内比较。
	VeinSilicium
	// VeinTitanium 职责：钛矿脉。使用：匹配协议 Titanium。边界：只在同类枚举内比较。
	VeinTitanium
	// VeinStone 职责：石矿脉。使用：匹配协议 Stone。边界：只在同类枚举内比较。
	VeinStone
	// VeinCoal 职责：煤矿脉。使用：匹配协议 Coal。边界：只在同类枚举内比较。
	VeinCoal
	// VeinOil 职责：原油矿脉。使用：匹配协议 Oil。边界：只在同类枚举内比较。
	VeinOil
	// VeinFireice 职责：可燃冰矿脉。使用：匹配协议 Fireice。边界：只在同类枚举内比较。
	VeinFireice
	// VeinDiamond 职责：金伯利石矿脉。使用：匹配协议 Diamond。边界：只在同类枚举内比较。
	VeinDiamond
	// VeinFractal 职责：分形硅矿脉。使用：匹配协议 Fractal。边界：只在同类枚举内比较。
	VeinFractal
	// VeinCrysrub 职责：有机晶体矿脉。使用：匹配协议 Crysrub。边界：只在同类枚举内比较。
	VeinCrysrub
	// VeinGrat 职责：光栅石矿脉。使用：匹配协议 Grat。边界：只在同类枚举内比较。
	VeinGrat
	// VeinBamboo 职责：刺笋石矿脉。使用：匹配协议 Bamboo。边界：只在同类枚举内比较。
	VeinBamboo
	// VeinMag 职责：单极磁石矿脉。使用：匹配协议 Mag。边界：只在同类枚举内比较。
	VeinMag
)

// veinTypeNames 职责：维护矿脉名称。使用：按索引转换协议。边界：全局只读。
var veinTypeNames = [...]string{"None", "Iron", "Copper", "Silicium", "Titanium", "Stone", "Coal", "Oil", "Fireice", "Diamond", "Fractal", "Crysrub", "Grat", "Bamboo", "Mag"}

// MarshalText 职责：导出矿脉名称。使用：用于 JSON 编码。边界：非法编号返回错误。
func (v VeinType) MarshalText() ([]byte, error) {
	if int(v) >= len(veinTypeNames) {
		return nil, invalid("INVALID_ENUM", "VeinType")
	}
	return []byte(veinTypeNames[v]), nil
}

// UnmarshalText 职责：解析矿脉编号。使用：用于 JSON 解码。边界：只接受协议大小写。
func (v *VeinType) UnmarshalText(b []byte) error {
	for i, name := range veinTypeNames {
		if string(b) == name {
			*v = VeinType(i)
			return nil
		}
	}
	return invalid("INVALID_ENUM", "VeinType")
}

// PlanetType 职责：行星类型编号。使用：按协议名称序列化。边界：内部顺序同时用于数组或掩码。
type PlanetType uint8

// 行星类型 职责：标识行星类型列表。使用：供生成与筛选使用。边界：不能打乱编号。
const (
	// PlanetNone 职责：未分类行星类型。使用：匹配协议 None。边界：只在同类枚举内比较。
	PlanetNone PlanetType = iota
	// PlanetVocano 职责：熔岩行星类型。使用：匹配协议 Vocano。边界：只在同类枚举内比较。
	PlanetVocano
	// PlanetOcean 职责：海洋行星类型。使用：匹配协议 Ocean。边界：只在同类枚举内比较。
	PlanetOcean
	// PlanetDesert 职责：荒漠行星类型。使用：匹配协议 Desert。边界：只在同类枚举内比较。
	PlanetDesert
	// PlanetIce 职责：冰冻行星类型。使用：匹配协议 Ice。边界：只在同类枚举内比较。
	PlanetIce
	// PlanetGas 职责：气态行星类型。使用：匹配协议 Gas。边界：只在同类枚举内比较。
	PlanetGas
)

// planetTypeNames 职责：维护行星类型名称。使用：按索引转换协议。边界：全局只读。
var planetTypeNames = [...]string{"None", "Vocano", "Ocean", "Desert", "Ice", "Gas"}

// MarshalText 职责：导出行星类型名称。使用：用于 JSON 编码。边界：非法编号返回错误。
func (v PlanetType) MarshalText() ([]byte, error) {
	if int(v) >= len(planetTypeNames) {
		return nil, invalid("INVALID_ENUM", "PlanetType")
	}
	return []byte(planetTypeNames[v]), nil
}

// UnmarshalText 职责：解析行星类型编号。使用：用于 JSON 解码。边界：只接受协议大小写。
func (v *PlanetType) UnmarshalText(b []byte) error {
	for i, name := range planetTypeNames {
		if string(b) == name {
			*v = PlanetType(i)
			return nil
		}
	}
	return invalid("INVALID_ENUM", "PlanetType")
}

// GasItemID 职责：标识可采集气体。使用：用于气体速率查询。边界：与海洋物品分开。
type GasItemID int

// OceanItemID 职责：标识海洋及特殊表面。使用：用于海洋筛选。边界：允许负编号。
type OceanItemID int

// PlanetSingularity 职责：记录行星奇观位。使用：由生成分支直接赋值。边界：允许多位共存。
type PlanetSingularity uint8

// 物品与奇观 职责：对齐游戏编号。使用：用于资源和特征匹配。边界：互斥条件由生成器控制。
const (
	// GasFireice 职责：可燃冰。使用：供行星投影与匹配。边界：按所属类型解释。
	GasFireice = GasItemID(1011)
	// GasHydrogen 职责：氢。使用：供行星投影与匹配。边界：按所属类型解释。
	GasHydrogen = GasItemID(1120)
	// GasDeuterium 职责：重氢。使用：供行星投影与匹配。边界：按所属类型解释。
	GasDeuterium = GasItemID(1121)
	// OceanNone 职责：无海洋。使用：供行星投影与匹配。边界：按所属类型解释。
	OceanNone = OceanItemID(0)
	// OceanIce 职责：冰面。使用：供行星投影与匹配。边界：按所属类型解释。
	OceanIce = OceanItemID(-2)
	// OceanLava 职责：熔岩。使用：供行星投影与匹配。边界：按所属类型解释。
	OceanLava = OceanItemID(-1)
	// OceanWater 职责：水。使用：供行星投影与匹配。边界：按所属类型解释。
	OceanWater = OceanItemID(1000)
	// OceanSulfur 职责：硫酸。使用：供行星投影与匹配。边界：按所属类型解释。
	OceanSulfur = OceanItemID(1116)
	// TidalLocked 职责：潮汐锁定。使用：供行星投影与匹配。边界：按所属类型解释。
	TidalLocked = PlanetSingularity(1)
	// TidalLocked2 职责：二比一共振。使用：供行星投影与匹配。边界：按所属类型解释。
	TidalLocked2 = PlanetSingularity(2)
	// TidalLocked4 职责：四比一共振。使用：供行星投影与匹配。边界：按所属类型解释。
	TidalLocked4 = PlanetSingularity(4)
	// LaySide 职责：横躺自转。使用：供行星投影与匹配。边界：按所属类型解释。
	LaySide = PlanetSingularity(8)
	// ClockwiseRotate 职责：反向自转。使用：供行星投影与匹配。边界：按所属类型解释。
	ClockwiseRotate = PlanetSingularity(16)
	// MultipleSatellites 职责：多卫星。使用：供行星投影与匹配。边界：按所属类型解释。
	MultipleSatellites = PlanetSingularity(32)
)
