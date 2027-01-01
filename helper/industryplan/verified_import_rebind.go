package industryplan

import "slices"

// orderManualImportPorts 保留已验工地逐口消费的顺序，只接受完全相同的端口或一对一重签的手动进口。
// 使用：同一工地的工艺、采矿与供电合同未改变时，在按端口重新投影物料账之前调用。
func orderManualImportPorts(before, next []Port) ([]Port, bool) {
	if len(before) != len(next) {
		return nil, false
	}
	// 优先保留仍有相同供货星的货单，再在同一货种、吞吐和库存下配对变更对端。
	nextByKey := make(map[portKey]int, len(next))
	beforeKeys := make(map[portKey]bool, len(before))
	for i, port := range next {
		key := portKey{port.ItemID, port.Kind, port.PeerPlanetID}
		if _, exists := nextByKey[key]; exists || !finite(port.RatePerMinute) || port.RatePerMinute < 0 || port.StorageItems < 0 {
			return nil, false
		}
		nextByKey[key] = i
	}
	ordered := make([]Port, len(before))
	used := make([]bool, len(next))
	var unmatched []int
	for i, port := range before {
		key := portKey{port.ItemID, port.Kind, port.PeerPlanetID}
		if beforeKeys[key] || !finite(port.RatePerMinute) || port.RatePerMinute < 0 || port.StorageItems < 0 {
			return nil, false
		}
		beforeKeys[key] = true
		j, exists := nextByKey[key]
		if exists {
			if port != next[j] {
				return nil, false
			}
			ordered[i], used[j] = next[j], true
		} else {
			if port.Kind != "import" || port.PeerPlanetID <= 0 || port.RatePerMinute <= 0 {
				return nil, false
			}
			unmatched = append(unmatched, i)
		}
	}
	byShape := make(map[Port]Port, len(unmatched))
	for j, port := range next {
		if used[j] {
			continue
		}
		if port.Kind != "import" || port.PeerPlanetID <= 0 || port.RatePerMinute <= 0 {
			return nil, false
		}
		shape := port
		shape.PeerPlanetID = 0
		if _, exists := byShape[shape]; exists {
			return nil, false
		}
		byShape[shape] = port
	}
	for _, i := range unmatched {
		shape := before[i]
		shape.PeerPlanetID = 0
		port, ok := byShape[shape]
		if !ok {
			return nil, false
		}
		ordered[i] = port
		delete(byShape, shape)
	}
	return ordered, true
}

// rebindImportPeers 重签手动航线收货端的已验工地。
// 边界：原版塔只编码货种与需求模式；仅替换同序同容量进口的玩家指定对端，旧实物和回执不变。
func (old verifiedLayout) rebindImportPeers(next PlanetPlan) (PlanetActual, bool) {
	if !old.site.ManualRoutes || !next.ManualRoutes || len(old.site.Ports) != len(next.Ports) {
		return PlanetActual{}, false
	}
	// 先沿用原对端核验其它合同，包括实装余量可覆盖的名义功耗变化。
	withOldPeers := next
	withOldPeers.Ports = old.site.Ports
	withOldPeers.Inbound = old.site.Inbound
	if !sameInboundCargo(old.site.Inbound, next.Inbound) || !old.matches(withOldPeers) {
		return PlanetActual{}, false
	}

	peers := make(map[portKey]int64)
	targets := make(map[portKey]bool)
	changed := false
	for i, before := range old.site.Ports {
		after := next.Ports[i]
		if before.Kind != "import" {
			if before != after {
				return PlanetActual{}, false
			}
			continue
		}
		rebound := before
		rebound.PeerPlanetID = after.PeerPlanetID
		if rebound != after || before.PeerPlanetID <= 0 || after.PeerPlanetID <= 0 ||
			before.PeerPlanetID == next.PlanetID || after.PeerPlanetID == next.PlanetID ||
			before.ItemID <= 0 || !finite(before.RatePerMinute) || before.RatePerMinute <= 0 || before.StorageItems < 0 {
			return PlanetActual{}, false
		}
		from := portKey{before.ItemID, before.Kind, before.PeerPlanetID}
		to := portKey{after.ItemID, after.Kind, after.PeerPlanetID}
		if _, exists := peers[from]; exists || targets[to] {
			return PlanetActual{}, false
		}
		peers[from], targets[to] = after.PeerPlanetID, true
		changed = changed || from != to
	}
	if !changed || CheckSiteWitness(old.site, old.actual) != nil {
		return PlanetActual{}, false
	}

	actual := old.actual
	actual.Ports = slices.Clone(actual.Ports)
	for i := range actual.Ports {
		port := &actual.Ports[i]
		if port.Kind != "import" {
			continue
		}
		key := portKey{port.ItemID, port.Kind, port.PeerPlanetID}
		if peer, exists := peers[key]; exists {
			port.PeerPlanetID = peer
		} else if targets[key] {
			// 额外的旧回执不得与重签目标叠加，否则新合同可能重复消费该路径的容量。
			return PlanetActual{}, false
		}
	}
	if CheckSiteWitness(next, actual) != nil {
		return PlanetActual{}, false
	}
	return actual, true
}
