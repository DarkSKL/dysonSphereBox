package planet

// 文件职责：从原版满载无人机往返时间核对可用机位，并在不同货物上选择供方发货或需方取货。

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// localFleetBlockSizes 职责：提前拆分仅切成两半也可能超载的机组。使用：可迁星首轮按同塔收发的净量估算。
// 边界：只计有本地对端的货，远程直达和手工供料不计。整块仍可回退，实摆后按真实塔距和共享机位核验。
func localFleetBlockSizes(rows []quant.Production, limits map[int]*localCargoLimit, cargo int, speed float64) map[int]int {
	if cargo <= 0 || speed <= 0 || len(limits) == 0 {
		return nil
	}
	load := func(angle float64) float64 {
		return droneTripMinutes(ilsDroneArc(Position{}, Position{Longitude: angle}), speed) / float64(cargo)
	}
	typical, far := load(math.Pi/2), load(math.Pi)
	var sizes map[int]int
	for i, p := range rows {
		if p.Capacity == nil || p.MachineCount < 2 {
			continue
		}
		net := make(map[int]float64)
		for _, port := range p.Inputs {
			net[port.ItemID] -= port.RatePerMinute
		}
		for _, port := range p.Outputs {
			net[port.ItemID] += port.RatePerMinute
		}
		var flow float64
		for _, item := range slices.Sorted(maps.Keys(net)) {
			rate := net[item]
			limit := limits[item]
			if limit == nil || limit.manual {
				continue
			}
			if rate < 0 {
				flow += min(-rate, limit.made+limit.mined)
			} else {
				flow += min(rate, limit.used+limit.fuel)
			}
		}
		// 一般航程下已有超载风险时，给分散至远端的工区预留余地。复用对半尺寸减少新模板。
		if flow*typical <= 99 {
			continue
		}
		n := p.MachineCount
		for n > 1 && flow*far*float64(n) > 99*float64(p.MachineCount) {
			n = (n + 1) / 2
		}
		if sizes == nil {
			sizes = make(map[int]int)
		}
		sizes[i] = n
	}
	return sizes
}

// crowdedModuleTower 职责：预判同一制造塔收发多种货物时的机位总量。使用：制造首轮决定是否先试两个半块。
// 边界：按四分之一周长试算，只影响候选顺序。实际派机仍由整星全部供需塔的真实航程复核。
func crowdedModuleTower(ports []build.BoundaryPort, limits map[int]*localCargoLimit, cargo int, speed float64) bool {
	if cargo <= 0 || speed <= 0 || len(limits) == 0 {
		return false
	}
	trip := droneTripMinutes(ilsDroneArc(Position{}, Position{Longitude: math.Pi / 2}), speed)
	type cargoSlot struct {
		tower, item int
		input       bool
	}
	assigned := make(map[cargoSlot]float64)
	loads := make(map[int]float64)
	for _, port := range ports {
		limit := limits[port.ItemID]
		if limit == nil || limit.manual || port.RatePerMinute <= 0 {
			continue
		}
		slot := cargoSlot{port.BuildingIndex, port.ItemID, port.Kind == "external-input"}
		peer := limit.used + limit.fuel
		if slot.input {
			peer = limit.made + limit.mined
		}
		// 一个槽可接多条传送带，同一对端的货量上限只能分配一次。
		flow := min(port.RatePerMinute, max(0, peer-assigned[slot]))
		assigned[slot] += flow
		loads[port.BuildingIndex] += flow / float64(cargo) * trip
		if math.Ceil(loads[port.BuildingIndex])+1 > 100 {
			return true
		}
	}
	return false
}

// droneTripMinutes 复用原版每段按 tick 取整的单程，再换算成一趟往返的游戏分钟。
func droneTripMinutes(arc, speed float64) float64 {
	oneWay := math.Trunc(arc/speed*60+1) + 2*math.Trunc(1.5/math.Sqrt(speed/8)*60+1)
	return 2 * oneWay / 3600
}

// localDispatchLoad 核算单塔持续配送的最大占机量。可自由搭配的对端从远到近占用各自实际货流上界，不能由一个小塔承担全部货物。
func localDispatchLoad(req *Request, endpoint localDroneEndpoint, peers []localDroneEndpoint, rate, cargo, speed float64) float64 {
	return dispatchLoadAt(req, req.Objects[endpoint.tower].First, endpoint.tower, peers, min(rate, endpoint.rate), cargo, speed, nil)
}

// droneDelivery 保存候选塔到实际对端的单程弧长及该端的货流上界。
type droneDelivery struct{ arc, rate float64 }

// dispatchLoadAt 在选址和实装复核中按同一规则估计往返占机量。未建塔的编号为负，工作区由单次选址独占。
func dispatchLoadAt(req *Request, at Position, tower int, peers []localDroneEndpoint, rate, cargo, speed float64, scratch []droneDelivery) float64 {
	routes := scratch[:0]
	for _, peer := range peers {
		if peer.tower != tower && peer.rate > 0 {
			routes = append(routes, droneDelivery{ilsDroneArc(at, req.Objects[peer.tower].First), peer.rate})
		}
	}
	slices.SortFunc(routes, func(x, y droneDelivery) int { return cmp.Compare(y.arc, x.arc) })
	left, fleet := rate, 0.0
	for _, r := range routes {
		if left <= 0 {
			break
		}
		used := min(left, r.rate)
		fleet += used / cargo * droneTripMinutes(r.arc, speed)
		left -= used
	}
	return fleet
}

// hardLocalFleetFloor 逐个强制本地进带口取最近供方，供需两边可同时派机；仍超过总机位才判定此货实际无法运输。
func hardLocalFleetFloor(group *localCargoSlots, cargo, speed float64) (float64, int) {
	var needed float64
	var stations int
	for _, s := range group.sources {
		if s.rate > 0 {
			stations++
		}
	}
	for _, d := range group.sinks {
		if d.required > 0 && !math.IsInf(d.nearest, 1) {
			stations++
			needed += d.required / cargo * droneTripMinutes(d.nearest, speed)
		}
	}
	return needed, stations * 100
}

// mixedLocalDispatch 每种物料至少选齐一侧的全部真实塔，无论游戏怎样选配对，总有可发机的一端。单塔同时收发多货仍共享 100 个机位。
func mixedLocalDispatch(slots map[int]*localCargoSlots, fleet map[int]float64) map[int]bool {
	within := func(points []localDroneEndpoint) bool {
		for _, p := range points {
			if p.rate > 0 && math.Ceil(fleet[p.tower])+1 > 100 {
				return false
			}
		}
		return true
	}
	selected := map[int]bool{}
	for _, group := range slots {
		if !group.active {
			continue
		}
		side := group.sources
		if !within(side) {
			side = group.sinks
			if !within(side) {
				return nil
			}
		}
		for _, p := range side {
			if p.rate > 0 {
				selected[p.tower] = true
			}
		}
	}
	return selected
}

// localDronePeak 按同一次实摆的整塔总占机量找出一侧最忙的塔，等载时取较小塔号。
func localDronePeak(points []localDroneEndpoint, fleet map[int]float64) (int, float64) {
	at, load := -1, 0.
	for _, p := range points {
		if value := fleet[p.tower]; p.rate > 0 && (value > load || value == load && p.tower < at) {
			at, load = p.tower, value
		}
	}
	return at, load
}

// blockedLocalCargo 返回供方送货、需方取货两边都不够机位的货种及较轻一边的峰值塔。
// 使用：混合派机失败后的修复反馈。边界：共塔按实际总负荷计算，另一边有足够机位的货种不触发迁厂。
func blockedLocalCargo(slots map[int]*localCargoSlots, fleet map[int]float64) (item, tower, required int) {
	tower = -1
	var worst float64
	for id, group := range slots {
		if !group.active {
			continue
		}
		at, load := localDronePeak(group.sources, fleet)
		if to, receiving := localDronePeak(group.sinks, fleet); receiving < load {
			at, load = to, receiving
		}
		need := int(math.Ceil(load)) + 1
		if need > 100 && (load > worst || load == worst && id < item) {
			item, tower, required, worst = id, at, need, load
		}
	}
	return item, tower, required
}
