package industryworkspace

// 文件职责：按最终分图核对从远程直收改走本地无人机的塔和带口。
// 使用：实物货单已验收后，交付前。边界：本地物流允许多对多，不能把表内的参考中继当作指定航线。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint/planet"
)

type intakeDelivery struct {
	hub, end     *freightSlot
	supply, need planet.IntakeEnd
	cargo, ends  int
}

// intakeReceiptError 仅标记本地中转方案未分到所需的实收。可在本星恢复直收，仍须重建整星并复核全单。
type intakeReceiptError struct {
	site int64
	item int
}

func (e *intakeReceiptError) Error() string {
	return fmt.Sprintf("星球 %d 的物品 %d 缺少实收的远需本供中转塔", e.site, e.item)
}

// bindIntakes 对照实际发货塔、远程接收量、起运参数与末端逐槽核对。分图会改变建筑编号，必须使用坐标复位。
func (b *Bundle) bindIntakes(ctx context.Context) error {
	m := b.freight
	var rows []intakeDelivery
	seen := map[*freightSlot]bool{}
	drones := map[*freightTower]int{}
	rates := map[*freightSlot]float64{}
	for _, r := range m.rows {
		rates[r.to] += r.share * r.lane.rate
	}
	for _, p := range b.Plan.Planets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		site, _ := b.Plan.Actuals[p.PlanetID].Artifact.(*verifiedConstruction)
		if site == nil {
			continue
		}
		for _, t := range site.layout.IntakeTransfers {
			usesLocal := false
			locate := func(e planet.IntakeEnd, end bool) (*freightSlot, error) {
				v, local, err := m.locateIntake(p.PlanetID, e, end)
				if err != nil {
					return nil, err
				}
				if local {
					if e.Drones != 0 || v.ships != 0 {
						return nil, fmt.Errorf("星球 %d 第 %d 张行星收货站 #%d 必须留空机位", p.PlanetID, v.sheet, v.index)
					}
					usesLocal = true
				}
				s := v.slot(t.ItemID)
				used, known := drones[v]
				if s == nil || seen[s] || t.Cargo <= 0 || s.capacity < t.Cargo || e.Drones < 0 || e.Drones > 100 ||
					known && used != e.Drones || v.droneAuto != 0 || e.Drones > 0 && v.droneMinimum != 100 || e.Drones == 0 && v.droneMinimum != 10 {
					return nil, fmt.Errorf("星球 %d 第 %d 张塔 #%d 的物品 %d 配送槽或实配无人机不符", p.PlanetID, v.sheet, v.index, t.ItemID)
				}
				seen[s] = true
				drones[v] = e.Drones
				return s, nil
			}
			hub, err := locate(t.Hub, false)
			if err != nil {
				return err
			}
			if hub.remote != 2 || hub.local != 1 || hub.tower.ships != 0 || len(t.Ends) == 0 {
				return fmt.Errorf("星球 %d 的物品 %d 缺少可用的远需本供中转塔", p.PlanetID, t.ItemID)
			}
			if !(rates[hub] > 0 && rates[hub] >= t.Hub.Rate-1e-8) {
				return &intakeReceiptError{site: p.PlanetID, item: t.ItemID}
			}
			for _, d := range t.Ends {
				s, err := locate(d, true)
				if err != nil {
					return err
				}
				if s.remote != 0 || s.local != 2 || t.Hub.Drones+d.Drones == 0 || !(d.Rate > 0 && d.RoundMinutes > 0) || math.IsInf(d.Rate+d.RoundMinutes, 0) {
					return fmt.Errorf("星球 %d 的物品 %d 缺少有效的本地收货末端", p.PlanetID, t.ItemID)
				}
				rows = append(rows, intakeDelivery{hub, s, t.Hub, d, t.Cargo, len(t.Ends)})
			}
			if usesLocal {
				if err := m.checkLocalReceiverSupply(hub, t, rates[hub]); err != nil {
					return err
				}
			}
		}
	}
	m.transfers = rows
	return nil
}
