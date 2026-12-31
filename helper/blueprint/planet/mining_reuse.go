package planet

// 文件职责：复用同一存档的实际采矿前缀；使用：矿源预检与整星复核；边界：任一选址条件或前序施工改变后重新搜索。

import (
	"context"
	"math"
	"slices"
	"sync"
)

// miningHistoryKey 按星球、塔距和采样次序分别保留最近一次真实矿机序列。
type miningHistoryKey struct {
	naturalMinePads bool
	planet          int64
	nearMineTowers  bool
	retryProjection bool // 正常位姿与本星守边重试不能共用缓存。
	reverseHeading  bool
	multiBelt       bool
	packingOrder    uint8
}

// miningPackingOrder 区分常规、粗格优先、细格优先和反种子等有限策略。
// 矿种仍由回执中的完整 minePacking 校验，不为每种矿额外积累历史。
func miningPackingOrder(p minePacking) uint8 {
	if p.item <= 0 {
		return 0
	}
	order := uint8(1)
	if p.fineFirst {
		order |= 2
	}
	if p.reverseSeeds {
		order |= 4
	}
	if p.refineEdges {
		order |= 8
	}
	return order
}

// miningHistory 职责：持有冻结的占用及采矿结果；使用：同星同塔距的下一轮采集；边界：保留最近一次前缀。
type miningHistory struct {
	snapshot, foundation string
	tick                 int64
	belt                 int
	warpers, largeMiner  bool // 大矿机使本轮所有矿种使用更宽的邻域索引。
	packing              minePacking
	points               []veinPoint
	obstacles, minerals  []Obstacle
	liquid               liquidShoreKey
	liquidSource         string
	steps                []miningStep
}

// miningChoice 职责：保存矿机和接驳带的选址条件；使用：逐步核对上一轮施工；边界：换矿种位置、机型或速率门槛须重算。
type miningChoice struct {
	mineIndex, item, facility int
	speed, setting, remaining float64
	exporting                 bool
}

// miningStep 职责：保存单步选址或耗尽结果；使用：顺序回放；边界：建筑参数在交给候选前克隆。
type miningStep struct {
	choice            miningChoice
	frozenMineObjects // 固矿搜索耗尽时为空，且该记录位于前缀末尾。
	ids               []int
	rate              float64
	owners            uint8 // 细网格可能在共采后备中找到独占点，不能按覆盖数推断搜索阶段。
	shore             liquidSiteCursor
}

type miningReplay struct {
	cache    *sync.Map
	key      miningHistoryKey
	previous []miningStep
	current  miningHistory
	stopped  bool
}

// beginMiningReplay 只在相同存档、星球、科技选项和初始占用下复用。矿区在本轮第一批施工；
// 后续矿机还必须逐步匹配同一前缀，确保已占矿点、避让体及连接编号相同。
func beginMiningReplay(ctx context.Context, req *Request, input ProductionRequest, points []veinPoint) *miningReplay {
	cache, _ := ctx.Value(templateCacheKey{}).(*sync.Map)
	if cache == nil || input.Resources.SHA256 == "" || len(req.Objects) != 0 || len(input.Plan.Mines) == 0 {
		return nil
	}
	large := hasLargeMining(input.Plan.Mines)
	r := &miningReplay{cache: cache, key: miningHistoryKey{naturalMinePads: input.Options.naturalMinePads, planet: req.PlanetID, nearMineTowers: input.Options.nearMineTowers, retryProjection: input.Options.retrySolidMineProjection,
		reverseHeading: input.Options.reverseMineHeading, multiBelt: input.Options.multiBeltMining && large, packingOrder: miningPackingOrder(input.Options.minePacking)}}
	r.current = miningHistory{snapshot: input.Resources.SHA256, foundation: req.Foundation, tick: input.Resources.Tick,
		belt: input.Options.Setting.BeltLv, warpers: input.Options.Setting.RequestStationWarpers,
		largeMiner: large, packing: input.Options.minePacking}
	terrain := input.Resources.Terrain
	if req.wet != nil && req.pumpSite != nil && terrain.WaterItemID != nil && terrain.WaterHeight != nil && len(terrain.HeightCentimeters) > 0 {
		r.current.liquid = liquidShoreKey{planet: req.PlanetID, item: *terrain.WaterItemID, level: math.Float64bits(*terrain.WaterHeight),
			precision: terrain.HeightPrecision, heightLen: len(terrain.HeightCentimeters), modLen: len(terrain.ModData), heights: &terrain.HeightCentimeters[0]}
		if len(terrain.ModData) > 0 {
			r.current.liquid.modifications = &terrain.ModData[0]
		}
		r.current.liquidSource = terrain.HeightSource
	}
	if v, ok := cache.Load(r.key); ok {
		old := v.(miningHistory)
		if old.snapshot == r.current.snapshot && old.tick == r.current.tick && old.foundation == r.current.foundation &&
			old.belt == r.current.belt && old.warpers == r.current.warpers && old.largeMiner == r.current.largeMiner && old.packing == r.current.packing &&
			old.liquid == r.current.liquid && old.liquidSource == r.current.liquidSource &&
			slices.Equal(old.points, points) && slices.EqualFunc(old.obstacles, req.Obstacles, sameSavedObstacle) && slices.Equal(old.minerals, req.minerals) {
			r.current.points, r.current.obstacles, r.current.minerals = old.points, old.obstacles, old.minerals
			r.previous = old.steps
			return r
		}
	}
	r.current.points = slices.Clone(points)
	r.current.obstacles = slices.Clone(req.Obstacles)
	r.current.minerals = slices.Clone(req.minerals)
	return r
}

// frozenMineObjects 职责：保存矿路实体和前两台设施的参数原长；使用：采矿历史与整星凭证共享冻结格式。
// 边界：只读实体可直接核对几何、编号和端口，施工前须还原参数或按新合同重建直属塔。
type frozenMineObjects struct {
	objects []Object
	lengths [2]int // 采集设施和直属塔分别记录原长，短表不补成标准表。
}

// freezeMineObjects 职责：独立保存矿路并省去矿机和塔参数表尾的连续零；使用：写入只读缓存。
// 边界：完整保留从第 192 项开始的 12 组端口和其后的所有非零值，短表和输送带照原样复制。
func freezeMineObjects(objects []Object) frozenMineObjects {
	frozen := frozenMineObjects{objects: slices.Clone(objects)}
	for i := range frozen.objects {
		b := &frozen.objects[i].Building
		if i < len(frozen.lengths) {
			n := len(b.Parameters)
			frozen.lengths[i] = n
			for n > 192+12*4 && b.Parameters[n-1] == 0 {
				n--
			}
			b.Parameters = b.Parameters[:n]
		}
		b.Parameters = slices.Clone(b.Parameters)
		b.RawTail = slices.Clone(b.RawTail)
	}
	return frozen
}

// cloneParameters 职责：恢复完整的可写参数；使用：历史回放及凭证重编；边界：未裁剪的表也要隔离，保留 nil 和空表的区别。
func (frozen frozenMineObjects) cloneParameters(i int) []int32 {
	p := frozen.objects[i].Building.Parameters
	if i >= len(frozen.lengths) || len(p) == frozen.lengths[i] {
		return slices.Clone(p)
	}
	full := make([]int32, frozen.lengths[i])
	copy(full, p)
	return full
}

// thaw 职责：还原整条可写矿路；使用：同策略前缀命中后交给施工；边界：分组、功率和仓储调整不能改写缓存。
func (frozen frozenMineObjects) thaw() []Object {
	copied := slices.Clone(frozen.objects)
	for i := range copied {
		b := &copied[i].Building
		b.Parameters = frozen.cloneParameters(i)
		b.RawTail = slices.Clone(b.RawTail)
	}
	return copied
}

// restore 职责：回放已核验的一步并同步共采阶段；使用：选址前；边界：首个合同差异后不再复用本轮历史。
func (r *miningReplay) restore(choice miningChoice, owners *uint8, shore *liquidSiteCursor) ([]Object, []int, float64, bool) {
	if r == nil || r.stopped {
		return nil, nil, 0, false
	}
	if choice.facility == 2306 && r.current.liquid.heights == nil {
		r.stopped = true // 液面来源不可证明时不缓存该泵或依赖它的后序占位。
		return nil, nil, 0, false
	}
	if len(r.previous) == 0 {
		return nil, nil, 0, false
	}
	step := r.previous[0]
	old := step.choice
	// 需求超过实测速率时复用最早的最大值，也包括遍历后无可接驳落点的零速率。
	// 若旧搜索提前找到足量落点，只能提高门槛至该落点仍足量；降低门槛可能提前选中别处。
	if choice.facility == 2301 || choice.facility == 2316 {
		fullRate := step.rate + 1e-6
		if old.remaining > fullRate && choice.remaining > fullRate ||
			old.remaining <= choice.remaining && choice.remaining <= fullRate {
			old.remaining = choice.remaining
		}
	}
	if old != choice {
		// 从首个差异起，后面的矿机原址、空地及编号都要重新判断。
		r.previous = nil
		return nil, nil, 0, false
	}
	r.previous = r.previous[1:]
	r.current.steps = append(r.current.steps, step)
	*owners = step.owners
	if shore != nil && choice.facility == 2306 {
		*shore = step.shore
	}
	return step.thaw(), slices.Clone(step.ids), step.rate, true
}

// remember 职责：记录一步的实际几何和共采阶段；使用：首次查完落点后；边界：不保存调用方可改写的参数切片。
func (r *miningReplay) remember(choice miningChoice, objects []Object, ids []int, rate float64, owners uint8, shore liquidSiteCursor) {
	if r != nil && !r.stopped {
		r.current.steps = append(r.current.steps, miningStep{choice, freezeMineObjects(objects), slices.Clone(ids), rate, owners, shore})
	}
}

func (r *miningReplay) finish() {
	if r != nil && len(r.current.steps) != 0 {
		r.cache.Store(r.key, r.current)
	}
}
