package build

// 文件职责：在紧凑候选的固定几何上联合选择互不冲突的感应塔。
// 使用：全局补电独立候选；边界：静态合法域来自原精确索引，选择必须保护未覆盖消费者，不降低三维覆盖、塔距、净空和最终终检。

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// unitPowerStorage 职责：复用同一批预置单元内的临时存储，消除每个单元重新扩容和重建相同偏移表。
// 使用：仅由 reserveDenseUnitPower 串行持有。边界：前一单元已提交并放弃求解器后才能复用，不携带任何可行性结论。
type unitPowerStorage struct {
	// offsets 是精确半径下的固定偏移表，调用者只读遍历。
	radius  float64
	offsets []vector
	// choices 和 boxes 按各自的静态检查结果重新填入，每次借用前重置长度。
	choices []connectedPowerChoice
	boxes   []placement.Box
	// values、members 和 counts 分别保存正向覆盖、反向成员和本轮计数，重新计数前归零。
	values, members, counts []int
	// pages 独立存储尚有使用者的互斥区间，按页号串行分配，不覆盖前一个塔位。
	pages [][]int
	used  int
}

// conflictPage 职责：为一批塔位分配独占的互斥编号页。使用：当前页不够时按序借用。
// 边界：同一求解期间每页只能借出一次，单个区间超过一页时仍由 append 正常扩容。
func (u *unitPowerStorage) conflictPage(capacity int) []int {
	if u == nil {
		return make([]int, 0, capacity)
	}
	if u.used == len(u.pages) {
		u.pages = append(u.pages, nil)
	}
	i := u.used
	u.used++
	u.pages[i] = slices.Grow(u.pages[i][:0], capacity)
	return u.pages[i]
}

// offsetsFor 职责：返回当前精确半径的固定采样次序。使用：调用方只读遍历。边界：不缓存真实塔位，切换半径即重建。
func (u *unitPowerStorage) offsetsFor(radius float64) []vector {
	if u == nil {
		return connectedPowerCandidateOffsets(radius)
	}
	if u.offsets == nil || u.radius != radius {
		u.radius, u.offsets = radius, connectedPowerCandidateOffsets(radius)
	}
	return u.offsets
}

// connectedPowerDomain 职责：保存一个独立耗电中心的静态合法域及当前可用数；使用：最小剩余域选择和前向检查；边界：covered 只来自真正选中塔的三维覆盖，不能把可选塔当已供电。
type connectedPowerDomain struct {
	consumer  connectedPowerConsumer
	values    []int
	remaining int
	covered   int
}

// connectedPowerChoice 职责：保存一个静态合法塔位、共享消费者及与其它塔位的互斥关系；使用：可逆域更新；边界：缓存只依赖固定几何，blocked 随试探撤回而精确恢复。
type connectedPowerChoice struct {
	point     vector
	world     placement.Vector
	boxes     []placement.Box
	low, high placement.Vector
	// domains同时表达真实三维覆盖和合法域归属，静态共享后不再重复计算。
	domains []int
	// discoveredBy 职责：记录最近一次静态域采样的消费者序号加一；使用：消除同一域中重合采样；边界：只用于细化前的去重，不决定真实覆盖。
	discoveredBy int
	conflicts    []int
	prepared     bool
	blocked      int
}

// connectedPowerSolver 职责：协调空间索引、共享覆盖、前向检查与有限回溯；使用：一次独立候选；边界：搜索成功前不向 builder 添加实体，失败或预算耗尽不留下部分电塔。
type connectedPowerSolver struct {
	index       *connectedPowerIndex
	domains     []connectedPowerDomain
	choices     []connectedPowerChoice
	choiceCells map[[2]int][]int
	// conflictGrid 按原 x、y、登记次序保存互斥宽相位的塔位编号，跨度过大时改用稀疏表。
	conflictGrid  *denseStaticBuckets
	conflictCells map[[2]int][]int
	// conflictSpace 仅保留当前求解器已分配页中未使用的尾部，不覆盖已交给各塔位的区间。
	conflictSpace  []int
	conflictRadius float64
	// conflictPlane 记录两个展开最充分的世界轴及对应的保守检索半径，只用于互斥候选宽相位。
	conflictPlane  powerConflictPlane
	spacingSquared float64
	selected       []int
	losses         []int
	lossEpoch      []int
	coverEpoch     []int
	epoch          int
	nodes          int
	evaluations    int
	forwardRejects int
	backtracks     int
}

// solveConnectedPower 职责：建立完整有限合法域并提交通过前向约束的共享塔组；使用：全局紧凑候选；边界：已有塔可覆盖的消费者不再造塔，求解后仍用原索引逐塔复核并登记。
func (b *builder) solveConnectedPower(index *connectedPowerIndex, consumers []connectedPowerConsumer, offsets []vector) error {
	var solver *connectedPowerSolver
	var err error
	preference := preferredLabTowerConsumers(index, consumers)
	if preference != nil {
		solver, err = findConnectedPower(index, preference, offsets)
		var failure *blueprint.Error
		if err != nil && (!errors.As(err, &failure) || failure.Code != "GEN_E_POWER_COVERAGE") {
			return err
		}
	}
	preservedLabTowerPlacement := solver != nil
	if solver == nil {
		solver, err = findConnectedPower(index, consumers, offsets)
		if err != nil {
			return err
		}
	}
	for _, number := range solver.selected {
		if err := b.checkGeneration("直连约束电塔提交"); err != nil {
			return err
		}
		point := solver.choices[number].point
		if point.z != 0 {
			return &blueprint.Error{Code: "GEN_E_POWER_COVERAGE", Message: "全局供电求解包含非地面感应塔候选"}
		}
		available, err := index.available(point)
		if err != nil {
			return err
		}
		if !available {
			return &blueprint.Error{Code: "GEN_E_POWER_COVERAGE", Message: "全局供电约束塔组未通过原精确占位索引的提交复核"}
		}
		pole := b.make(2201, point.x, point.y, point.z)
		if err := index.add(pole); err != nil {
			return err
		}
	}
	if b.logistics != nil {
		b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "connected-global-power-constraints", Status: "passed", Message: fmt.Sprintf("%d个独立耗电中心在%d个静态合法塔位中联合选择%d根感应塔；%d次前向拒绝、%d次回溯，保持三维覆盖、原电塔间距和全局净空，最终球面规则另行完整审计", len(solver.domains), len(solver.choices), len(solver.selected), solver.forwardRejects, solver.backtracks)})
		if preservedLabTowerPlacement {
			b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "lab-tower-placement-preference", Status: "passed", Message: "优先保留能兼顾研究站各层实体位置的合法塔位，实际接电仍按逐层追链所得底座复核"})
		}
	}
	return nil
}

// preferredLabTowerConsumers 职责：为以实体高度参与过塔位选择的自演化研究站恢复原排序偏好；使用：在真实底座候选前尝试兼顾低层空间的塔组；边界：整个候选无法兼顾高度时直接使用底座，底层本身始终参与两种搜索。
func preferredLabTowerConsumers(index *connectedPowerIndex, consumers []connectedPowerConsumer) []connectedPowerConsumer {
	var preferred []connectedPowerConsumer
	for i, consumer := range consumers {
		entity := consumer.entity
		if entity.record.ItemID != 2902 || entity.a == consumer.center {
			continue
		}
		atHeight, err := index.world(entity.a)
		if err != nil {
			return nil
		}
		// 锚定同一地表点，径向高差已超半径时任何地面塔都无法兼顾该高度。
		delta := atHeight.Sub(consumer.world)
		radius := index.coverRadius - 1e-4
		if delta.Dot(delta) > radius*radius {
			return nil
		}
		if preferred == nil {
			preferred = append([]connectedPowerConsumer(nil), consumers...)
		}
		preferred[i].center, preferred[i].world = entity.a, atHeight
	}
	return preferred
}

// findConnectedPower 职责：在固定索引上搜索一套候选塔组；使用：物理塔位偏好与实际覆盖共享；边界：只查询静态占位，不添加实体。
func findConnectedPower(index *connectedPowerIndex, consumers []connectedPowerConsumer, offsets []vector) (*connectedPowerSolver, error) {
	if plan := directRailPlanFrom(index.ctx); plan != nil && index.units == nil && len(consumers) > 0 {
		// 初试只枚举双面排外缘中线的塔位。全部消费者照常参与覆盖、净距和约束求解。
		points := []vector{{y: -plan.poleOffset}, {y: plan.poleOffset}}
		probe, err := connectedPowerDomains(index, consumers, points, true)
		if err == nil {
			var complete bool
			complete, err = probe.search()
			if err == nil && complete {
				return probe, nil
			}
		}
		var cause *blueprint.Error
		if err != nil && (!errors.As(err, &cause) || cause.Code != "GEN_E_POWER_COVERAGE") {
			return nil, err
		}
		// 排间缝无法供全场时保留完整采样与搜索，临时塔位尚未写入实体或占位索引。
	}
	solver, err := newConnectedPowerSolver(index, consumers, offsets)
	if err != nil {
		return nil, err
	}
	complete, err := solver.search()
	if err != nil {
		return nil, err
	}
	if !complete {
		return nil, &blueprint.Error{Code: "GEN_E_POWER_COVERAGE", Message: fmt.Sprintf("全局供电有限约束求解无解：%d个独立耗电中心、%d个静态合法塔位、%d次分支、%d次前向拒绝、%d次回溯；原覆盖、电塔间距与全局净空均保持", len(solver.domains), len(solver.choices), solver.nodes, solver.forwardRejects, solver.backtracks)}
	}
	return solver, nil
}

// newConnectedPowerSolver 职责：以固定几何一次性枚举有限合法域并合并相同耗电中心；使用：搜索前；边界：不截断稀少消费者的合法塔位，不在动态试探中污染静态拒绝缓存。
func newConnectedPowerSolver(index *connectedPowerIndex, consumers []connectedPowerConsumer, offsets []vector) (*connectedPowerSolver, error) {
	return connectedPowerDomains(index, consumers, offsets, false)
}

// connectedPowerDomains 职责：按指定采样方式建立完整耗电域。使用：全域求解或独立机排的间隙首试。
// 边界：间隙首试只改变地面候选来源，全部实际耗电中心仍经共享阶段逐个验算；无解时回退全域。
func connectedPowerDomains(index *connectedPowerIndex, consumers []connectedPowerConsumer, offsets []vector, railGaps bool) (*connectedPowerSolver, error) {
	minimumSpacing := math.Sqrt(float64(surfacePowerDistanceLimit(2201, 2201))) + 1e-4
	solver := &connectedPowerSolver{index: index, choiceCells: map[[2]int][]int{}, conflictRadius: minimumSpacing, spacingSquared: minimumSpacing * minimumSpacing}
	// 只预留首批容量。不同消费者共享塔位时照常按实际几何增减，不限定枚举域。
	reserve := 16 * min(len(consumers), 256)
	if u := index.units; u != nil {
		// 解除上一批盒与邻接表的所有引用。每次 add 仍会生成新的完整塔位。
		clear(u.choices)
		solver.choices = slices.Grow(u.choices[:0], reserve)
		u.choices, u.boxes, u.used = nil, u.boxes[:0], 0
	} else {
		solver.choices = make([]connectedPowerChoice, 0, reserve)
	}
	solver.domains = make([]connectedPowerDomain, 0, len(consumers))
	centers := make(map[placement.Vector]bool, len(consumers))
	positions := newPowerPointIndex(consumers, offsets)
	coverLimit := (index.coverRadius - 1e-4) * (index.coverRadius - 1e-4)
	for _, consumer := range consumers {
		if err := index.builder.checkGeneration("直连约束静态合法域"); err != nil {
			return nil, err
		}
		if centers[consumer.world] || index.coveredWorld(consumer.world) {
			continue
		}
		centers[consumer.world] = true
		domain := connectedPowerDomain{consumer: consumer}
		if railGaps && consumer.entity.record.RecipeID == 0 {
			// 分拣器不生成排间塔位，但它自己的耗电域仍须被合法候选覆盖。
			solver.domains = append(solver.domains, domain)
			continue
		}
		domainSerial := len(solver.domains) + 1
		// 所有消费者共用同一半格格网，避免以各自小数中心重复生成大量相邻塔位。
		origin := vector{math.Round(consumer.center.x*2) / 2, math.Round(consumer.center.y*2) / 2, 0}
		if railGaps {
			origin = vector{consumer.center.x, consumer.center.y, 0}
		}
		add := func(point vector) error {
			if point.z != 0 {
				return nil
			}
			number, exists := positions.lookup(point)
			if exists {
				// 负号只记录固定几何的拒绝，不能跨消费者缓存单次覆盖不足。
				if number < 0 {
					return nil
				}
				// 已登记塔位在固定区域内，用同一个世界点和三维阈值核对当前域。
				delta := solver.choices[number].world.Sub(consumer.world)
				if !(delta.Dot(delta) <= coverLimit) {
					return nil
				}
			} else {
				if index.rejected[point] || !index.insideArea(point) {
					positions.store(point, -1)
					return nil
				}
				w, err := index.projectPowerPoint(point)
				if err != nil {
					return err
				}
				delta := w.Sub(consumer.world)
				if !(delta.Dot(delta) <= coverLimit) {
					return nil
				}
				var choice connectedPowerChoice
				available, err := index.checkPoleShape(point, w, &choice)
				if err != nil {
					return err
				}
				if !available {
					positions.store(point, -1)
					return nil
				}
				number = len(solver.choices)
				positions.store(point, number)
				world := choice.world
				solver.choices = append(solver.choices, choice)
				key := connectedPowerCell(world[0], world[2])
				solver.choiceCells[key] = append(solver.choiceCells[key], number)
			}
			if solver.choices[number].discoveredBy != domainSerial {
				solver.choices[number].discoveredBy = domainSerial
				// 细化前只需要域内去重数量。实际覆盖成员由共享阶段按原桶序统一登记。
				domain.remaining++
			}
			return nil
		}
		for offsetNumber, offset := range offsets {
			if offsetNumber%64 == 0 && index.ctx.Err() != nil {
				return nil, &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "全局供电合法域枚举已取消或超时"}
			}
			point := vector{origin.x + offset.x, origin.y + offset.y, offset.z}
			if err := add(point); err != nil {
				return nil, err
			}
		}
		if !railGaps && domain.remaining < 8 && (!index.encoding.planar || usesStripBoard(index.ctx)) {
			// 球面补偿后的窄缝可能位于任意小数坐标。先保留共享格网，仍稀缺时再沿真实耗电中心的相对格网采样。
			// 后者恢复原始局部几何的平移相位；所有候选继续通过同一个米制覆盖和原生净空检查。
			limit := int(math.Ceil(index.coverRadius / planarGridLength * 4))
			for phase, center := range []vector{origin, {consumer.center.x, consumer.center.y, 0}} {
				if domain.remaining >= 8 {
					break
				}
				for x := -limit; x <= limit; x++ {
					if index.ctx.Err() != nil {
						return nil, &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "球面补电窄缝细化已取消或超时"}
					}
					for y := -limit; y <= limit; y++ {
						if phase == 0 && x%2 == 0 && y%2 == 0 {
							continue
						}
						point := vector{center.x + float64(x)/4, center.y + float64(y)/4, 0}
						if err := add(point); err != nil {
							return nil, err
						}
					}
				}
			}
		}
		solver.domains = append(solver.domains, domain)
	}
	if u := index.units; u != nil {
		u.choices = solver.choices
	}
	if err := solver.shareGroundChoices(); err != nil {
		return nil, err
	}
	for _, domain := range solver.domains {
		if domain.remaining == 0 {
			consumer := domain.consumer
			return nil, &blueprint.Error{Code: "GEN_E_POWER_COVERAGE", Message: fmt.Sprintf("建筑 %d（物品 %d，产线 %d）的球面耗电中心(%.2f,%.2f,%.2f)在固定单区内没有满足真实球面覆盖、碰撞和塔距的地面候选塔位", consumer.number, consumer.entity.record.ItemID, consumer.entity.owner, consumer.center.x, consumer.center.y, consumer.center.z)}
		}
	}
	solver.chooseConflictPlane()
	solver.indexPowerConflicts()
	solver.losses, solver.lossEpoch, solver.coverEpoch = make([]int, len(solver.domains)), make([]int, len(solver.domains)), make([]int, len(solver.domains))
	return solver, nil
}

// shareGroundChoices 职责：把全局合法地面塔位纳入其实际覆盖的全部消费者域；使用：静态枚举结束、前向检查之前；边界：只共享已有且几何合法的点，不能把各中心不同采样相位遗漏的点误判为不可用。
// 逻辑流：按去重采样量预留正向表，重算每个域的真实覆盖并统计反向长度，最后按域号升序填入反向表。
func (solver *connectedPowerSolver) shareGroundChoices() error {
	reserve := 0
	for i := range solver.domains {
		reserve += solver.domains[i].remaining
	}
	var values, domains, counts []int
	if u := solver.index.units; u != nil {
		values = slices.Grow(u.values[:0], reserve)
		counts = slices.Grow(u.counts[:0], len(solver.choices))[:len(solver.choices)]
		clear(counts)
	} else {
		values = make([]int, 0, reserve)
		counts = make([]int, len(solver.choices))
	}
	limitSquared := (solver.index.coverRadius - 1e-4) * (solver.index.coverRadius - 1e-4)
	for domainNumber := range solver.domains {
		if err := solver.index.builder.checkGeneration("直连地面塔位共享覆盖"); err != nil {
			return err
		}
		domain := &solver.domains[domainNumber]
		start := len(values)
		world := domain.consumer.world
		minimum := connectedPowerCell(world[0]-solver.index.coverRadius, world[2]-solver.index.coverRadius)
		maximum := connectedPowerCell(world[0]+solver.index.coverRadius, world[2]+solver.index.coverRadius)
		for x := minimum[0]; x <= maximum[0]; x++ {
			for y := minimum[1]; y <= maximum[1]; y++ {
				for _, number := range solver.choiceCells[[2]int{x, y}] {
					delta := solver.choices[number].world.Sub(world)
					if delta.Dot(delta) <= limitSquared {
						values = append(values, number)
						counts[number]++
					}
				}
			}
		}
		domain.remaining = len(values) - start
	}
	if u := solver.index.units; u != nil {
		domains = slices.Grow(u.members[:0], len(values))[:len(values)]
		u.values, u.members, u.counts = values, domains, counts
	} else {
		domains = make([]int, len(values))
	}
	for number, count := range counts {
		solver.choices[number].domains = domains[:0:count]
		domains = domains[count:]
	}
	for i := range solver.domains {
		domain := &solver.domains[i]
		domain.values = values[:domain.remaining:domain.remaining]
		values = values[domain.remaining:]
		for _, number := range domain.values {
			choice := &solver.choices[number]
			choice.domains = append(choice.domains, i)
		}
	}
	return nil
}

// prepare 职责：只为实际考虑的塔位建立附近互斥和共享三维覆盖；使用：候选评分和试探；边界：空间桶只缩小查询范围，最终判定保留精确距离和实际盒重叠。
func (solver *connectedPowerSolver) prepare(number int) error {
	if solver.choices[number].prepared {
		return nil
	}
	choice := &solver.choices[number]
	world := choice.world
	x0, y0, rx, ry := solver.conflictWindow(world)
	minimum := connectedPowerObstacleCell(x0-rx, y0-ry)
	maximum := connectedPowerObstacleCell(x0+rx, y0+ry)
	// 暂存页仅用于本候选。页尾不足时另取一页，单个高密度域仍允许按实际规模增长。
	if cap(solver.conflictSpace) < 32 {
		solver.conflictSpace = solver.index.units.conflictPage(32 * min(64, len(solver.choices)))
	}
	conflicts := solver.conflictSpace
	grid := solver.conflictGrid
	if grid != nil {
		minimum[0] = max(minimum[0], grid.low[0])
		minimum[1] = max(minimum[1], grid.low[1])
		maximum[0] = min(maximum[0], grid.low[0]+grid.size[0]-1)
		maximum[1] = min(maximum[1], grid.low[1]+grid.size[1]-1)
	}
	for x := minimum[0]; x <= maximum[0]; x++ {
		for y := minimum[1]; y <= maximum[1]; y++ {
			var ids []int
			if grid != nil {
				// 同一 x 的连续 y 桶按原序合并读出，避免逐桶查找。
				lo := grid.key([3]int{x, y})
				hi := lo + maximum[1] - y + 1
				ids = grid.numbers[grid.offsets[lo]:grid.offsets[hi]]
				y = maximum[1]
			} else {
				ids = solver.conflictCells[[2]int{x, y}]
			}
			for _, other := range ids {
				if connectedPowerChoicesConflict(choice, &solver.choices[other], solver.spacingSquared) {
					conflicts = append(conflicts, other)
				}
			}
		}
	}
	choice.conflicts = conflicts[:len(conflicts):len(conflicts)]
	solver.conflictSpace = conflicts[len(conflicts):]
	solver.choices[number].prepared = true
	return solver.index.builder.checkGeneration("直连约束局部互斥登记")
}

// connectedPowerChoicesConflict 职责：按原电塔间距及预排盒判断两个塔位能否共同选中；使用：互斥图局部窄相位；边界：地面塔不降低三维距离阈值，预排净空仍作用于真实盒。
func connectedPowerChoicesConflict(left, right *connectedPowerChoice, spacingSquared float64) bool {
	dx, dy, dz := left.world[0]-right.world[0], left.world[1]-right.world[1], left.world[2]-right.world[2]
	if dx*dx+dy*dy+dz*dz < spacingSquared {
		return true
	}
	return connectedPowerBoxesOverlap(left, right)
}

// connectedPowerBoxesOverlap 职责：用原轴向外包及精确盒检验塔位。使用：间距合规后继续判定互斥。边界：保持接触误差和所有盒对的窄相位。
func connectedPowerBoxesOverlap(left, right *connectedPowerChoice) bool {
	if left.high[0]+1e-8 < right.low[0] || right.high[0]+1e-8 < left.low[0] ||
		left.high[2]+1e-8 < right.low[2] || right.high[2]+1e-8 < left.low[2] ||
		left.high[1]+1e-8 < right.low[1] || right.high[1]+1e-8 < left.low[1] {
		return false
	}
	for _, leftBox := range left.boxes {
		for _, rightBox := range right.boxes {
			if leftBox.Overlaps(rightBox) {
				return true
			}
		}
	}
	return false
}

// score 职责：拒绝将任何未覆盖域清空的塔位并优先选择共享稀缺覆盖；使用：确定性分支排序；边界：只读取动态计数，试探评分不会污染当前可用域。
func (solver *connectedPowerSolver) score(number, uncovered int) (int64, bool, error) {
	solver.evaluations++
	if solver.evaluations > 500000 {
		return 0, false, &blueprint.Error{Code: "GEN_E_POWER_COVERAGE", Message: "全局供电约束候选评分达到500000次有限预算，保留原规则并回退其它布局候选"}
	}
	solver.epoch++
	epoch := solver.epoch
	var benefit, penalty int64
	for _, domainNumber := range solver.choices[number].domains {
		solver.coverEpoch[domainNumber] = epoch
		domain := &solver.domains[domainNumber]
		if domain.covered == 0 {
			benefit += 1000000/int64(domain.remaining+4) + 1000
			uncovered--
		}
	}
	// 当前塔已覆盖全部未覆盖域时，评分中的前向损失必定为零。实际试探前仍登记全量互斥关系。
	if uncovered == 0 {
		return benefit, true, solver.index.builder.checkGeneration("直连约束局部互斥登记")
	}
	if err := solver.prepare(number); err != nil {
		return 0, false, err
	}
	for _, conflict := range solver.choices[number].conflicts {
		if solver.choices[conflict].blocked != 0 {
			continue
		}
		for _, domainNumber := range solver.choices[conflict].domains {
			domain := &solver.domains[domainNumber]
			if domain.covered != 0 || solver.coverEpoch[domainNumber] == epoch {
				continue
			}
			if solver.lossEpoch[domainNumber] != epoch {
				solver.lossEpoch[domainNumber], solver.losses[domainNumber] = epoch, 0
			}
			solver.losses[domainNumber]++
			if solver.losses[domainNumber] >= domain.remaining {
				solver.forwardRejects++
				return 0, false, nil
			}
			penalty += 10000 / int64(domain.remaining+1)
		}
	}
	return benefit - penalty, true, nil
}

// apply 职责：可逆更新塔位互斥和真实覆盖计数；使用：深度优先试探及回退；边界：仅零到非零的阻塞转换改变域容量，多个已选塔共同阻塞时不能过早恢复。
func (solver *connectedPowerSolver) apply(number, direction int) {
	for _, domain := range solver.choices[number].domains {
		solver.domains[domain].covered += direction
	}
	for _, conflict := range solver.choices[number].conflicts {
		choice := &solver.choices[conflict]
		previous := choice.blocked
		choice.blocked += direction
		if previous == 0 || choice.blocked == 0 {
			for _, domain := range choice.domains {
				solver.domains[domain].remaining -= direction
			}
		}
	}
}

// search 职责：先解决最稀缺未覆盖域并在必要时有限回溯；使用：全局塔组构造；边界：搜索节点与每层优先分支受任务配置约束，失败交回独立布局候选而不放松规则。
func (solver *connectedPowerSolver) search() (bool, error) {
	if err := solver.index.builder.checkGeneration("直连约束前向搜索"); err != nil {
		return false, err
	}
	solver.nodes++
	budget := solver.index.builder.policy.search
	if solver.nodes > budget.PowerSearchNodes {
		return false, &blueprint.Error{Code: "GEN_E_POWER_COVERAGE", Message: fmt.Sprintf("全局供电搜索达到 %d 个节点的预算，尝试其它布局候选", budget.PowerSearchNodes)}
	}
	target := -1
	uncovered := 0
	for number := range solver.domains {
		domain := &solver.domains[number]
		if domain.covered != 0 {
			continue
		}
		uncovered++
		if domain.remaining == 0 {
			return false, nil
		}
		if target < 0 || domain.remaining < solver.domains[target].remaining {
			target = number
		}
	}
	if target < 0 {
		return true, nil
	}
	type rankedChoice struct {
		number int
		score  int64
	}
	options := make([]rankedChoice, 0, solver.domains[target].remaining)
	for _, number := range solver.domains[target].values {
		if solver.choices[number].blocked != 0 {
			continue
		}
		score, safe, err := solver.score(number, uncovered)
		if err != nil {
			return false, err
		}
		if safe {
			options = append(options, rankedChoice{number, score})
		}
	}
	sort.SliceStable(options, func(i, j int) bool { return options[i].score > options[j].score })
	if len(options) > budget.PowerSearchBranches {
		options = options[:budget.PowerSearchBranches]
	}
	for _, option := range options {
		if err := solver.prepare(option.number); err != nil {
			return false, err
		}
		solver.apply(option.number, 1)
		solver.selected = append(solver.selected, option.number)
		complete, err := solver.search()
		if complete {
			return true, nil
		}
		solver.selected = solver.selected[:len(solver.selected)-1]
		solver.apply(option.number, -1)
		solver.backtracks++
		if err != nil {
			return false, err
		}
	}
	return false, nil
}
