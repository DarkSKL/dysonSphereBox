package industryplan

import "DysonSphereBox/helper/quant"

// retainFactoryBlockOrder 在本轮分工之后复用同星旧块的施工顺序，其余块按本轮顺序追加。
// 只移动编号与本轮量化切片的配对，不带入上一档速率或机器数据。
func retainFactoryBlockOrder(site *PlanetPlan, previous []string) {
	ids, productions := site.BlockIDs, site.Plan.Productions
	if len(ids) < 2 || len(previous) == 0 {
		return
	}
	indicesByID := make(map[string]int, len(ids))
	for i, id := range ids {
		indicesByID[id] = i
	}
	order := make([]int, 0, len(ids))
	for _, id := range previous {
		if i, exists := indicesByID[id]; exists {
			order = append(order, i)
			delete(indicesByID, id)
		}
	}
	if len(order) == 0 {
		return
	}
	for i, id := range ids {
		if _, exists := indicesByID[id]; exists {
			order = append(order, i)
		}
	}
	for i, source := range order {
		if i != source {
			reorderedIDs := make([]string, len(ids))
			reorderedProductions := make([]quant.Production, len(productions))
			for destination, source := range order {
				reorderedIDs[destination] = ids[source]
				reorderedProductions[destination] = productions[source]
			}
			site.BlockIDs, site.Plan.Productions = reorderedIDs, reorderedProductions
			return
		}
	}
}
