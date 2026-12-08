package industryworkspace

// 文件职责：描述本单缺口对应的黑雾圈养建议，供报告与星图使用。每种选择单独换算，只有原版基地资料作为选址依据。

// FogAdvice 表示一种原料的补给建议；Options 中每项独立替代该原料的一部分，不参与正式生成或产能核验。
type FogAdvice struct {
	ItemID  int                 `json:"itemId"`            // 采集有缺口的原料。
	Message string              `json:"message,omitempty"` // 缺少已核实的基地或掉落来源时给玩家的具体原因。
	Options []FogRecoveryOption `json:"options,omitempty"` // 可直接补原料或少造一种中间物的独立方案。
}

// FogRecoveryOption 把本单真实配方换算成要实收的物品速率；这是收集目标，无实测时不预估刷取产量。
type FogRecoveryOption struct {
	ItemID            int           `json:"itemId"`            // 玩家要从黑雾残骸回收的物品。
	CollectPerMinute  float64       `json:"collectPerMinute"`  // 填补本方案对应缺口需要的回收速率。
	ReplacesPerMinute float64       `json:"replacesPerMinute"` // 采用该方案时可减少的原料需求。
	MinimumLevel      int           `json:"minimumLevel"`      // 原版允许掉落该物品所需的地面基地等级。
	Sites             []FogFarmSite `json:"sites,omitempty"`   // 每颗合适星球的代表性基地，最优先的在前。
	Message           string        `json:"message,omitempty"` // 没有合适星球时说明等级、科技、主题或掉落筛选条件。
}

// FogFarmSite 定位当前存档中确实存在的地面基地；经纬度使用游戏显示角度，由星图和现场定位共用。
type FogFarmSite struct {
	PlanetID       int64   `json:"planetId"`                 // 星图上的实际星球。
	BaseID         int64   `json:"baseId"`                   // 星球内的实体基地编号。
	Level          int64   `json:"level"`                    // 存档时刻的地面基地等级。
	Longitude      float64 `json:"longitude"`                // 基地东西经，单位为度。
	Latitude       float64 `json:"latitude"`                 // 基地南北纬，单位为度。
	GapCount       int     `json:"gapCount"`                 // 该基地能为本单多少种短缺原料提供选择。
	ReducedByTheme bool    `json:"reducedByTheme,omitempty"` // 原版主题掩码使这种物品的掉落数量降低。
}
