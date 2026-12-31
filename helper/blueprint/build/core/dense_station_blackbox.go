package build

// 文件职责：构造内部直连、仅对外边界使用最少共享塔的真实黑盒候选。
// 使用：普通与超密度塔模式；边界：复用可信机器、分流、供剂、回流及最终逐边证明，几何规则由请求密度决定。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/contract"
	"DysonSphereBox/helper/quant"
)

// assembleStationBlackbox 职责：按一个具名规格装配真实直连核心与对外物流塔；使用：普通和密铺共用单次求解；边界：不新建候选、不枚举、不终检或编码。
func (candidate *builder) assembleStationBlackbox(ctx context.Context, req Request, dataset *quant.Dataset, config contract.StationConfig, spec StationCandidateSpec) error {
	// 装配能力只在本步骤内按值复制，避免修改只读输入策略。
	policy := *candidate.policy
	policy.lineAssembly = lineAssemblyCapabilities{reverseOutputRows: true, writeInputParameters: true, useLocalLinePower: true}
	policy.connectedRows = connectedRowsCapabilities{prepareConnectedSelfSpray: true}
	policy.logistics = logisticsFinalization{validateConnectedRoutes: true, validateSelfSprays: true, validateEdgeConservation: true}
	policy.records = recordStationBlackbox
	policy.connectedSurfaceAnchor = true
	candidate.policy = &policy
	candidate.denseSpatial, candidate.connectedCompactBelts, candidate.connectedGlobalPower = true, true, true
	candidate.denseSpatialOrder, candidate.denseMaxSpan, candidate.denseRefine = spec.Order, spec.MaxSpan, spec.Refine
	candidate.denseStreetCandidate, candidate.denseStreetRotation, candidate.denseStreetGroupLimit = spec.Street, spec.Rotation, spec.Groups
	candidate.denseLatitudeSpan = spec.LatitudeSpan
	if spec.MaterialOrder {
		candidate.denseUnitOrder = func(ctx context.Context, units []denseSpatialUnit) ([]denseSpatialUnit, error) {
			return candidate.denseStationMaterialUnitOrder(ctx, units, spec.ConsumerFirst)
		}
		candidate.directBoundaryAttach = candidate.attachDenseStationSprayExits
		candidate.directBoundaryCommit = candidate.commitDenseStationSprayNetwork
	}
	candidate.directBoundaryUnits = func(ctx context.Context, rows []*transportRow) ([]denseSpatialUnit, error) {
		if spec.MaterialNetworks {
			if err := candidate.prepareDenseStationSprayNetwork(ctx); err != nil {
				return nil, err
			}
		}
		return candidate.buildDenseStationBoundaries(ctx, config, spec.LinearTowers)
	}
	// 独立种子保留入场时的供电设置。机器行装配过程中会暂时关闭局部布电。
	seed := &builder{setting: candidate.setting, policy: candidate.policy, flowGraph: candidate.flowGraph, preview: candidate.preview}
	measure := func() (float64, error) {
		limits, err := seed.layoutHeightCandidates(ctx, req, dataset, true)
		if err != nil {
			return 0, err
		}
		if len(limits) == 0 {
			return 0, &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "塔候选缺少真实占位高度"}
		}
		if spec.HeightChoice < len(limits) {
			return limits[spec.HeightChoice], nil
		}
		return limits[0], nil
	}
	limit := 0.
	if !req.FirstVerifiedLayout || spec.Street || candidate.directBoundaryExtentScale == 0 || req.SurfaceLayout == nil || req.SurfaceLayout.LatitudeZone == "" {
		var err error
		limit, err = measure()
		if err != nil {
			return err
		}
		measure = nil
	}
	err := candidate.prepareRowsWithHeight(ctx, req, dataset, limit, true, measure)
	if err == nil {
		err = candidate.completePreparedConnected(ctx, req)
	}
	if err == nil && candidate.denseLatitudeSpan > 0 {
		low, high := bounds(candidate.all)
		if math.Ceil(high.y-low.y)+1 > candidate.denseLatitudeSpan+1e-6 {
			err = &blueprint.Error{Code: "GEN_E_DENSITY_LAYOUT", Message: fmt.Sprintf("大厂候选实际工作格纬向%.3f超过声明预算%.3f，不将加高包装成窄纬布局", math.Ceil(high.y-low.y)+1, candidate.denseLatitudeSpan)}
		}
	}
	return err
}

// buildDenseStationBoundaries 职责：创建真实塔与每条独立边界的短带口，再一起交给全场轮廓装箱；使用：机器行完成后的公共hook；边界：塔间固定相对距离是必要设施约束，空隙不作为独占矩形。
func (b *builder) buildDenseStationBoundaries(ctx context.Context, config contract.StationConfig, linearTowers bool) ([]denseSpatialUnit, error) {
	boundaryRoutes, err := b.planDenseStationSharedOutputs(ctx)
	if err != nil {
		return nil, err
	}
	plan, err := planDenseStationBoundaries(ctx, boundaryRoutes, stationInventory{config.ItemSlots, b.warperStock}, b.logistics.BeltCapacityPerMinute)
	if err != nil {
		return nil, err
	}
	pitch := math.Ceil(math.Sqrt(float64(surfaceStationDistanceLimit(int16(config.StationID), int16(config.StationID))))/planarGridLength) + 1
	columns := max(1, int(math.Ceil(math.Sqrt(float64(len(plan.towers))))))
	if linearTowers {
		columns = len(plan.towers)
	}
	if height := denseLatitudeHeightLimit(ctx, math.Inf(1)); !math.IsInf(height, 1) {
		maximumRows := max(1, int(math.Floor((height-10)/pitch))+1)
		if maximumRows < len(plan.towers) {
			columns = max(columns, (len(plan.towers)+maximumRows-1)/maximumRows)
		}
	}
	begin := len(b.all)
	b.owner = -1
	ports := []denseStreetPort{}
	units := []denseSpatialUnit{}
	for i := range plan.towers {
		unitBegin, portBegin := len(b.all), len(ports)
		stock := &plan.towers[i]
		stock.tower = b.createStation(vector{float64(i%columns)*pitch + 5, float64(i/columns)*pitch + 5, 0}, stock.items, config)
		for slot := 0; slot < 12; slot++ {
			stock.tower.record.Parameters[192+slot*4] = 0
			stock.tower.record.Parameters[193+slot*4] = 0
		}
		for port, index := range stock.routes {
			route := plan.routes[index]
			output := route.to == nil
			// 均匀使用四边以避免所有外部物料堵在单侧；实际路线仍按真实端点求解。
			slots := []int{10, 1, 7, 4, 9, 0, 6, 3, 11, 2, 8, 5}
			if selection, ok := densityLatitudeSelectionFor(func() string { zone, _ := ctx.Value(densityLatitudeKey{}).(string); return zone }()); ok && selection.tier == 5 {
				slots = []int{10, 4, 9, 5, 11, 3, 1, 7, 0, 6, 2, 8}
			}
			slot := slots[port]
			points := append([]vector{denseStationOuter(stock.tower.a, slot)}, denseStationInner(stock.tower.a, slot)...)
			belts := b.byPath(points)
			head, last := belts[0], belts[len(belts)-1]
			head.record.Parameters = []int32{int32(route.edge.ItemID), int32(math.Ceil(route.rate))}
			last.record.Parameters = []int32{int32(route.edge.ItemID), 0}
			base := 192 + slot*4
			owner := 0
			if output {
				last.output = stock.tower
				last.record.OutputToSlot = int8(slot)
				stock.tower.record.Parameters[base] = 2
				route.end, route.boundary = head, stock.tower
				b.bindDenseStationSharedOutputs(route, head, stock.tower)
				owner = route.from.owner
			} else {
				reverse(belts)
				last.input = stock.tower
				last.record.InputFromSlot = int8(slot)
				stock.tower.record.Parameters[base] = 1
				for itemSlot, item := range stock.items {
					if item.id == route.edge.ItemID {
						stock.tower.record.Parameters[base+1] = int32(itemSlot + 1)
						break
					}
				}
				route.start, route.boundary = head, stock.tower
				route.path = []*placed{head}
				owner = route.to.owner
			}
			b.stationLinks = append(b.stationLinks, stationTransportLink{item: route.edge.ItemID, output: output, tower: stock.tower, belt: last, slot: slot, head: head, path: append([]*placed(nil), belts[1:]...), owner: owner, rate: route.rate})
			ports = append(ports, denseStreetPort{item: route.edge.ItemID, input: output, head: head, inner: belts[1]})
		}
		units = append(units, denseSpatialUnit{entities: append([]*placed(nil), b.all[unitBegin:]...), ports: append([]denseStreetPort(nil), ports[portBegin:]...)})
	}
	b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "dense-station-facility-bound", Status: "passed", Message: fmt.Sprintf("仅对外%d类供需库存；按所选带速聚合的物料下界%d塔/至少%d带口，当前%d条独立边界lane下界%d塔，实际%d塔；库存槽%d、每塔12口；当前lane分配最少塔搜索证明=%t。内部中间流不占塔槽，未假设运输站堆叠科技", plan.roleCount, plan.materialLowerBound, plan.minimumPorts, len(plan.routes), plan.laneLowerBound, len(plan.towers), config.ItemSlots, plan.proven)})
	if polar, _ := ctx.Value(densityPolarRootKey{}).(bool); polar {
		return units, nil
	}
	if independent, _ := ctx.Value(independentStationPlacementKey{}).(bool); independent {
		b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "independent-station-placement", Status: "passed", Message: "物流塔按各自真实轮廓与供需端口独立落位；仅塔中心之间保留必要间距，机器可填入塔间空间"})
		return units, nil
	}
	return []denseSpatialUnit{{entities: append([]*placed(nil), b.all[begin:]...), ports: ports}}, nil
}

// finalizeDenseStationBlackbox 职责：证明每条对外lane独占合法真实塔口，而全规范内部路线随后由公共direct终检证明；使用：仅本候选的私有适配器；边界：不以库存配置代替真实带链。
func finalizeDenseStationBlackbox(ctx context.Context, b *builder, records []blueprint.Building) error {
	if err := b.validateDenseStationSprayNetwork(ctx); err != nil {
		return err
	}
	if err := validateStationPorts(ctx, records, b.warperStock); err != nil {
		return err
	}
	indices := map[*placed]int{}
	for i, p := range b.all {
		indices[p] = i
	}
	byHead := map[*placed]*stationTransportLink{}
	usedSlots := map[[2]int]bool{}
	for i := range b.stationLinks {
		link := &b.stationLinks[i]
		if ctx.Err() != nil {
			return &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "黑盒塔边界核验已取消"}
		}
		if link.sprayRecycle != nil || !finitePositive(link.rate) || link.rate > b.logistics.BeltCapacityPerMinute+1e-6 {
			return &blueprint.Error{Code: "GEN_E_PORT_CAPACITY", Message: "黑盒边界不是有效独立净流带"}
		}
		for _, p := range append(append([]*placed{}, link.path...), link.head, link.tower, link.belt) {
			if _, ok := indices[p]; !ok {
				return &blueprint.Error{Code: "GEN_E_CONNECTIVITY", Message: "黑盒塔引用了最终库存外的带口"}
			}
		}
		key := [2]int{indices[link.tower], link.slot}
		if usedSlots[key] || byHead[link.head] != nil {
			return &blueprint.Error{Code: "GEN_E_STATION_PORT", Message: "黑盒独立lane重复使用同一塔口"}
		}
		usedSlots[key] = true
		byHead[link.head] = link
		if err := validateStationLink(link, indices, records); err != nil {
			return err
		}
		// 黑盒对外角色同时约束星际塔的本地/星际字段；只核对本地角色会放过反向远程供需。
		if b.policy.station.Config.DualRoleFields {
			want := int32(2)
			if link.output {
				want = 1
			}
			parameters := records[indices[link.tower]].Parameters
			found := false
			for slot := 0; slot < b.policy.station.Config.ItemSlots; slot++ {
				if parameters[slot*6] == int32(link.item) {
					found = parameters[slot*6+2] == want
					break
				}
			}
			if !found {
				return &blueprint.Error{Code: "GEN_E_STATION_PORT", Message: "黑盒星际库存的远程供需角色与实际对外物料不一致"}
			}
		}
	}
	used := map[*stationTransportLink]float64{}
	sharedOutputs := map[*stationTransportLink]*denseStationOutputGroup{}
	shared := map[*stationTransportLink]*denseStationSprayGroup{}
	sharedMaterials := map[*stationTransportLink]*transportRoute{}
	matchedOwner := map[*stationTransportLink]bool{}
	internal := 0
	for _, route := range b.transportRoutes {
		if route.from != nil && route.to != nil {
			internal++
			continue
		}
		output := route.to == nil
		head := route.start
		if output {
			head = route.end
		}
		if source := b.stationPairMember(route); source != nil {
			head = source.start
		}
		link := byHead[head]
		if link == nil || route.boundary != link.tower || link.item != route.edge.ItemID || link.output != output {
			return transportAllocationError(route.edge, route.rate, "黑盒对外份额缺少唯一且方向正确的真实塔口")
		}
		owner := route.to
		if output {
			owner = route.from
		}
		if owner == nil {
			return transportAllocationError(route.edge, route.rate, "黑盒外部端口归属与实际机器行不符")
		}
		var group *denseStationSprayGroup
		if b.denseStationSprayNetwork != nil {
			group = b.denseStationSprayNetwork.byRoute[route]
		}
		materialSource, err := b.denseStationSharedInputSource(route, link)
		if err != nil {
			return err
		}
		outputGroup, err := b.denseStationSharedOutputGroup(route, link)
		if err != nil {
			return err
		}
		if outputGroup != nil {
			if group != nil || materialSource != nil || shared[link] != nil || sharedMaterials[link] != nil || used[link] > 0 && sharedOutputs[link] != outputGroup {
				return transportAllocationError(route.edge, route.rate, "共享出口被不同的物理来源或角色重复使用")
			}
			if sharedOutputs[link] == nil {
				if err := b.validateDenseStationOutputGroup(ctx, outputGroup, link); err != nil {
					return err
				}
			}
			sharedOutputs[link] = outputGroup
		} else if group == nil && materialSource != nil {
			if shared[link] != nil || used[link] > 0 && sharedMaterials[link] != materialSource {
				return transportAllocationError(route.edge, route.rate, "原料塔口被不同的物理供给或供剂角色重复使用")
			}
			sharedMaterials[link] = materialSource
		} else if group == nil {
			if used[link] > 0 || owner.owner != link.owner || math.Abs(link.rate-route.rate) > 1e-6 {
				return transportAllocationError(route.edge, route.rate, "独立塔带口被重复分配或改变份额")
			}
		} else {
			if materialSource != nil || sharedMaterials[link] != nil || group.physical.start != head || group.physical.boundary != link.tower || used[link] > 0 && shared[link] != group || math.Abs(group.physical.rate-link.rate) > 1e-6 {
				return transportAllocationError(route.edge, route.rate, "共享供剂份额未绑定到已验证的同一真实串供口")
			}
			shared[link] = group
		}
		used[link] += route.rate
		matchedOwner[link] = matchedOwner[link] || owner.owner == link.owner
	}
	if len(used) != len(b.stationLinks) {
		return &blueprint.Error{Code: "GEN_E_PORT_UNVERIFIED", Message: "黑盒存在未计入规范图的塔端口"}
	}
	for link, rate := range used {
		if !matchedOwner[link] || math.Abs(rate-link.rate) > 1e-6 {
			return &blueprint.Error{Code: "GEN_E_FLOW", Message: "黑盒实际塔口聚合份额或来源归属不守恒"}
		}
	}
	if len(sharedMaterials) > 0 {
		b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "dense-station-shared-inputs", Status: "passed", Message: fmt.Sprintf("%d个真实原料塔口共享给同物料消费轨，规范份额完整映射到同一物理供给；真实串供链和配置满负荷带宽由公共物流终检逐组复算", len(sharedMaterials))})
	}
	b.recordDenseStationOutputSharing()
	b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "dense-station-blackbox", Status: "passed", Message: fmt.Sprintf("%d条内部lane采用真实传送带，%d条外部lane逐一连接真实库存/带口；全部规范边随后统一验证方向、共享带能力和流量守恒", internal, len(used))})
	return nil
}
