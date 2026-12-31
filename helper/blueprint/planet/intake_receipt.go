package planet

// 文件职责：按实物带口记录远程转本地的首批配送。
// 使用：合并收货塔后、最终分图前。边界：只说明派机能力和航时，不给共享机队指定固定站对。

import (
	"maps"
	"math"
	"slices"
)

// IntakeEnd 记录启动前需核对的实物塔坐标、带路取料和本塔共用的装机数。
// 使用：按最终分图重新定位。边界：Drones 供整塔共用，不可按物品相加。
type IntakeEnd struct {
	Longitude, Latitude float64
	Rate, RoundMinutes  float64
	Drones              int
	tower               int
}

// IntakeTransfer 只含本次由远程直收改为本地收货的末端。Hub 在一张图内可能还为其它物品派机。
type IntakeTransfer struct {
	ItemID, Cargo int
	Hub           IntakeEnd
	Ends          []IntakeEnd
}

// intakeReceipt 保留实物坐标和出带量，避免把整星内部索引当成分图建筑号。
// 本地调度可由任一端发起，按整次往返核对机位，不把最短航时说成到货保证。
func intakeReceipt(req *Request, input ProductionRequest, g *smallInboundGroup, p smallInboundPlan) IntakeTransfer {
	end := func(i int) IntakeEnd {
		pos := req.Objects[i].First
		return IntakeEnd{tower: i, Longitude: math.Remainder(pos.Longitude, 2*math.Pi) * 180 / math.Pi, Latitude: pos.Latitude * 180 / math.Pi, Rate: g.demand[i]}
	}
	t := IntakeTransfer{ItemID: g.cargo.ItemID, Cargo: input.Options.DroneCargo, Hub: end(p.tower)}
	for _, i := range slices.Sorted(maps.Keys(g.small)) {
		if i == p.tower {
			continue
		}
		d := end(i)
		d.RoundMinutes = droneTripMinutes(ilsDroneArc(req.Objects[p.tower].First, req.Objects[i].First), input.Options.DroneSpeed)
		t.Ends = append(t.Ends, d)
	}
	return t
}
