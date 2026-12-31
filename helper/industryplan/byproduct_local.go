package industryplan

// 文件职责：让完全依赖曲速运入加工副产物的末道工区尝试就近用料。
// 使用：充分开发未能减少工地的建设报价。边界：只提出一次迁移，原报价独立保留至新案实装通过。

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

// byproductConsumerMove 保存一次单块改派。使用：按可省下的净货量选优；边界：不把估算收益作为航线凭证。
type byproductConsumerMove struct {
	from, to int64
	block    string
	gain     float64
}

// pickByproductConsumer 只移动尾块，保留原星已落位的制造前缀；承接星须有自产净余量，且不增加两星的最大制造规模。
// 逻辑流：核对加工品的独立曲速来料 => 扣除本地制造、燃料和交付占用 => 比较迁移前后两端的全部货物流量。
func pickByproductConsumer(ctx context.Context, book Result, full map[int64]bool) byproductConsumerMove {
	var best byproductConsumerMove
	balances := make(map[int64]map[int]float64, len(book.Planets))
	imports := map[resourceSite]float64{}
	for _, r := range book.Routes {
		if r.WarperRatePerMinute > 0 {
			imports[resourceSite{r.ToPlanetID, r.ItemID}] += r.RatePerMinute
		}
	}
	for _, s := range book.Planets {
		if len(s.BlockIDs) != len(s.Plan.Productions) {
			return best
		}
		balances[s.PlanetID] = factoryHostBalance(s)
	}
	for _, s := range book.Planets {
		if ctx.Err() != nil {
			return byproductConsumerMove{}
		}
		if len(s.BlockIDs) < 2 {
			continue
		}
		i := len(s.BlockIDs) - 1
		line := s.Plan.Productions[i]
		flow := map[int]float64{}
		changeFactoryBalance(flow, line)
		for _, product := range book.Plan.ByproductTargets {
			item := product.ItemID
			need := -flow[item]
			in := imports[resourceSite{s.PlanetID, item}]
			deficit := -balances[s.PlanetID][item]
			if !significant(need) || math.Abs(in-need) > quant.FlowTolerance(in, need) ||
				math.Abs(deficit-need) > quant.FlowTolerance(need, deficit) {
				continue
			}
			for _, dst := range book.Planets {
				if full[dst.PlanetID] || dst.Plan.MachineCount+line.MachineCount > s.Plan.MachineCount ||
					balances[dst.PlanetID][item] < need || manufacturingBalance(dst)[item] < need {
					continue
				}
				gain := swapFreightGain(balances[s.PlanetID], balances[dst.PlanetID], flow, nil)
				if gain > best.gain+quant.FlowTolerance(gain, best.gain) {
					best = byproductConsumerMove{s.PlanetID, dst.PlanetID, s.BlockIDs[i], gain}
				}
			}
		}
	}
	return best
}

// keepsLocalSupply 逐类逐货比较持续外供；使用：迁厂重价后择优。边界：启动充电与本地派机另由逐塔核验，不能拿不同货物的节省互抵。
func keepsLocalSupply(before, after []External) bool {
	type supply struct {
		kind string
		item int
	}
	totals := func(rows []External) map[supply]float64 {
		m := map[supply]float64{}
		for _, row := range rows {
			switch row.Kind {
			case "charging-peak", "local-drones":
				continue
			case "grid-power":
				m[supply{row.Kind, row.ItemID}] += row.PowerMW
			default:
				m[supply{row.Kind, row.ItemID}] += row.RatePerMinute
			}
		}
		return m
	}
	prior := totals(before)
	for key, rate := range totals(after) {
		if !finite(rate) || rate > prior[key]+1e-6 {
			return false
		}
	}
	return true
}

// localizeByproductUse 在获选星域内独立重算制造和燃料。使用：物料报价后、绑定实塔前。
// 逻辑流：冻结其余制造块 => 重新闭合燃料 => 按实测缺电逐星补电一次 => 复核同货换线及逐项交付。
// 边界：不放宽仓储、外供及矿区限制，任一退件或取消都不覆盖原分工。
func (seed *developmentSeed) localizeByproductUse(ctx context.Context, world World, prior Result, policy assignment, validate Validator, progress func(Progress)) Result {
	move := pickByproductConsumer(ctx, prior, policy.fullFactories)
	if move.block == "" || ctx.Err() != nil {
		return Result{}
	}
	// 缩域后仍须保留指定交付、仓储和充电端。若有原星域外的引用，直接沿用原案。
	world.Planets = make([]Planet, 0, len(prior.Planets))
	for _, site := range prior.Planets {
		world.Planets = append(world.Planets, seed.planets[site.PlanetID])
	}
	planets, ids, buildable, err := validateWorld(seed.request, world)
	if err != nil || !planets[policy.center].Buildable || validateEnergy(seed.request, planets) != nil {
		return Result{}
	}
	progress(Progress{Phase: "blueprint", PlanetID: move.from, Trace: retainedFactoryMoveTrace(prior, move.from, move.to, move.block)})
	policy.moves = (assignment{}).fixedBlockMoves(prior)
	policy.moves[move.block] = move.to
	policy.verifyFirst, policy.verifyFleetFirst = move.to, false
	policy.dryFactoryHosts, policy.relayoutPower = nil, nil
	ctx = withBatchSourceSurvey(ctx, seed.request, seed.base.MachineCount)
	if BatchSourceSurvey(ctx) {
		policy.surveyedMining, policy.preferredMiningRoutes = surveyedMineRates(prior), miningRoutesAfterSourceSurvey(prior)
	}
	policy.checkedGenerators = maps.Clone(policy.checkedGenerators)
	delete(policy.checkedGenerators, move.from)
	delete(policy.checkedGenerators, move.to)
	ctx = context.WithValue(ctx, stopAfterFirstImprovementFailure{}, true)
	ctx = context.WithValue(ctx, factoryEquipmentKey{}, newFactoryEquipmentCache())
	fuel := fuelQuantifier{request: seed.request.Quant}
	price := func(req Request, option assignment) Result {
		return fuel.evaluateEnergy(ctx, req, seed.base, world, planets, ids, buildable, seed.profile, option, progress)
	}
	// 两份备选各自保管新工地回执和补电记录，原方案只提供合同一致的成功回执。
	check := func(req Request, policy assignment, next Result, checkSite Validator) Result {
		ctx := context.WithValue(ctx, verifiedLayoutsKey{}, map[int64]verifiedLayout{})
		powered := map[int64]bool{}
		for ctx.Err() == nil {
			if (next.Status != "ready" && next.Status != "conditional") || !slices.Equal(ids, worksiteIDs(next)) ||
				!respectsExplicitStorage(seed.request, next) || !compactWorksiteTerms(seed.request, prior, next) {
				return Result{}
			}
			id, err := verifyCandidate(ctx, &next, prior, policy, world, checkSite, progress)
			if err != nil {
				progress(Progress{Phase: "blueprint", PlanetID: id, RepairReason: err.Error(), Trace: repairTrace(err)})
				var load *PowerLoadError
				if ctx.Err() != nil || powered[id] || !errors.As(err, &load) || load.AvailableMW != nil {
					return Result{}
				}
				updated, ok := repairAssignment(policy, next, id, err, planets, buildable)
				if !ok {
					return Result{}
				}
				powered[id] = true
				policy = seedRepairFuel(updated, next, err)
				policy.verifyFirst = id
				next = price(req, policy)
				continue
			}
			if ctx.Err() != nil || !retainsByproductOutput(prior.Plan, next.Plan) || len(next.Actuals) != len(ids) {
				return Result{}
			}
			next.Verified = true
			next.ReconcileExpandedFleet()
			next = seed.reviewWarpRoutes(ctx, world, next, validate, progress)
			oldWarp, _ := freightAndLocalFlow(prior)
			warp, _ := freightAndLocalFlow(next)
			if ctx.Err() != nil || !(warp < oldWarp-1e-6) || !freightNotIncreased(prior, next) || !keepsLocalSupply(prior.External, next.External) {
				return Result{}
			}
			// 只接受比较过的最终航线。后续失败由上层恢复完整原案，不使用未经比较的中间船单。
			next.shipmentBackup = nil
			next.AchievedTargets, next.ByproductProducts = slices.Clone(prior.AchievedTargets), slices.Clone(next.Plan.ByproductTargets)
			next.Development, next.miningSnapshotID, next.ResourcesInspected = prior.Development, prior.miningSnapshotID, prior.ResourcesInspected
			next.Candidates, next.Repairs = prior.Candidates+1, prior.Repairs+len(powered)
			// 物流和分仓说明来自重新结算的合同，不把原来已撤销的航线继续展示给玩家。
			next.Warnings = append(slices.Clone(next.Warnings), prior.Warnings[min(seed.layoutWarnings, len(prior.Warnings)):]...)
			if next.Status == "ready" && len(next.Warnings) > 0 {
				next.Status = "conditional"
			}
			return next
		}
		return Result{}
	}
	original := price(seed.request, policy)
	if ctx.Err() != nil || (original.Status != "ready" && original.Status != "conditional") {
		return Result{}
	}
	if req, moved, ok := move.transferFactoryPlants(seed.request, prior, original, policy); ok {
		// 只有未重新分配的工厂可以先试原施工顺序。失败则仍可按普通迁厂报价独立复核。
		quick := retryUnchangedFactories(validate, newDevelopmentScreen(prior).rows)
		if trial := check(req, moved, price(req, moved), quick); trial.Verified || ctx.Err() != nil {
			return trial
		}
	}
	return check(seed.request, policy, original, validate)
}

// transferFactoryPlants 让迁出的工区带走旧合同释放的同型燃料机组，避免拆掉机组后损失原定副产。
// 使用：自动供电迁厂首次重价时。边界：只给迁入工地分配原地释放的同型机组，燃料及实装均须重新验收。
func (move byproductConsumerMove) transferFactoryPlants(req Request, prior, quote Result, policy assignment) (Request, assignment, bool) {
	if !prior.Verified || policy.retainedWorksites || req.autoPlantFloor != nil || req.cyclePlants != nil || retainsByproductOutput(prior.Plan, quote.Plan) {
		return req, policy, false
	}
	retained, _ := retainCheckedGenerators(req, assignment{}, prior, nil)
	old := retained.checkedGenerators
	from, to := old[move.from], old[move.to]
	if from.Count == 0 || to.Count == 0 || from.FacilityID != to.FacilityID || from.FuelItemID != to.FuelItemID || from.Factor != to.Factor {
		return req, policy, false
	}
	var left, built int
	for _, site := range quote.Planets {
		p := site.Power
		if p == nil || p.ExternalGridMW != 0 || len(p.Sources) != 1 || p.FacilityID != from.FacilityID ||
			p.FuelItemID != from.FuelItemID || p.Sources[0].Factor != from.Factor {
			continue
		}
		switch site.PlanetID {
		case move.from:
			left = p.Count
		case move.to:
			built = p.Count
		}
	}
	released := from.Count - left
	if left <= 0 || built <= to.Count || released <= built-to.Count || released > math.MaxInt-to.Count {
		return req, policy, false
	}
	// 用设备台数约束重价，不把额定总功率当作实耗。普通迁厂和其它订单没有这份下限。
	req.autoPlantFloor = map[resourceSite]int{{planetID: move.to, itemID: to.FacilityID}: to.Count + released}
	delete(old, move.from)
	delete(old, move.to)
	policy.checkedGenerators = old
	policy.initialFuel = slices.Clone(prior.EnergyNeeds)
	return req, policy, true
}
