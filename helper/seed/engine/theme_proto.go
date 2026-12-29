package engine

// 文件职责：保存二十五个行星主题原型。使用：供主题、矿脉与地形生成器只读共享。边界：数组零号矿位保留。
// 算法与数据移植自 DoubleUTH 种子算法 c050ff0（Apache-2.0），已改写为纯 Go。

// themeProto 职责：组织主题生成参数。使用：在选定主题后引用。边界：切片禁止修改。
type themeProto struct {
	ThemeView
	distribute      int // 出生、默认或星际分布
	temperature     float32
	kind            PlanetType
	spots           [15]int     // 矿群基数
	counts, opacity [15]float32 // 节点密度与储量系数
	rare            []VeinType
	settings        []float32 // 每种稀有矿四个参数
	items           []GasItemID
	speeds          []float32
	algos           []int
	modX, modY      [2]float64
}

// 主题分布 职责：标识主题可用星系。使用：筛选候选主题。边界：不影响候选顺序。
const (
	// themeDefault 职责：通用主题。使用：全星系。边界：仍需匹配温度。
	themeDefault = iota
	// themeBirth 职责：出生主题。使用：出生卫星。边界：仅可分配一次。
	themeBirth
	// themeInterstellar 职责：星际主题。使用：非出生恒星。边界：需要匹配温度。
	themeInterstellar
	// themeRare 职责：特殊主题。使用：保留原型。边界：不进入常规候选。
	themeRare
)

// themes 职责：保存原始主题顺序。使用：按编号减一索引。边界：所有工作区共享只读。
var themes = [...]themeProto{
	{ThemeView{1, "Ocean 1", 1.0, 1000}, themeBirth, 0.0, PlanetOcean,
		[15]int{0, 7, 5, 0, 0, 8, 11, 18}, [15]float32{0, 0.7, 0.6, 0.0, 0.0, 1.0, 1.0, 1.0}, [15]float32{0, 0.6, 0.5, 0.0, 0.0, 0.7, 1.0, 1.0},
		[]VeinType{VeinCrysrub}, []float32{0.0, 1.0, 0.3, 0.3}, []GasItemID{}, []float32{}, []int{1}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{2, "Gas 1", 0.0, 0}, themeDefault, 2.0, PlanetGas,
		[15]int{0}, [15]float32{0}, [15]float32{0},
		[]VeinType{}, []float32{}, []GasItemID{1120, 1121}, []float32{0.96, 0.04}, []int{0}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{3, "Gas 2", 0.0, 0}, themeDefault, 1.0, PlanetGas,
		[15]int{0}, [15]float32{0}, [15]float32{0},
		[]VeinType{}, []float32{}, []GasItemID{1120, 1121}, []float32{0.96, 0.04}, []int{0}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{4, "Gas 3", 0.0, 0}, themeDefault, -1.0, PlanetGas,
		[15]int{0}, [15]float32{0}, [15]float32{0},
		[]VeinType{}, []float32{}, []GasItemID{1011, 1120}, []float32{0.7, 0.3}, []int{0}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{5, "Gas 4", 0.0, 0}, themeDefault, -2.0, PlanetGas,
		[15]int{0}, [15]float32{0}, [15]float32{0},
		[]VeinType{}, []float32{}, []GasItemID{1011, 1120}, []float32{0.7, 0.3}, []int{0}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{6, "Desert 1", 1.5, 0}, themeDefault, 2.0, PlanetDesert,
		[15]int{0, 3, 10, 0, 6, 10, 1, 0}, [15]float32{0, 0.5, 1.0, 0.0, 1.0, 1.0, 0.3, 0.0}, [15]float32{0, 0.6, 0.6, 0.0, 1.0, 1.0, 0.3, 0.0},
		[]VeinType{VeinDiamond}, []float32{0.0, 0.18, 0.2, 0.3}, []GasItemID{}, []float32{}, []int{2}, [2]float64{1.0, 1.0}, [2]float64{0.0, 0.0}},
	{ThemeView{7, "Desert 2", 0.4, 0}, themeDefault, -1.0, PlanetDesert,
		[15]int{0, 7, 2, 7, 3, 8, 1, 0}, [15]float32{0, 1.0, 0.5, 1.0, 1.0, 0.7, 0.3, 0.0}, [15]float32{0, 0.6, 0.6, 1.0, 1.0, 0.5, 0.3, 0.0},
		[]VeinType{VeinFireice, VeinFractal}, []float32{0.3, 0.5, 0.7, 0.5, 0.0, 0.3, 0.2, 0.6}, []GasItemID{}, []float32{}, []int{2}, [2]float64{0.0, 0.0}, [2]float64{1.0, 1.0}},
	{ThemeView{8, "Ocean 2", 1.0, 1000}, themeInterstellar, 0.0, PlanetOcean,
		[15]int{0, 7, 2, 12, 0, 4, 10, 22}, [15]float32{0, 0.6, 0.3, 0.9, 0.0, 0.8, 1.0, 1.0}, [15]float32{0, 0.6, 0.6, 0.6, 0.0, 0.5, 1.0, 1.0},
		[]VeinType{VeinCrysrub, VeinBamboo}, []float32{0.0, 1.0, 0.3, 1.0, 0.0, 0.5, 0.2, 1.0}, []GasItemID{}, []float32{}, []int{1}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{9, "Lava 1", 0.7, -1}, themeDefault, 5.0, PlanetVocano,
		[15]int{0, 15, 15, 2, 9, 4, 2, 0}, [15]float32{0, 1.0, 1.0, 0.6, 1.0, 0.6, 0.3, 0.0}, [15]float32{0, 1.0, 1.0, 0.6, 1.0, 0.5, 0.3, 0.0},
		[]VeinType{VeinDiamond, VeinFractal, VeinGrat}, []float32{0.0, 0.2, 0.6, 0.7, 0.0, 0.2, 0.6, 0.7, 0.0, 0.1, 0.2, 0.8}, []GasItemID{}, []float32{}, []int{5}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{10, "Ice 1", 0.7, 1000}, themeDefault, -5.0, PlanetIce,
		[15]int{0, 5, 1, 3, 10, 2, 1, 0}, [15]float32{0, 0.6, 0.2, 0.8, 1.0, 0.8, 0.2, 0.0}, [15]float32{0, 1.0, 0.5, 1.0, 1.0, 1.0, 0.3, 0.0},
		[]VeinType{VeinFireice, VeinFractal, VeinGrat}, []float32{0.3, 1.0, 0.8, 1.0, 0.0, 0.2, 0.6, 0.4, 0.0, 0.1, 0.2, 0.4}, []GasItemID{}, []float32{}, []int{3}, [2]float64{0.0, 0.0}, [2]float64{0.34, -0.15}},
	{ThemeView{11, "Desert 3", 0.0, 0}, themeDefault, -2.0, PlanetDesert,
		[15]int{0, 3, 3, 3, 6, 12, 0, 0}, [15]float32{0, 0.5, 0.5, 0.5, 1.0, 1.2, 0.0, 0.0}, [15]float32{0, 0.6, 0.6, 0.9, 0.9, 1.5, 0.0, 0.0},
		[]VeinType{VeinFireice, VeinDiamond, VeinGrat, VeinBamboo}, []float32{0.25, 0.5, 0.6, 0.8, 0.0, 0.2, 0.6, 0.7, 0.0, 0.2, 0.3, 0.7, 0.1, 0.2, 0.2, 0.7}, []GasItemID{}, []float32{}, []int{4}, [2]float64{0.0, 0.0}, [2]float64{1.0, 1.0}},
	{ThemeView{12, "Desert 4", 0.8, 0}, themeDefault, 1.0, PlanetDesert,
		[15]int{0, 2, 7, 8, 0, 7, 3, 0}, [15]float32{0, 0.4, 1.0, 1.0, 0.0, 1.0, 0.7, 0.0}, [15]float32{0, 0.8, 1.0, 1.0, 0.0, 1.0, 0.7, 0.0},
		[]VeinType{VeinDiamond, VeinFractal, VeinGrat}, []float32{0.0, 0.25, 0.6, 0.6, 0.0, 0.25, 0.6, 0.6, 0.0, 0.1, 0.2, 0.5}, []GasItemID{}, []float32{}, []int{3}, [2]float64{0.0, 0.0}, [2]float64{1.0, 1.0}},
	{ThemeView{13, "Volcanic 1", 0.8, 1116}, themeInterstellar, 4.0, PlanetVocano,
		[15]int{0, 10, 10, 2, 7, 4, 1, 0}, [15]float32{0, 1.0, 1.0, 0.6, 1.0, 0.6, 0.3, 0.0}, [15]float32{0, 1.0, 1.0, 0.6, 1.0, 0.5, 0.3, 0.0},
		[]VeinType{}, []float32{}, []GasItemID{}, []float32{}, []int{3}, [2]float64{0.0, 0.0}, [2]float64{1.0, 1.0}},
	{ThemeView{14, "Ocean 3", 1.0, 1000}, themeInterstellar, 0.0, PlanetOcean,
		[15]int{0, 4, 6, 0, 0, 10, 8, 12}, [15]float32{0, 0.7, 0.7, 0.0, 0.0, 1.0, 1.0, 1.0}, [15]float32{0, 0.5, 0.6, 0.0, 0.0, 0.8, 1.0, 1.0},
		[]VeinType{VeinDiamond, VeinCrysrub, VeinBamboo}, []float32{0.0, 0.4, 0.3, 0.5, 0.0, 1.0, 0.3, 0.8, 0.0, 0.5, 0.2, 0.8}, []GasItemID{}, []float32{}, []int{1}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{15, "Ocean 4", 1.1, 1000}, themeInterstellar, 0.0, PlanetOcean,
		[15]int{0, 7, 4, 7, 1, 2, 7, 18}, [15]float32{0, 0.7, 0.6, 0.7, 0.4, 0.5, 1.0, 1.0}, [15]float32{0, 0.6, 0.5, 0.6, 0.5, 0.7, 1.0, 1.2},
		[]VeinType{VeinCrysrub, VeinBamboo}, []float32{0.0, 1.0, 0.3, 1.0, 0.0, 0.5, 0.2, 1.0}, []GasItemID{}, []float32{}, []int{6}, [2]float64{0.0, 0.0}, [2]float64{1.0, 1.0}},
	{ThemeView{16, "Ocean 5", 1.1, 1000}, themeInterstellar, 0.0, PlanetOcean,
		[15]int{0, 0, 0, 0, 0, 0, 2, 10}, [15]float32{0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.5, 5.0}, [15]float32{0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.8, 2.0},
		[]VeinType{VeinBamboo}, []float32{1.0, 1.0, 1.0, 0.9}, []GasItemID{}, []float32{}, []int{7}, [2]float64{0.0, 0.0}, [2]float64{1.0, 1.0}},
	{ThemeView{17, "Desert 5", 1.1, 0}, themeDefault, 1.0, PlanetDesert,
		[15]int{0, 2, 8, 9, 1, 3, 1, 0}, [15]float32{0, 1.0, 0.8, 0.8, 1.0, 0.7, 0.3, 0.0}, [15]float32{0, 0.6, 0.6, 1.0, 1.0, 0.5, 0.3, 0.0},
		[]VeinType{VeinDiamond, VeinGrat}, []float32{0.0, 0.7, 0.7, 0.5, 0.0, 0.1, 0.2, 0.7}, []GasItemID{}, []float32{}, []int{2}, [2]float64{0.0, 0.0}, [2]float64{1.0, 1.0}},
	{ThemeView{18, "Ocean 6", 1.0, 1000}, themeInterstellar, 0.0, PlanetOcean,
		[15]int{0, 5, 6, 8, 0, 4, 8, 22}, [15]float32{0, 0.6, 0.5, 0.8, 0.0, 0.8, 1.0, 1.0}, [15]float32{0, 0.6, 0.6, 0.6, 0.0, 0.5, 1.0, 1.0},
		[]VeinType{VeinCrysrub, VeinBamboo}, []float32{0.0, 1.0, 0.3, 1.0, 0.0, 0.5, 0.2, 1.0}, []GasItemID{}, []float32{}, []int{1}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{19, "Desert 6", 1.6, 0}, themeInterstellar, 1.0, PlanetDesert,
		[15]int{0, 2, 8, 2, 7, 4, 1, 0}, [15]float32{0, 1.0, 1.0, 1.0, 1.0, 1.0, 0.5, 0.0}, [15]float32{0, 0.6, 0.8, 1.0, 0.8, 0.6, 0.3, 0.0},
		[]VeinType{VeinDiamond, VeinFractal, VeinGrat}, []float32{0.0, 0.25, 0.6, 0.6, 0.0, 0.25, 0.6, 0.6, 0.0, 0.4, 0.3, 0.9}, []GasItemID{}, []float32{}, []int{8}, [2]float64{1.5, 1.5}, [2]float64{-5.0, -5.0}},
	{ThemeView{20, "Desert 7", 0.7, -2}, themeDefault, -2.0, PlanetDesert,
		[15]int{0, 5, 11, 1, 8, 3, 1, 0}, [15]float32{0, 0.8, 1.0, 0.5, 1.0, 0.7, 0.3, 0.0}, [15]float32{0, 1.0, 1.0, 1.0, 1.0, 0.5, 0.3, 0.0},
		[]VeinType{VeinFireice, VeinDiamond, VeinGrat}, []float32{0.25, 1.0, 0.6, 0.7, 0.0, 0.2, 0.6, 0.9, 0.0, 0.3, 0.4, 1.0}, []GasItemID{}, []float32{}, []int{9}, [2]float64{6.0, 6.0}, [2]float64{8.0, 8.0}},
	{ThemeView{21, "Gas 5", 0.0, 0}, themeInterstellar, 1.0, PlanetGas,
		[15]int{0}, [15]float32{0}, [15]float32{0},
		[]VeinType{}, []float32{}, []GasItemID{1120, 1121}, []float32{0.84, 0.16}, []int{0}, [2]float64{0.0, 0.0}, [2]float64{0.0, 0.0}},
	{ThemeView{22, "Desert 8", 1.1, 1000}, themeInterstellar, 0.0, PlanetOcean,
		[15]int{0, 7, 4, 7, 2, 3, 6, 14}, [15]float32{0, 0.7, 0.6, 1.0, 0.8, 0.7, 1.0, 1.0}, [15]float32{0, 0.7, 0.6, 0.8, 0.7, 1.0, 1.2, 1.0},
		[]VeinType{VeinCrysrub, VeinBamboo}, []float32{0.0, 1.0, 0.5, 1.0, 0.0, 0.6, 0.25, 1.0}, []GasItemID{}, []float32{}, []int{10}, [2]float64{1.0, 1.0}, [2]float64{1.0, 1.0}},
	{ThemeView{23, "Desert 9", 1.5, 0}, themeInterstellar, 0.08, PlanetDesert,
		[15]int{0, 13, 2, 0, 2, 0, 2, 0}, [15]float32{0, 1.0, 0.5, 0.0, 0.7, 0.0, 0.6, 0.0}, [15]float32{0, 1.2, 0.8, 0.0, 1.0, 0.0, 0.5, 0.0},
		[]VeinType{VeinCrysrub, VeinGrat}, []float32{0.0, 0.7, 0.2, 0.6, 0.0, 1.0, 1.0, 0.84}, []GasItemID{}, []float32{}, []int{11}, [2]float64{1.5, 1.5}, [2]float64{1.0, 1.0}},
	{ThemeView{24, "Desert 10", 1.3, 0}, themeDefault, -4.0, PlanetIce,
		[15]int{0, 9, 2, 2, 6, 2, 1, 0}, [15]float32{0, 0.8, 0.5, 0.8, 1.0, 0.7, 0.3, 0.0}, [15]float32{0, 0.8, 0.8, 1.2, 1.0, 1.0, 0.3, 0.0},
		[]VeinType{VeinFireice, VeinDiamond, VeinGrat}, []float32{0.3, 1.0, 0.8, 1.0, 0.0, 1.0, 0.7, 1.0, 0.0, 0.4, 0.5, 0.7}, []GasItemID{}, []float32{}, []int{12}, [2]float64{1.0, 1.0}, [2]float64{1.0, 1.0}},
	{ThemeView{25, "Desert 11", 1.0, 0}, themeInterstellar, 0.0, PlanetOcean,
		[15]int{0, 8, 3, 8, 1, 3, 9, 20}, [15]float32{0, 0.7, 0.6, 1.0, 1.0, 0.6, 1.0, 1.0}, [15]float32{0, 0.7, 0.5, 1.0, 1.0, 0.7, 1.2, 1.0},
		[]VeinType{VeinFractal, VeinCrysrub, VeinBamboo}, []float32{0.0, 0.5, 0.3, 1.0, 0.0, 1.0, 0.3, 1.0, 0.0, 0.5, 0.2, 1.0}, []GasItemID{}, []float32{}, []int{13}, [2]float64{1.0, 1.0}, [2]float64{3.0, 3.0}},
}
