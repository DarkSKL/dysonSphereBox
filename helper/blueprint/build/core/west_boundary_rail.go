package build

// 文件职责：确认独占生产轨是否可以从另一端接线，并在所有权证明成立后固定方向。
// 使用：生产轨几何已固定、全场接线尚未开始时。边界：不移动任何机器臂、机器或带，不改变生产归属和毛流。
// 特殊取放偏移、分支、共轨、回流和已连接的物理端均保持原方向。

import "slices"

// westBoundaryRail 职责：保留一条候选机器轨及方向证明。使用：真实接线前择端。边界：共享、失活和无接触臂的轨道均不可换向。
type westBoundaryRail struct {
	route *transportRoute
	row   *transportRow
	// track、input 职责：以原带头在前记录有向轨。使用：找相反接头。边界：出货的 input 为负，原料为配方轨序号。
	track []*placed
	input int
	// rate、contact、label 职责：定位原机器标注、反向后的机器接点及带头图标。使用：同步换端。边界：都只引用原轨实物。
	rate, contact, label *placed
	// seen、fixed 职责：记录原轨成员和不兼容引用。使用：提交前核对。边界：有疑点时放弃换端。
	seen  int
	fixed bool
}

// opposite 职责：返回另一端的真实带头及相邻内侧点。使用：比较两个方向。边界：仅用于已确认至少有两节的轨道。
func (r *westBoundaryRail) opposite() westBoundaryHead {
	n := len(r.track)
	return westBoundaryHead{head: r.track[n-1], inner: r.track[n-2]}
}

// eligibleConveyorRow 职责：初筛两侧可用的机排。使用：轨道归属证明之前。边界：回流、喷涂、特殊取放及已固定顺序的机排不改向。
func eligibleConveyorRow(row *transportRow) bool {
	return row != nil && row.line != nil && row.terminalShare == nil && row.terminalTrunk == nil && len(row.recycles) == 0 && len(row.buffers) == 0 && row.selfSpray == nil &&
		row.info.IncreasePoints == 0 && len(row.line.coaters) == 0 && !row.line.referenceLowTracks && !row.line.densePaired && !row.line.machineDirect && !row.line.colliderCorridor && row.line.packedInput == 0
}

// outputRail 职责：识别该去向独占的出货带。使用：成品与中间产品。边界：过滤支线、续接干线和其他去向共用的带不调整方向。
func (c conveyorConnection) outputRail() *westBoundaryRail {
	r := c.route
	row := r.from
	if !eligibleConveyorRow(row) || r.start == nil || r.start != c.source.head || r.routingEntry != nil ||
		len(r.path) != 1 || r.path[0] != r.start || len(r.filters) != 0 || r.trunkContinuation || r.cascade != nil || r.foundryOverflow || r.foundryTap {
		return nil
	}
	count := 0
	for _, other := range row.outputs {
		if other.edge.ItemID == r.edge.ItemID {
			if other != r {
				return nil
			}
			count++
		}
	}
	track := row.line.outputForItem(r.edge.ItemID)
	if count != 1 || len(track) < 2 || track[0] != r.start || track[1] != c.source.inner || !slices.Equal(track[1:], r.sharedPath) {
		return nil
	}
	return (&westBoundaryRail{route: r, row: row, track: track, input: -1}).verified()
}

// inputRail 职责：把接驳短带和机器原料带合并审查。使用：独立配方原料。边界：供剂、回流、优先门或不明确的用途均不调整。
func (c conveyorConnection) inputRail() *westBoundaryRail {
	r, row := c.route, c.route.to
	if !eligibleConveyorRow(row) || r.end == nil || r.inputRole != recipeInputRole || r.priorityInput != nil || r.cascade != nil || r.foundryOverflow || r.foundryTap {
		return nil
	}
	item := r.edge.ItemID
	i := denseMaterialInputIndex(row, item)
	if i < 0 || i >= len(row.line.inputs) || row.inputs[item] != r.end {
		return nil
	}
	track, stub := row.line.inputs[i], row.inputStubs[item]
	if len(track) == 0 || len(stub) == 0 || stub[0] != r.end {
		return nil
	}
	if stub[len(stub)-1] == track[0] {
		stub = stub[:len(stub)-1]
	}
	if len(stub) > 0 {
		track = append(slices.Clone(stub), track...)
	}
	if len(track) < 2 || track[0] != r.end || track[1] != c.target.inner {
		return nil
	}
	return (&westBoundaryRail{route: r, row: row, track: track, input: i}).verified()
}

// verified 职责：逐节点核对方向、速率标注及开放端。使用：初筛后的地面轨。边界：参数不明、方向不连续或有其他接线时不迁移。
func (rail *westBoundaryRail) verified() *westBoundaryRail {
	track := rail.track
	direction := "output"
	if rail.input >= 0 {
		direction = "input"
	}
	for i, belt := range track {
		if belt == nil || !surfaceIsBelt(belt.record.ItemID) || belt.input != nil || belt.splitterPortLink != nil || belt.flowMonitorHost != nil || belt.a.z != 0 {
			return nil
		}
		next := i - 1
		if rail.input >= 0 {
			next = i + 1
		}
		if next >= 0 && next < len(track) {
			if belt.output != track[next] || belt.record.OutputToSlot != 1 {
				return nil
			}
		} else if belt.output != nil {
			return nil
		}
		if data := belt.record.Parameters; len(data) != 0 {
			if rail.label != nil || len(data) != 2 || int(data[0]) != rail.route.edge.ItemID || i != 0 && data[1] != 0 {
				return nil
			}
			rail.label = belt
		}
		if belt.productionRate != nil {
			if rail.rate != nil || belt.productionRate.ItemID != rail.route.edge.ItemID || belt.productionRate.Direction != direction {
				return nil
			}
			rail.rate = belt
		}
	}
	return rail
}

// prepareWestBoundaryRails 职责：按所有实际引用证明轨道独占。使用：选定接线端之前。
// 边界：只允许本行原位取放和本轨唯一前驱，侧取、汇合、共享、缺失及非零取放偏移都会冻结原轨。
// 逻辑流：1. 排除共享物料组并收集独立轨 => 2. 核对路由和实体引用 => 3. 只交付有机器接点且成员完整的轨道。
func (b *builder) prepareWestBoundaryRails(links []conveyorConnection) {
	b.prepareConveyorRails(links, false)
}

// prepareConveyorRails 职责：为指定范围的生产轨确认独占性，所有其他引用仍参加核对。
// 使用：箱塔接线与内部工序接线分开选头。边界：只在明确要求时检查箱塔内部生产轨，设施接头不参与内部择向。
func (b *builder) prepareConveyorRails(links []conveyorConnection, internal bool) {
	// member 职责：为轨道实体提供唯一归属及序号。使用：核对真实相邻关系。边界：重复归属冻结双方。
	type member struct {
		rail  *westBoundaryRail
		index int
	}
	members := make(map[*placed]member)
	blocked := make(map[*placed]bool)
	// 已就地合流、直抓和共料不进入寻路队列，仍可能从队列外引用一段生产轨。
	// 逻辑流：1. 标记本轮已核验路线 => 2. 查所有规范边和物料网 => 3. 非本轮引用冻结整条相关轨。
	represented := make(map[*transportRoute]bool, len(links))
	for i := range links {
		represented[links[i].route] = true
	}
	preserve := func(route *transportRoute) {
		if route == nil || represented[route] {
			return
		}
		for _, list := range [][]*placed{{route.start, route.end, route.boundary, route.priorityInput, route.routingEntry}, route.path, route.sharedPath} {
			for _, belt := range list {
				if belt != nil {
					blocked[belt] = true
				}
			}
		}
	}
	for _, route := range b.transportRoutes {
		preserve(route)
	}
	for _, route := range b.denseMaterialNetworkRoutes() {
		preserve(route)
	}

	if b.denseProducerSplits != nil {
		for _, group := range b.denseProducerSplits.groups {
			blocked[group.head] = true
		}
	}
	if b.denseMaterialNetworks != nil {
		// 多个规范份额可映射到同一个物理来源；该出货轨和消费侧的串供轨同样不可独立换端。
		for source := range b.denseMaterialNetworks.members {
			blocked[source.start] = true
			for _, node := range source.sharedPath {
				blocked[node] = true
			}
		}
		for _, g := range b.denseMaterialNetworks.groups {
			for _, p := range g.entries {
				blocked[p] = true
			}
			for _, p := range g.exits {
				blocked[p] = true
			}
		}
	}
	for i := range links {
		c := &links[i]
		if b.directBoundaryUnits != nil {
			facility := c.route.boundary != nil && (c.route.from == nil) != (c.route.to == nil)
			if internal && !c.route.independentDockLink() || !internal && !facility {
				continue
			}
		}
		if !blocked[c.source.head] {
			c.from = c.outputRail()
		}
		if !blocked[c.target.head] {
			c.to = c.inputRail()
		}
		for _, rail := range []*westBoundaryRail{c.from, c.to} {
			if rail == nil {
				continue
			}
			for j, belt := range rail.track {
				if blocked[belt] || int(belt.record.ItemID) != 2000+b.setting.BeltLv || belt.record.ModelIndex != b.models[2000+b.setting.BeltLv] ||
					belt.deliveryMonitor != nil || belt.nativeAlignedDoseHost != nil || belt.densityCargo.enabled || belt.splitterGate != nil {
					rail.fixed = true
				}
				if old, ok := members[belt]; ok {
					old.rail.fixed = true
					rail.fixed = true
				}
				members[belt] = member{rail, j}
			}
		}
	}
	if len(members) == 0 {
		return
	}
	for _, c := range links {
		r := c.route
		for _, nodes := range [][]*placed{{r.start, r.end, r.boundary, r.routingEntry}, r.path, r.sharedPath} {
			for _, belt := range nodes {
				if ref, ok := members[belt]; ok && ref.rail.route != r {
					ref.rail.fixed = true
				}
			}
		}
	}
	for _, e := range b.all {
		// 监测、供剂、特殊货物采样目标属于物理身份引用，不一定出现在 input/output 中。
		if e.flowMonitorHost != nil || e.nativeAlignedDoseHost != nil || e.densityCargo.enabled {
			for _, anchor := range []*placed{e.flowMonitorHost, e.nativeAlignedDoseHost} {
				if part, ok := members[anchor]; ok {
					part.rail.fixed = true
				}
			}
			for _, anchor := range e.densityCargo.track {
				if part, ok := members[anchor]; ok {
					part.rail.fixed = true
				}
			}
		}
		if part, ok := members[e]; ok {
			part.rail.seen++
		}
		for _, input := range []bool{true, false} {
			belt, machine, offset := e.output, e.input, e.record.OutputOffset
			if input {
				belt, machine, offset = e.input, e.output, e.record.InputOffset
			}
			target, ok := members[belt]
			if !ok {
				continue
			}
			rail, k := target.rail, target.index
			if !input {
				prev := k + 1
				if rail.input >= 0 {
					prev = k - 1
				}
				if prev >= 0 && prev < len(rail.track) && rail.track[prev] == e {
					continue
				}
			}
			if (rail.input >= 0) != input || e.record.ItemID < 2011 || e.record.ItemID > 2014 || e.densityCargo.enabled || offset != 0 ||
				!slices.Contains(rail.row.line.machines, machine) {
				rail.fixed = true
				continue
			}
			if rail.contact == nil || k > members[rail.contact].index {
				rail.contact = belt
			}
		}
	}
	for i := range links {
		for _, side := range []**westBoundaryRail{&links[i].from, &links[i].to} {
			if rail := *side; rail != nil && (rail.fixed || rail.contact == nil || rail.seen != len(rail.track)) {
				*side = nil
			}
		}
	}
}

// apply 职责：在生产轨和接线请求之间同步切换带头。使用：方向通过独占证明且选定后。
// 边界：不改变分拣器绑定或物料流量，毛流标注移至新方向上的真实机器接点，接线后仍需执行完整规则。
func (rail *westBoundaryRail) apply() {
	r, track := rail.route, rail.track
	old := track[0]
	if rail.input >= 0 {
		reverse(track)
	}
	slices.Reverse(track)
	head := track[0]
	if rail.label != nil && rail.label != head {
		head.record.Parameters, rail.label.record.Parameters = rail.label.record.Parameters, nil
	}
	if rail.rate != nil && rail.rate != rail.contact {
		rail.contact.productionRate, rail.rate.productionRate = rail.rate.productionRate, nil
	}
	if rail.input >= 0 {
		rail.row.line.inputs[rail.input] = track
		rail.row.inputs[r.edge.ItemID], rail.row.inputStubs[r.edge.ItemID] = head, track[:1:1]
		r.end = head
	} else {
		reverse(track)
		if r.boundary == old {
			r.boundary = head
		}
		r.start, r.path[0] = head, head
		r.sharedPath = slices.Clone(track[1:])
	}
}
