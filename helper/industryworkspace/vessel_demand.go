package industryworkspace

// 文件职责：阻止兼任接收的塔主动派走出口船。使用：绑定分图船数后，先重建有混用的整星。
// 边界：原版按整塔共享船池，不能用分组优先级禁止另一货槽取货。已有的无人机与供电实装核验仍须通过。

import (
	"fmt"
	"slices"

	"DysonSphereBox/helper/blueprint/planet"
)

// sharedVesselDemand 汇总装有运输船且启用远需的星球，不依赖已有收货速率或是否已经生成过站对。
type sharedVesselDemand map[int64]int

func (a sharedVesselDemand) Error() string {
	return fmt.Sprintf("有 %d 个工地的远需塔会占用发货船，需要分开收发", len(a))
}

func (m *freightManifest) sharedVesselDemand() sharedVesselDemand {
	affected := sharedVesselDemand{}
	for id, towers := range m.towers {
		for _, t := range towers {
			if t.ships == 0 {
				continue
			}
			for _, s := range t.slots {
				if s.item > 0 && s.remote == 2 {
					affected[id]++
					break
				}
			}
		}
	}
	return affected
}

// separateVesselDemand 为最终重建同时禁止各类进出口货物共用派船塔；包括补塔时新开的远需槽。
func separateVesselDemand(input *planet.ProductionRequest) {
	if len(input.Plan.Inbound) == 0 || len(input.Plan.OutboundFleet) == 0 {
		return
	}
	pairs := slices.Clone(input.Options.SeparateExportPairs)
	seen := map[[2]int]bool{}
	for _, k := range pairs {
		seen[k] = true
	}
	for _, out := range input.Plan.OutboundFleet {
		if !(out.VesselLoad > 0) {
			continue
		}
		for _, in := range input.Plan.Inbound {
			if in.Batches <= 0 || in.ItemID == out.ItemID {
				continue
			}
			pair := [2]int{out.ItemID, -in.ItemID}
			if !seen[pair] {
				pairs = append(pairs, pair)
				seen[pair] = true
			}
		}
	}
	slices.SortFunc(pairs, func(a, b [2]int) int { return slices.Compare(a[:], b[:]) })
	input.Options.SeparateExportPairs = pairs
}
