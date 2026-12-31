package industryplan

// 文件职责：归一化跨星球规划设置并计算资源开采能力。使用：规划与施工共用有效科技。
// 边界：只处理输入和能力估算，实际矿点、货槽和运力仍需逐星核验。

import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"fmt"
	"math"
)

// MaxOrdinaryMinersPerVein 是原版矿点可登记的不同矿机数；实际覆盖、落位和出带由蓝图逐台核实。
const MaxOrdinaryMinersPerVein = 4

// defaultStorageMinutes 职责：统一余料仓储的缺省分钟数。使用：分工和交付复核。边界：只替代未填写的时长。
const defaultStorageMinutes = 60

// enabled 职责：读取可缺省的开关；使用：规划选项；边界：显式 false 始终生效。
func enabled(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

// NormalizeVesselCargo 职责：统一单船基础件数和科技倍率折算出的有效载量。
// 使用：工作区套用存档科技后和独立规划入口均对本次请求副本调用，避免验收或备货重新乘出小数。
// 边界：零值沿用旧请求的默认参数。自行运输不校验整船件数，乘积本就精确时保留原始倍率。
func (req *Request) NormalizeVesselCargo() error {
	s := &req.Logistics
	if s.CargoPerVessel == 0 {
		s.CargoPerVessel = 200
	}
	if s.CargoMultiplier == 0 {
		s.CargoMultiplier = 1
	}
	if !(s.CargoPerVessel > 0 && s.CargoMultiplier > 0 && finite(s.CargoPerVessel) && finite(s.CargoMultiplier)) {
		return fmt.Errorf("单船载货量和倍率必须为有限正数")
	}
	if !enabled(req.EnableLogistics, true) {
		return nil
	}
	raw := s.CargoPerVessel * s.CargoMultiplier
	cargo, ok := transport.WholeVesselCargo(raw)
	if !ok {
		return fmt.Errorf("折算倍率后，每艘船的载货件数必须是正整数")
	}
	if cargo != raw {
		s.CargoPerVessel, s.CargoMultiplier = cargo, 1
	}
	return nil
}

// normalize 职责：补齐可调的设计估值并拒绝非法设置；使用：Plan；边界：不修改输入引用。
func normalize(req Request) (Request, transport.VesselProfile, error) {
	// 隐藏控件可保留上次选择，但停用的仓星和接收星不能干预选址、撤站或触发供电警告。
	if !enabled(req.EnableStorage, true) {
		req.StoragePlanetID = 0
		req.AllowDistributedStorage = false
	}
	if req.Dyson.Mode != "sphere" {
		req.Dyson.Supplies = nil
	}
	if !req.EnablePower {
		req.Energy.Overrides = nil
	}
	if req.Energy.Default.Mode != "" && req.Dyson.Mode == "" {
		req.Dyson.Mode = "unconfigured"
	}
	settings := &req.Logistics
	if err := req.NormalizeVesselCargo(); err != nil {
		return req, transport.VesselProfile{}, err
	}
	defaults := map[*float64]float64{
		&settings.CruiseSpeed: 300,
		&settings.WarpSpeed:   1000000, &settings.WarpDistance: 120000,
		&settings.TurnaroundSeconds: 10, &settings.SpeedMultiplier: 1,
		&req.StorageMinutes: defaultStorageMinutes,
	}
	mining := &req.Mining
	if mining.FacilityID == 0 {
		mining.FacilityID = 2301
	}
	if mining.FacilityID != 2301 && mining.FacilityID != 2316 {
		return req, transport.VesselProfile{}, fmt.Errorf("不支持矿机原型 %d", mining.FacilityID)
	}
	covered, facility := req.Quant.Settings.CoveredVeinsSmall, 1.0
	if mining.FacilityID == 2316 {
		covered, facility = req.Quant.Settings.CoveredVeinsLarge, req.Quant.Settings.MiningEfficiencyLarge
		if covered == 0 {
			covered = 16
		}
		if facility == 0 {
			facility = 3
		}
	}
	if covered == 0 {
		covered = 8
	}
	multiplier := req.Quant.Settings.MiningSpeedMultiple
	if multiplier == 0 {
		multiplier = 1
	}
	defaults[&mining.CoveredVeins], defaults[&mining.FacilityMultiplier], defaults[&mining.SpeedMultiplier] = covered, facility, multiplier
	for value, fallback := range defaults {
		if *value == 0 {
			*value = fallback
		}
		if *value < 0 || math.IsNaN(*value) || math.IsInf(*value, 0) {
			return req, transport.VesselProfile{}, fmt.Errorf("速率、倍率和仓储时长必须为有限正数")
		}
	}
	if mining.FacilityID == 2301 && mining.FacilityMultiplier != 1 || mining.FacilityID == 2316 && (mining.FacilityMultiplier < 1 || mining.FacilityMultiplier > 3) {
		return req, transport.VesselProfile{}, fmt.Errorf("小矿机工作倍率固定为 1，大矿机工作倍率须在 1 至 3 之间")
	}
	// 原版物流塔的最小曲速启用距离为 0.5 AU，蓝图参数使用整数游戏米。
	if settings.WarpDistance < 20000 || settings.WarpDistance > math.MaxInt32 {
		return req, transport.VesselProfile{}, fmt.Errorf("曲速启用距离须在 20000 至 2147483647 游戏米之间")
	}
	settings.WarpDistance = math.Round(settings.WarpDistance)
	if settings.VesselsPerStation == 0 {
		settings.VesselsPerStation = 10
	}
	if settings.MaxStationsPerPlanet < 0 || settings.VesselsPerStation < 1 || settings.VesselsPerStation > 10 {
		return req, transport.VesselProfile{}, fmt.Errorf("物流塔上限无效或每塔船数不在 1 到 10 范围")
	}
	profile := transport.VesselProfile{
		Cargo: settings.CargoPerVessel * settings.CargoMultiplier, CruiseSpeed: settings.CruiseSpeed * settings.SpeedMultiplier,
		WarpSpeed: settings.WarpSpeed * settings.SpeedMultiplier, WarpDistance: settings.WarpDistance, TurnaroundSeconds: settings.TurnaroundSeconds,
	}
	if !enabled(settings.WarpEnabled, true) {
		profile.WarpSpeed = 0
	}
	if _, _, err := profile.VesselTrip(1); err != nil {
		return req, profile, err
	}
	if req.Profile == "" {
		req.Profile = "standard"
	}
	if req.Profile != "standard" && req.Profile != "low" {
		return req, profile, fmt.Errorf("未知计算档位 %q", req.Profile)
	}
	if req.Preference == "" {
		req.Preference = "construction"
	}
	switch req.Preference {
	case "construction", "logistics", "energy", "game-load":
	default:
		return req, profile, fmt.Errorf("未知规划偏好 %q", req.Preference)
	}
	req.Quant.Settings.NaturalProductionLine = nil
	return req, profile, nil
}

// resourceCapacity 职责：从明确的采集依据推出速率和设施；使用：候选矿源；边界：液体与巨星无本地验证速率时返回零。
func resourceCapacity(req Request, res Resource, demand float64) (capacity, unit float64, facility int) {
	facility = req.Mining.FacilityID
	switch res.Kind {
	case "orbital":
		// 原版粘贴工具在巨星关闭。气体速率可展示，无法分配给一份可施工蓝图。
		return 0, 0, 0
	case "oil", "liquid", "solid":
		if !enabled(req.EnableMining, true) {
			return 0, 0, 0
		}
		if res.Kind == "oil" {
			facility = 2307
		}
		if res.Kind == "liquid" {
			facility = 2306
		}
	default:
		return 0, 0, 0
	}
	if res.RemainingItems != nil && *res.RemainingItems <= 0 {
		return 0, 0, facility
	}
	if res.CapacityPerMinute > 0 && res.UnitRatePerMinute > 0 {
		return res.CapacityPerMinute, res.UnitRatePerMinute, facility
	}
	if res.Kind == "liquid" && res.UnitRatePerMinute > 0 {
		// 已确认液面尚无岸线几何；本轮只预留所需泵数，最终回执须逐台证明进液和出带。
		return demand, res.UnitRatePerMinute * req.Mining.SpeedMultiplier, facility
	}
	if res.Kind == "solid" && res.Count > 0 {
		pointRate := SolidMiningRate(facility, req.Mining.SpeedMultiplier, req.Mining.FacilityMultiplier)
		capacity = res.Count * pointRate
		if facility == 2301 && (res.Source == "saved" || res.Source == "generated") && (req.probeSharedMining || req.sharedMiningItems[res.ItemID]) {
			capacity *= MaxOrdinaryMinersPerVein
		}
		return capacity, math.Min(res.Count, req.Mining.CoveredVeins) * pointRate, facility
	}
	if res.Kind == "oil" && res.Count > 0 {
		total := oilBeltCapacity(req, res)
		return total, total / res.Count, facility
	}
	if res.BaseRatePerMinute > 0 && res.UnitRatePerMinute > 0 {
		return res.BaseRatePerMinute, res.UnitRatePerMinute, facility
	}
	return 0, 0, facility
}

// oilBeltCapacity 计算每口可用井各自通过一条指定等级带的速率。布局仍要验证每座萃取站的实物接驳。
func oilBeltCapacity(req Request, res Resource) float64 {
	total := res.BaseRatePerMinute * req.Mining.SpeedMultiplier
	if !finite(total) || total < 0 {
		total = 0
	}
	belt, err := transport.BeltCapacityPerMinute(req.ConstructionBeltLevel)
	if err != nil {
		return total // 老合同未提供建造带速时保持原汇总口径。
	}
	if res.Count == float64(len(res.OilWellRatesPerMinute)) {
		sum, complete := 0., true
		for _, rate := range res.OilWellRatesPerMinute {
			if !finite(rate) || rate < 0 {
				complete = false
				break
			}
			sum += min(rate*req.Mining.SpeedMultiplier, belt)
		}
		if complete {
			return sum
		}
	}
	// 没有逐井记录时只收紧可证明的上界，不假设各井流量或平均油量相同。
	return min(total, res.Count*belt)
}

// SolidMiningRate 根据固矿机的原版采矿周期、科技速度和工作档位，计算每个覆盖矿点的件/分。
func SolidMiningRate(facilityID int, speed, setting float64) float64 {
	if facilityID == 2316 {
		return 60 * speed * setting
	}
	return 30 * speed
}

// MaxLargeMinerOutlets 是最大化模式给大型矿机搜索的出带口数。实际接通几口仍由实物核验。
const MaxLargeMinerOutlets = 3

// miningUnitWithOutlets 不把单机矿点开采额定值当成已接出速率；足量机位至少受当前带速和可用出口数限制。
func miningUnitWithOutlets(req Request, beltLevel, facility int, unit float64) float64 {
	if beltLevel <= 0 {
		return unit
	}
	switch facility {
	case 2301, 2306, 2307, 2316:
	default:
		return unit
	}
	belt, err := transport.BeltCapacityPerMinute(beltLevel)
	if err != nil {
		return unit
	}
	if facility == 2316 && req.Mining.MaximizeOutput {
		belt *= MaxLargeMinerOutlets
	}
	return min(unit, belt)
}

// significant 职责：过滤量化容差内的数值误差；使用：净流与校验；边界：只接受正余量。
func significant(amount float64) bool {
	return amount > quant.FlowTolerance(0, 0)
}
