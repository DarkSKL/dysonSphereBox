package planet

// 文件职责：从蓝图记录读取原版物流塔的充电设定，供施工清单与供电核验共用。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
)

// reserveMineCharging 在已核实的矿机接驳塔上，为尚未受带速约束的矿机额定量额外留出充电能力。
// 使用：实物派机确定后。边界：不提高交付量或无人机配额，不假定首船已发出，不把不同货种的速率合并。
func reserveMineCharging(req *Request, plan industryplan.PlanetPlan, slots map[int]*localCargoSlots) {
	if len(req.mineCoverage) == 0 {
		return
	}
	type kind struct{ item, facility int }
	rates := make(map[kind]float64)
	for _, m := range plan.Mines {
		if m.FacilityID != 2316 && m.FacilityID != 2301 {
			continue
		}
		speed, setting := m.SpeedMultiplier, m.FacilityMultiplier
		if speed == 0 {
			speed = 1
		}
		if setting == 0 {
			setting = 1
		}
		key := kind{m.ItemID, m.FacilityID}
		rates[key] = max(rates[key], industryplan.SolidMiningRate(m.FacilityID, speed, setting))
	}
	// 每份覆盖回执只计一台矿机，多条接驳带共同使用它的额定值。
	over := map[fleetFeed]float64{}
	for _, m := range req.mineCoverage {
		rate := rates[kind{m.ItemID, m.FacilityID}] * float64(len(m.VeinIDs))
		if rate > m.RatePerMinute && m.RatePerMinute > 0 {
			over[fleetFeed{int32(m.BuildingIndex + 1), m.ItemID}] += rate - m.RatePerMinute
		}
	}
	if len(over) == 0 {
		return
	}
	for it, g := range slots {
		if !g.active || g.unknown {
			continue
		}
		for i := range g.sources {
			p := &g.sources[i]
			if extra := over[fleetFeed{int32(p.tower), it}]; extra > 0 && p.rate > 0 {
				p.chargeRate = max(p.chargeRate, p.rate) + extra
			}
		}
	}
}

// reserveSharedFactoryCharging 为双向接带或兼作外运中继的制造塔留电。
// 同塔进出时单条带口不代表全槽派机量。仅放宽实接制造货物的充电上界，专用矿路、燃料与船用补给仍按各自证据计量。
func reserveSharedFactoryCharging(req *Request, slots map[int]*localCargoSlots, fleet []industryplan.FleetStation) {
	if len(fleet) == 0 {
		return
	}
	type roles struct{ shipping, input, output, relay bool }
	towers := make(map[int]roles, len(fleet))
	for _, station := range fleet {
		if station.Vessels <= 0 {
			continue
		}
		index := int(station.BuildingIndex)
		t := roles{shipping: true}
		// 本需远供的货由无人机送入，可能完全没有原料出带。只认本站实派的货种与本地需槽。
		for _, cargo := range station.Cargo {
			g := slots[cargo.ItemID]
			if g == nil || !g.active || cargo.VesselLoad <= 0 {
				continue
			}
			for _, sink := range g.sinks {
				if sink.tower == index && sink.rate > 0 {
					t.relay = true
					break
				}
			}
			if t.relay {
				break
			}
		}
		towers[index] = t
	}
	for _, port := range req.localPorts {
		t := towers[port.BuildingIndex]
		if !t.shipping || port.RatePerMinute <= 0 {
			continue
		}
		t.input = t.input || port.Kind == "external-input"
		t.output = t.output || port.Kind == "target-output" || port.Kind == "leftover"
		towers[port.BuildingIndex] = t
	}
	for _, port := range req.localPorts {
		t := towers[port.BuildingIndex]
		g := slots[port.ItemID]
		if !(t.relay || t.input && t.output) || g == nil || !g.active || port.RatePerMinute <= 0 {
			continue
		}
		side := g.sources
		if port.Kind == "external-input" {
			side = g.sinks
		} else if port.Kind != "target-output" && port.Kind != "leftover" {
			continue
		}
		for i := range side {
			if side[i].tower == port.BuildingIndex {
				side[i].chargeRate = max(side[i].chargeRate, g.rate)
			}
		}
	}
}

// droneStationCharging 按实装台数、航程和单槽上界留电。矿机和制造端口另保留额定流量所需的充电能力。
func droneStationCharging(slots map[int]*localCargoSlots, drones map[int]int, cargo, speed, totalMW float64) map[int]float64 {
	type bounds struct {
		perDrone, cargoMW float64
		fullRated         bool
	}
	stations := map[int]bounds{}
	landingSeconds := math.Trunc(1.5/math.Sqrt(speed/8)*60+1) / 60
	// 省去巡航最后一 tick 的取整可得到往返用时下界；该比值对航程单调，两端中较大者覆盖全部配对。
	perDrone := func(arc float64) float64 { return (.8 + .04*arc) / (2 * (arc/speed + 2*landingSeconds)) }
	for _, g := range slots {
		if !g.active {
			continue
		}
		for _, side := range [][]localDroneEndpoint{g.sources, g.sinks} {
			for _, p := range side {
				if drones[p.tower] == 0 {
					continue
				}
				b := stations[p.tower]
				b.perDrone = max(b.perDrone, perDrone(0), perDrone(p.chargeArc))
				// 已知正的实接槽速率与 localCargoBudget 同源。单槽即使派完本槽所有货，
				// 也不能超过全星该货周转量。缺失带口证据时仍按全星速率预留。
				rate := g.rate
				if p.rate > 0 && !g.unknown {
					rate = min(rate, p.rate)
				}
				// 对高于合同的额定量独立留电，不能再用全星按净流计的持续功率截断。
				if p.chargeRate > rate {
					rate = p.chargeRate
					b.fullRated = true
				}
				b.cargoMW += rate * (.8 + .04*p.chargeArc) / cargo / 60
				stations[p.tower] = b
			}
		}
	}
	result := map[int]float64{}
	for i, b := range stations {
		result[i] = min(float64(drones[i])*b.perDrone, b.cargoMW)
		if !b.fullRated {
			result[i] = min(result[i], totalMW)
		}
	}
	return result
}

// configureFleetCharging 用各塔分得的真实船时和本地配送上界核验充电；全星制造、待机及运输的持续功率已在供电合同中分别计过。
func configureFleetCharging(req *Request, plan industryplan.PlanetPlan, actual *industryplan.PlanetActual) error {
	ships := map[int]industryplan.StationCharge{}
	for _, station := range actual.Fleet {
		var load industryplan.StationCharge
		complete := true
		for _, cargo := range station.Cargo {
			if cargo.MaxVesselMW <= 0 && plan.OutboundVesselMW > 0 {
				// 旧单星合同没有各货种航时，原定整星远航总耗电是本站可取的上界。
				load.ShipMW = plan.OutboundVesselMW
				complete = false
				break
			}
			load.ShipMW += cargo.VesselLoad * cargo.MaxVesselMW
			load.FlowMW += cargo.DispatchPowerMW()
			load.TripMJ = max(load.TripMJ, cargo.MaxTripEnergyMJ)
			load.TripsPerSecond += cargo.VesselLoad * cargo.TripsPerShipSecond
			complete = complete && cargo.TripsPerShipSecond > 0 && cargo.MaxTripEnergyMJ > 0
		}
		if !complete {
			load.TripsPerSecond = 0
			load.FlowMW = 0
		}
		index := int(station.BuildingIndex)
		if index < 0 || index >= len(req.Objects) || req.Objects[index].Building.ItemID != 2104 {
			return &Error{PlanetID: req.PlanetID, Code: "PLANET_STATION_CHARGE", Message: fmt.Sprintf("第 %d 座派船塔无法核对充电参数", index)}
		}
		ships[index] = load
	}
	var rows []stationSetting
	for i := range req.Objects {
		load := ships[i]
		load.DroneMW = req.droneChargingMW[i]
		o := &req.Objects[i]
		if load.ShipMW+load.DroneMW == 0 && (actual.Power == nil || o.Building.ItemID != 2104) {
			continue
		}
		load.Longitude, load.Latitude = math.Remainder(o.First.Longitude, 2*math.Pi)*180/math.Pi, o.First.Latitude*180/math.Pi
		// 电网来源只影响全星预充安排。即使由玩家供电，单塔也要能存下并持续补回船机扣电。
		minimum, err := load.MinimumJoules()
		if err != nil {
			return &Error{PlanetID: req.PlanetID, Code: "PLANET_STATION_CHARGE", Message: fmt.Sprintf("物流塔 #%d：%s", i, err)}
		}
		notice, err := applyDispatchCharge(&o.Building, load, minimum)
		if err != nil {
			return &Error{PlanetID: req.PlanetID, Code: "PLANET_STATION_CHARGE", Message: err.Error()}
		}
		if actual.Power != nil {
			rows = append(rows, stationSetting{object: i, load: load, minimum: minimum})
			continue
		}
		if notice != "" {
			actual.Warnings = append(actual.Warnings, notice)
		}
	}
	return balanceStationCharging(req, actual, rows)
}

// checkDirectStartupPower 仅对整组出带直供且有实接矿路的报价反馈预充缺口。
// 中继可以按长短航程重签，共塔可能重新分货。此时不提前定电源数量，仍须实装后逐塔验收。
func checkDirectStartupPower(req *Request, actual *industryplan.PlanetActual, minimumMW float64) error {
	power := actual.Power
	if power == nil || power.ExternalGridMW != 0 || !(minimumMW > power.PowerMW+1e-6) || len(actual.Fleet) == 0 {
		return nil
	}
	feeds := make(map[fleetFeed]float64, len(req.mineCoverage))
	for _, m := range req.mineCoverage {
		feeds[fleetFeed{int32(m.BuildingIndex + 1), m.ItemID}] = m.RatePerMinute
	}
	for _, s := range actual.Fleet {
		if len(s.Cargo) != 1 || s.BuildingIndex < 0 || int(s.BuildingIndex) >= len(req.Objects) {
			return nil
		}
		b := &req.Objects[s.BuildingIndex].Building
		item := s.Cargo[0].ItemID
		key := fleetFeed{b.Index, item}
		if !(feeds[key] > 0 && req.exportFeeds[key] > 0) || isLocalRelay(b, item) {
			return nil
		}
	}
	return &industryplan.PowerLoadError{RequiredMW: minimumMW, Err: &Error{
		PlanetID: req.PlanetID, Code: "PLANET_POWER",
		Message: fmt.Sprintf("实接直供塔同时预充仅派船就需 %.3f MW，超过现有电源 %.3f MW，需重新核算供电与燃料", minimumMW, power.PowerMW),
	}}
}

// ConfigureDispatchCharging 对原版星际塔选择能覆盖满载发运预算的最低合法档位，保留足额原值与其他参数。经纬度为游戏角度。
func ConfigureDispatchCharging(b *blueprint.Building, longitude, latitude, shipMW, droneMW float64) (string, error) {
	load := industryplan.StationCharge{Longitude: longitude, Latitude: latitude, ShipMW: shipMW, DroneMW: droneMW}
	minimum, err := load.MinimumJoules()
	if err != nil {
		return "", err
	}
	return applyDispatchCharge(b, load, minimum)
}

// applyDispatchCharge 职责：保留足额原值或向上取整至滑块档。使用：单星与跨星派运。边界：不修改货槽、船数和电网合同。
func applyDispatchCharge(b *blueprint.Building, load industryplan.StationCharge, minimum int32) (string, error) {
	if b.ItemID != 2104 || len(b.Parameters) != 2048 {
		return "", fmt.Errorf("承担发运的 %d 号塔缺少可核对的星际物流塔充电参数", b.Index)
	}
	energy, err := stationChargingEnergy(*b)
	if err != nil {
		return "", err
	}
	if energy > 5000000 {
		return "", fmt.Errorf("%d 号塔的充电参数超出原版 300 MW 上限", b.Index)
	}
	if energy >= int64(minimum) {
		return "", nil
	}
	steps := max(10, (minimum+49999)/50000)
	b.Parameters[320] = steps * 50000
	return fmt.Sprintf("%d 号塔（经度 %.2f°、纬度 %.2f°）的充电上限已设为 %d MW，覆盖远航 %.3f MW、本地配送 %.3f MW 及待机 0.060 MW。", b.Index, load.Longitude, load.Latitude, 3*steps, load.ShipMW, load.DroneMW), nil
}

// StationChargingMW 累计所有行星/星际物流站同时按设定充电的上限；轨道采集器与大型矿机不使用该充电参数。
func StationChargingMW(records []blueprint.Building) (float64, error) {
	mw, _, err := StationChargingProfile(records)
	return mw, err
}

// StationChargingProfile 职责：核对全部物流塔的充电峰值，并保留行星站每帧焦耳数。
// 使用：冻结分图时给预充时间估算提供实物参数。边界：星际塔的单塔值另按经纬度核对。
func StationChargingProfile(records []blueprint.Building) (float64, []int64, error) {
	var joulesPerTick int64
	var planetary []int64
	for _, b := range records {
		if b.ItemID != 2103 && b.ItemID != 2104 {
			continue
		}
		energy, err := stationChargingEnergy(b)
		if err != nil {
			return 0, nil, err
		}
		joulesPerTick += energy
		if b.ItemID == 2103 {
			planetary = append(planetary, energy)
		}
	}
	return float64(joulesPerTick) * .00006, planetary, nil
}

// stationChargingEnergy 与原版 ApplyPrebuildParametersToEntity 一致，仅由正的参数 320 覆盖原型的每 tick 焦耳数。
func stationChargingEnergy(b blueprint.Building) (int64, error) {
	if len(b.Parameters) > 320 && b.Parameters[320] > 0 {
		return int64(b.Parameters[320]), nil
	}
	catalog, err := facts.Load()
	if err != nil {
		return 0, err
	}
	item, ok := catalog.Lookup(int(b.ItemID))
	if !ok || item.Power == nil {
		return 0, fmt.Errorf("无法确定物流塔 %d 的默认充电功率", b.ItemID)
	}
	return item.Power.Work, nil
}
