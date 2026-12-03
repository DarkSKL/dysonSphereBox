package planet

// 文件职责：复用同一存档的实际采矿前缀；使用：矿源预检与整星复核；边界：任一选址条件或前序施工改变后重新搜索。

import (
	"context"
	"slices"
	"sync"

	"DysonSphereBox/helper/industryplan"
)

// miningHistoryKey 按星球和接驳距离方案分别保留最近一次真实矿机序列。
type miningHistoryKey struct {
	planet         int64
	nearMineTowers bool
	reverseHeading bool
}

// miningHistory 职责：持有冻结的占用及采矿结果；使用：同星同塔距的下一轮采集；边界：保留最近一次前缀。
type miningHistory struct {
	snapshot, foundation string
	tick                 int64
	belt                 int
	warpers, largeMiner  bool // 大矿机使本轮所有矿种使用更宽的邻域索引。
	points               []veinPoint
	obstacles, minerals  []Obstacle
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
	choice  miningChoice
	objects []Object // 固矿搜索耗尽时为空，且该记录位于前缀末尾。
	ids     []int
	rate    float64
	owners  uint8 // 细网格可能在共采后备中找到独占点，不能按覆盖数推断搜索阶段。
}

type miningReplay struct {
	cache    *sync.Map
	key      miningHistoryKey
	previous []miningStep
	current  miningHistory
}

// beginMiningReplay 只在相同存档、星球、科技选项和初始占用下复用。矿区在本轮第一批施工；
// 后续矿机还必须逐步匹配同一前缀，确保已占矿点、避让体及连接编号相同。
func beginMiningReplay(ctx context.Context, req *Request, input ProductionRequest, points []veinPoint) *miningReplay {
	cache, _ := ctx.Value(templateCacheKey{}).(*sync.Map)
	if cache == nil || input.Resources.SHA256 == "" || len(req.Objects) != 0 || len(input.Plan.Mines) == 0 {
		return nil
	}
	r := &miningReplay{cache: cache, key: miningHistoryKey{planet: req.PlanetID, nearMineTowers: input.Options.nearMineTowers, reverseHeading: input.Options.reverseMineHeading}}
	r.current = miningHistory{snapshot: input.Resources.SHA256, foundation: req.Foundation, tick: input.Resources.Tick,
		belt: input.Options.Setting.BeltLv, warpers: input.Options.Setting.RequestStationWarpers,
		largeMiner: slices.ContainsFunc(input.Plan.Mines, func(m industryplan.Mine) bool { return m.FacilityID == 2316 })}
	if v, ok := cache.Load(r.key); ok {
		old := v.(miningHistory)
		if old.snapshot == r.current.snapshot && old.tick == r.current.tick && old.foundation == r.current.foundation &&
			old.belt == r.current.belt && old.warpers == r.current.warpers && old.largeMiner == r.current.largeMiner &&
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

// copyMineObjects 隔离可变的蓝图参数；后续物流分组、功率和仓储设置可能会修改建筑副本。
func copyMineObjects(objects []Object) []Object {
	copied := slices.Clone(objects)
	for i := range copied {
		b := &copied[i].Building
		b.Parameters = slices.Clone(b.Parameters)
		b.RawTail = slices.Clone(b.RawTail)
	}
	return copied
}

// restore 职责：回放已核验的一步并同步共采阶段；使用：选址前；边界：首个合同差异后不再复用本轮历史。
func (r *miningReplay) restore(choice miningChoice, owners *uint8) ([]Object, []int, float64, bool) {
	if r == nil || len(r.previous) == 0 {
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
	return copyMineObjects(step.objects), step.ids, step.rate, true
}

// remember 职责：记录一步的实际几何和共采阶段；使用：首次查完落点后；边界：不保存调用方可改写的参数切片。
func (r *miningReplay) remember(choice miningChoice, objects []Object, ids []int, rate float64, owners uint8) {
	if r != nil {
		r.current.steps = append(r.current.steps, miningStep{choice, copyMineObjects(objects), slices.Clone(ids), rate, owners})
	}
}

func (r *miningReplay) finish() {
	if r != nil && len(r.current.steps) != 0 {
		r.cache.Store(r.key, r.current)
	}
}
