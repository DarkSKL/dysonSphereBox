package industryworkspace

// 文件职责：从获选的施工合同生成点火、预充、清仓和取货步骤。使用：导出施工说明。
// 边界：首轮库存与持续外供分列，航时按静态轨道估算，不把整船预存当成已到站的库存。

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

// seedRequirement 保存一行需要回流的物品和每台首次启动要投入的整件数。
type seedRequirement struct {
	item, count int
	spray       bool
}

// recipeSeeds 用毛流识别循环，在原配方中查找首轮投料。喷涂剂不在配方原料内，单独指引。
func recipeSeeds(p quant.Production, data *quant.Dataset) []seedRequirement {
	if p.Capacity == nil || p.MachineCount < 1 || data == nil {
		return nil
	}
	index, ok := data.RecipeByID[p.RecipeID]
	if !ok {
		return nil
	}
	recipe := data.Recipes[index]
	var seeds []seedRequirement
	for _, in := range p.Capacity.GrossInputs {
		if in.RatePerMinute <= 0 || !slices.ContainsFunc(p.Capacity.GrossOutputs, func(v quant.ItemRate) bool { return v.ItemID == in.ItemID && v.RatePerMinute > 0 }) {
			continue
		}
		if slices.ContainsFunc(p.Inputs, func(v quant.ItemRate) bool { return v.ItemID == in.ItemID && v.RatePerMinute > 0 }) {
			continue
		}
		need := seedRequirement{item: in.ItemID}
		for i, id := range recipe.Items {
			if id == in.ItemID {
				need.count += int(math.Ceil(recipe.ItemCounts[i]))
			}
		}
		if need.count == 0 {
			if p.IncreasePoints <= 0 && p.IncreaseLv <= 0 {
				continue
			}
			need.spray = true
			// 首轮按每台、每路原料独立分装。用这张工单的实际毛耗还原每件耗剂，避免另存一份喷涂倍率表。
			total := 0.
			for _, n := range recipe.ItemCounts {
				total += n
			}
			units := total * p.Capacity.CyclesPerMinute * float64(p.MachineCount)
			for _, n := range recipe.ItemCounts {
				if n > 0 {
					amount := 1
					if units > 0 {
						amount = max(1, int(math.Ceil(in.RatePerMinute*n/units)))
					}
					need.count += amount
				}
			}
		}
		seeds = append(seeds, need)
	}
	return seeds
}

// writeInitialStock 职责：将首轮等待折成各台设备的整件备料。使用：发电燃料和两种射线接收模式。
// 边界：只列临时备货，接收器首次装入透镜后还需确认有效接收功率。
func writeInitialStock(out *strings.Builder, device, material string, count int, rate, minutes float64, lens bool, first ...float64) {
	if count <= 0 || rate <= 0 {
		return
	}
	if minutes < 0 {
		fmt.Fprintf(out, "  %s %d 台，%s持续补给合计 %s 件/分钟。", device, count, material, industryplan.DemandText(rate))
		if len(first) > 0 && first[0] > 0 {
			fmt.Fprintf(out, "部分来源首船约 %.2f 分钟到达。", math.Ceil(first[0]*100)/100)
		}
		out.WriteString("无法核实全部来源能否满船首发，先检查配船、供料和接货空位，实际到货稳定前不要带负荷。\n")
		return
	}
	per := max(1, int(math.Ceil(rate*minutes/float64(count))))
	action := "点火"
	if lens {
		action = "预装透镜"
	}
	fmt.Fprintf(out, "  %s %d 台，%s时每台先备 %d 件%s，共 %d 件。持续补给合计 %s 件/分钟。", device, count, action, per, material, count*per, industryplan.DemandText(rate))
	if minutes > 0 {
		if len(first) > 0 && first[0] > 0 && first[0] < minutes {
			fmt.Fprintf(out, "首船约 %.2f 分钟到达，仅对应部分供料。", math.Ceil(first[0]*100)/100)
		}
		fmt.Fprintf(out, "按最慢首轮到货约 %.2f 分钟预留，超出设备容量的放在进料端。", math.Ceil(minutes*100)/100)
	} else {
		out.WriteString("本地或手动供料，先接通补给并确认料带不断流。")
	}
	if lens {
		out.WriteString("确认各台透镜生效、接收功率稳定后再带负荷。")
	}
	out.WriteByte('\n')
}

// writeCommissioning 使用实际分星的工序、外供和库存，避免候选替换或模板重用时遗失启动条件。
func (b *Bundle) writeCommissioning(out *strings.Builder, item func(int) string) {
	if len(b.Report.Planets) == 0 {
		return
	}
	data, _ := quant.LoadVanillaDataset("Vanilla")
	cargo := b.Plan.Logistics.CargoPerVessel * b.Plan.Logistics.CargoMultiplier
	if cargo <= 0 && b.Report.Technology != nil {
		cargo = float64(b.Report.Technology.ShipCargo)
	}
	shipments := b.startupShipments(cargo)
	wait := shipments.all
	buffers := b.freightBuffers()
	// 远需槽的到货凭证只到中转塔。未验证各末端取货次序时，不能把集中的到货当作分散的点火库存。
	relay := map[freightKey]bool{}
	if b.freight != nil {
		for _, d := range b.freight.transfers {
			k := freightKey{d.hub.tower.id, d.hub.item}
			relay[k] = true
		}
	}
	relayNotice := func(k freightKey) {
		if relay[k] {
			fmt.Fprintf(out, "  %s含本地中转。以下到货时间只到远需塔。分批数量仅覆盖星际来料，按末端各自用量分送至各台设备，不能全堆在中转塔。备好首轮无人机货量，另留满载等待、排队、充电和飞行期间的用量。未确认每个末端连续出带时，保留备用电或手动补料，不按分批数量直接带负荷。\n", item(k.item))
		}
	}
	// 实装外接负荷已含生产、采集和派运耗电。空塔同时充电的上限只用于安排预充批次。
	grid, peak := make(map[int64]float64), make(map[int64]float64)
	for _, e := range b.Report.External {
		switch e.Kind {
		case "grid-power":
			grid[e.PlanetID] += e.PowerMW
		case "charging-peak":
			peak[e.PlanetID] += e.PowerMW
		}
	}
	plans := make(map[int64][]quant.Production)
	for _, p := range b.Plan.Planets {
		plans[p.PlanetID] = p.Plan.Productions
	}
	out.WriteString("\n开工与持续运行\n先接通供料端及电源，预充后先装本地无人机，按启运备货步骤给发货塔装船，确认燃料和原料持续到站后逐组启动生产。先接通所有产物出口，最后开启联产设备。\n")
	out.WriteString("点火和预充是一次性备货，持续补给已计入原方案，不要重复增加外供。自产燃料也须提前手动点火或用临时电源带动供料。\n")
	if len(b.startup) > 0 {
		out.WriteString("预充时间按空塔起步、电网全程满足、停产停采且不派船机估算，不含人工切换或等料时间。先从原有供料中留出预充用量，到货前的点火备料另留，勿提前耗用。\n")
		out.WriteString("预充燃料建议按本组机组独立承担可供部分估算，未扣除其他电源。若机组出力不均、接入其他负荷或充电延迟，按实际耗量及时补料。满功率上界只供对照，不与建议量相加。\n")
	}
	if len(buffers) > 0 {
		out.WriteString("按空仓分批启动时，先让上游为每对收发槽按表中份额持续备货，满船即发。每个收货槽按各来源分别预留一整船和去程耗量，再向上取整。启动库存可从原有供料提前积攒。\n")
		out.WriteString("分批估算要求各路实际按表供货，同槽同货可互用，出带与本地配送能跟上。原版不会强制执行份额。若有排队、抢船或先后启动的时差，先等各槽到货稳定再逐组带负荷，勿直接满负荷点火。\n")
	}
	if len(wait) > 0 {
		out.WriteString("按首轮到齐备料时，从上游按表满速备货起算。首船到达只代表一路可供，点火备料按全部来源和收货槽首轮到齐估算。")
		out.WriteString("同一发货槽按各目的星的配额分别攒货，向每个收货槽轮发一整船。先发备齐的批次，共塔无空船时等返航。")
		out.WriteString("估算以供电、机队、曲速补给和接收空位就绪为前提。多余备货放在进料端，首轮优先，后续批次有空位再发。实际调度、排队和停机可能延长等待。")
		if shipments.reference {
			out.WriteString("部分航线缺少逐塔配船或航时凭证，按现有合同估算，仅供参考，分塔齐货可能更慢。")
		}
		out.WriteString("等每座供料塔实际到货、机组进料稳定后再开相应负荷，期间保持备用电源或手工补料。\n")
	}
	out.WriteString("预充时先停生产、采集和派运，按当时可用发电量扣除已接负荷。若余量不足就分批接入。单塔也超出余量时，仅对可用滑块恢复的塔先调低充电功率，充满后恢复原值。其余塔先腾出电网余量。电网稳定再投产。充电上限与稳态用电不能直接相加。\n")
	if slices.ContainsFunc(b.Report.Planets, func(p PlanetSheet) bool { return b.startup[p.ID].precise > 0 }) {
		out.WriteString("部分星际塔按蓝图精确设定，滑块不能复现。不要拖动充电滑块，否则功率会变为 30 至 300 MW 的手调档。误改后可从同图同位置的原始塔复制设置，或清空后按原图重建该塔，复核货槽、配船和航线。\n")
	}
	out.WriteString("清仓时间按空仓匀速估算。实际可用空间要扣除现货、本地订单、在途货物，并为下一整船预留卸货空间。从首批到货起持续清运，不能等到估算时限才取货。\n")
	for _, p := range b.Report.Planets {
		fmt.Fprintf(out, "\n%s（%d）\n", p.Name, p.ID)
		if power := p.Power; power != nil {
			fmt.Fprintf(out, "  稳态供电余量 %s MW，物流塔同时充电上限 %s MW。\n", exactFreightRate(power.PowerMW+power.ExternalGridMW-power.RequiredMW), exactFreightRate(peak[p.ID]))
			if peak[p.ID] > power.PowerMW+power.ExternalGridMW {
				out.WriteString("  所有物流塔同时充电会超出供电能力。分批接入，上一批充满且电网恢复后再接下一批。\n")
			}
			precharge := b.startup[p.ID].write(out, power.PowerMW+power.ExternalGridMW, peak[p.ID])
			sources := power.Sources
			if len(sources) == 0 && power.Count > 0 {
				sources = []industryplan.PowerSource{{FacilityID: power.FacilityID, Count: power.Count, FuelItemID: power.FuelItemID, FuelRatePerMinute: power.FuelRatePerMinute, PowerMW: power.PowerMW}}
			}
			for _, s := range sources {
				if s.Mode == "discharge" && s.Count > 0 {
					stock := b.accumulatorStock(s.PeerPlanetID, p.ID, s.Count, cargo)
					fmt.Fprintf(out, "  从 %d 星启动充电。", s.PeerPlanetID)
					if stock > 2*s.Count {
						fmt.Fprintf(out, "建议为本回路预备 %d 个空蓄电器，另按现场延迟留周转余量。空满双向每对收发槽各留一船首发，在途另按每对向上取整，至少保留原航线预订量。", stock)
					}
					if stock <= 2*s.Count || wait[freightKey{p.ID, 2207}] <= 0 || wait[freightKey{s.PeerPlanetID, 2206}] <= 0 {
						out.WriteString("无法核实空满双向首发。缺少航时的在途量按原预订分摊，每对至少一船。先核对装载量、供料和回程，确认回路贯通后再带负荷。\n")
					} else {
						out.WriteString("分批送入充电端，等各供料塔收到满电批次再打开用电端，保持空电池回程。\n")
					}
				}
				if s.FuelItemID == 0 || s.FuelRatePerMinute <= 0 || s.Count <= 0 {
					continue
				}
				k := freightKey{p.ID, s.FuelItemID}
				precharge.writeFuel(out, s, item(s.FuelItemID))
				relayNotice(k)
				if len(sources) == 1 && s.Mode != "discharge" && (p.Photons == nil || p.Photons.LensRatePerMinute == 0) {
					writeBufferedStart(out, buffers[k], item(s.FuelItemID), s.Count, s.FuelRatePerMinute, wait[k])
				}
				writeInitialStock(out, item(s.FacilityID), item(s.FuelItemID), s.Count, s.FuelRatePerMinute, wait[k], s.FacilityID == 2208, shipments.first[k])
			}
		} else if mw, ok := grid[p.ID]; ok {
			fmt.Fprintf(out, "  先接通可用电网，外接电网持续需求 %s MW（其中生产设施约 %s MW），物流塔同时充电上限 %s MW。\n", exactFreightRate(mw), exactFreightRate(p.PowerMW), exactFreightRate(peak[p.ID]))
		} else {
			fmt.Fprintf(out, "  先接通可用电网。缺少本星持续用电回执，生产设施用电估算 %s MW，另需核对采集、运输和辅助设备负荷。物流塔同时充电上限 %s MW。\n", exactFreightRate(p.PowerMW), exactFreightRate(peak[p.ID]))
		}
		if receivers := p.Photons; receivers != nil && receivers.LensRatePerMinute > 0 {
			// 光子模式与射线发电分别占用接收器。PhotonPlan 仅记录原版透镜耗量，物品沿用配电合同。
			const lensID = 1209
			k := freightKey{p.ID, lensID}
			relayNotice(k)
			writeInitialStock(out, "光子模式射线接收器", item(lensID), receivers.Count, receivers.LensRatePerMinute, wait[k], true, shipments.first[k])
		}
		for i, job := range plans[p.ID] {
			for _, seed := range recipeSeeds(job, data) {
				if seed.spray {
					fmt.Fprintf(out, "  本星工序 %d，配方 %d 自产自喷，首轮预充%s。按每台各路原料分别取整，每台备 %d 件，%d 台共 %d 件。分送到各行独立供剂口，先逐路试喷，确认产物入塔后能持续回送再按额定负荷取货。\n", i+1, job.RecipeID, item(seed.item), seed.count, job.MachineCount, job.MachineCount*seed.count)
					continue
				}
				fmt.Fprintf(out, "  本星工序 %d，配方 %d 回流预充%s，每台 %d 件，%d 台共 %d 件。开始循环后停止人工补入。\n", i+1, job.RecipeID, item(seed.item), seed.count, job.MachineCount, job.MachineCount*seed.count)
			}
		}
		for _, port := range p.Ports {
			if port.RatePerMinute <= 0 {
				continue
			}
			rate := portQuantity(port)
			switch port.Kind {
			case "storage":
				fmt.Fprintf(out, "  余料%s持续清运 %s 件/分钟。", item(port.ItemID), rate)
				if port.StorageItems > 0 {
					seconds := math.Floor(60 * float64(port.StorageItems) / port.RatePerMinute)
					if seconds < 1 {
						out.WriteString("指定空仓不足 1 秒用量，须立即清运。")
					} else {
						fmt.Fprintf(out, "指定空仓理论上限约 %.0f 秒。", seconds)
					}
				}
				out.WriteByte('\n')
			case "delivery":
				fmt.Fprintf(out, "  持续取走全部%s，净交付 %s 件/分钟。", item(port.ItemID), rate)
				for _, s := range p.StationStorage {
					if s.ItemID == port.ItemID && s.Count > 0 {
						fmt.Fprintf(out, "全星同货槽总容量折合 %.1f 秒净产量，含其他用途，不能作为该取货点的缓冲时间。", math.Floor(float64(s.Count)*600/port.RatePerMinute)/10)
						break
					}
				}
				out.WriteByte('\n')
			}
		}
	}
	out.WriteString("若产物停运或仓储接近上限，先恢复所有出货和清仓，再重启回流、供电和联产。连续观察多个运输往返及完整仓储周期，核对净取货量、存量变化和供电，避免把消耗启动库存计入稳产。\n")
}
