package planet

// 文件职责：验证集中进料的实收和派机，保证换站不会改变中转合同。
// 使用：仅在初图已通过的行星站候选上执行。边界：跨星实装份额由最终分图另行核对。

import (
	"math"

	"DysonSphereBox/helper/industryplan"
)

// receiverRelay 核对供塔槽、整组进料、坐标和每条本地往返。不能把枢纽自产或其它塔的实收挪给本组。
func receiverRelay(req *Request, input ProductionRequest, actual *industryplan.PlanetActual, t IntakeTransfer) bool {
	h := t.Hub
	matches := func(d IntakeEnd) bool {
		if d.tower < 0 || d.tower >= len(req.Objects) || d.Drones < 0 || d.Drones > 100 || req.receiverDispatch[d.tower] != d.Drones {
			return false
		}
		o := req.Objects[d.tower]
		return int(o.Building.Index) == d.tower && o.Building.ItemID == 2104 &&
			sailingEqual(math.Remainder(o.First.Longitude, 2*math.Pi)*180/math.Pi, d.Longitude) &&
			sailingEqual(o.First.Latitude*180/math.Pi, d.Latitude)
	}
	if t.Cargo != input.Options.DroneCargo || t.Cargo <= 0 || !matches(h) || h.Drones == 0 ||
		!(h.Rate >= 0) || len(t.Ends) == 0 || !(input.Options.DroneSpeed > 0) {
		return false
	}
	hub := &req.Objects[h.tower]
	p := hub.Building.Parameters
	if len(p) != 2048 {
		return false
	}
	slot := stationSlot(&hub.Building, t.ItemID)
	if slot < 0 || p[6*slot+1] != 1 || p[6*slot+2] != 2 {
		return false
	}
	need := h.Rate
	seen := map[int]bool{h.tower: true}
	for _, d := range t.Ends {
		if !matches(d) || seen[d.tower] || !(d.Rate > 0) || !(d.RoundMinutes > 0) {
			return false
		}
		seen[d.tower] = true
		trip := droneTripMinutes(ilsDroneArc(hub.First, req.Objects[d.tower].First), input.Options.DroneSpeed)
		if !sailingEqual(d.RoundMinutes, trip) {
			return false
		}
		need += d.Rate
	}
	found := false
	for _, s := range actual.InboundSinks {
		if int(s.BuildingIndex) != h.tower || s.ItemID != t.ItemID {
			continue
		}
		if found || !s.Relay || !(s.RatePerMinute > 0) || math.IsInf(s.RatePerMinute, 0) ||
			s.RatePerMinute < need && !sailingEqual(s.RatePerMinute, need) {
			return false
		}
		found = true
	}
	return found
}
