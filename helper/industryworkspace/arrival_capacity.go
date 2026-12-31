package industryworkspace

// 文件职责：聚合实槽配对后的缺口，只让收货端按原供能、原产量补足在途位置。
// 使用：第一次施工分图已经能确认真实的发货塔与接收端时。边界：不改配方、采速、星际合同和外供。

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

type arrivalShortfall map[int64]map[int]arrivalAddition

func (a arrivalShortfall) Error() string {
	return fmt.Sprintf("有 %d 个工地需要额外收货槽才能覆盖独立整船到货", len(a))
}

// arrivalRepairs 按目的星和货物独立记录补槽进度。首次实配时冻结上限，不让重建带来的新塔循环扩大预算。
type arrivalRepairs map[freightKey]struct{ expected, limit, warehouses, initial int }

// advance 要求前一批增量全部成为在用的收货口。预算包括原预订船次、每个独立发槽的取整零头和受限带口切分。
// 边界：这里只决定是否还有重建意义，速率、机位和实际可接整船数仍需全量重验。
func (a arrivalRepairs) advance(b *Bundle, missing arrivalShortfall) error {
	pending := 0
	for _, items := range missing {
		pending += len(items)
	}
	for _, p := range b.Plan.Planets {
		id := p.PlanetID
		for _, c := range p.Inbound {
			v := missing[id][c.ItemID]
			add := v.count()
			if add == 0 {
				continue
			}
			k := freightKey{id, c.ItemID}
			state, known := a[k]
			existing, regular, dedicated := 0, 0, 0
			for _, tower := range b.freight.towers[id] {
				s := tower.slot(c.ItemID)
				if s == nil || s.remote != 2 || s.batches <= 0 || !(s.limit > 0) {
					continue
				}
				if s.direct {
					dedicated++
				}
				if s.reserve > 0 {
					existing++
				} else {
					regular++
				}
			}
			if !known {
				state.limit = c.Batches + regular
				state.initial = dedicated
				sources := make(map[int64]bool)
				for _, r := range b.Report.Routes {
					if r.ToPlanetID != id || r.ItemID != c.ItemID || r.VesselLoad <= 0 || sources[r.FromPlanetID] {
						continue
					}
					sources[r.FromPlanetID] = true
					for _, t := range b.freight.towers[r.FromPlanetID] {
						if s := t.slot(c.ItemID); s != nil && s.remote == 1 && s.load > 0 {
							state.limit++
						}
					}
				}
			}
			if dedicated < state.warehouses || v.warehouses > 0 && dedicated == 0 || v.warehouses < 0 {
				return fmt.Errorf("星球 %d 物品 %d 的专仓实装不足，需 %d，实装 %d", id, c.ItemID, state.warehouses, dedicated)
			}
			if existing < state.expected || existing+add+max(0, dedicated-state.initial) > state.limit {
				return fmt.Errorf("星球 %d 物品 %d 上轮应有 %d 个增补槽，实装可用 %d 个，仍缺 %d 个，补槽预算 %d 个", id, c.ItemID, state.expected, existing, add, state.limit)
			}
			state.expected = existing + len(v.rates)
			state.warehouses = dedicated + v.warehouses
			a[k] = state
			pending--
		}
	}
	if pending != 0 {
		return fmt.Errorf("增补货物与收货合同不符")
	}
	return nil
}

// assignArrivals 按目的星、物品统一分配。只有回读后有实际整船余量的站对才能加入清单。
func (m *freightManifest) assignArrivals(ctx context.Context, lanes []*freightLane, send, recv map[freightKey][]*freightSlot, rules map[laneKey]bool, capacity int) error {
	offers := sparseLaneOffers(lanes, send)
	jobs := map[freightKey][]freightRow{}
	var order []freightKey
	for _, l := range lanes {
		k := freightKey{l.key.to, l.key.item}
		if len(offers[l]) == 0 {
			return fmt.Errorf("星球 %d 物品 %d 没有可分流的发货槽", l.key.from, l.key.item)
		}
		if len(jobs[k]) == 0 {
			order = append(order, k)
		}
		jobs[k] = append(jobs[k], offers[l]...)
	}
	var tasks []freightRow
	missing := arrivalShortfall{}
	for _, k := range order {
		input := jobs[k]
		rows, extra := distributeByPurpose(ctx, input, recv[k], rules, transport.SlotBatches(capacity, input[0].lane.cargo))
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(rows) > 0 {
			tasks = append(tasks, rows...)
			continue
		}
		if extra.count() == 0 {
			return fmt.Errorf("星球 %d 物品 %d 无法预留独立整船仓位", k.id, k.item)
		}
		if missing[k.id] == nil {
			missing[k.id] = map[int]arrivalAddition{}
		}
		missing[k.id][k.item] = extra
	}
	if len(missing) > 0 {
		return missing
	}
	if len(missingSharedLinks(tasks)) != 0 {
		return fmt.Errorf("分配的站对会意外放开其他货物")
	}
	m.rows = tasks
	return nil
}

// separateArrivalGroup 共组会自动开放所有相容来源。全连峰值不合格时，清除各参与工地的组位，改用经逐槽核验的指定站对。
// 边界：返回空的分流清单表示只重建相关工地的站组配置，重新验收后再决定是否需要增塔。
func separateArrivalGroup(plan *industryplan.Result) arrivalShortfall {
	rebuild := arrivalShortfall{}
	for i := range plan.Planets {
		p := &plan.Planets[i]
		p.ManualRoutes = true
		if len(p.Inbound) != 0 || len(p.OutboundFleet) != 0 {
			rebuild[p.PlanetID] = map[int]arrivalAddition{}
		}
	}
	return rebuild
}

// addArrivalCapacity 仅在原实装合同不变的条件下重建缺少接货能力的工地。
// 逻辑流：1. 恢复获选工区和矿路 => 2. 添加剩余货流的中转需求 => 3. 重新计入本地配送与供电 => 4. 原图和新图逐项对照。
func addArrivalCapacity(ctx context.Context, plan *industryplan.Result, missing arrivalShortfall, workers int,
	load func(context.Context, industryplan.PlanetPlan) (planet.ProductionRequest, error),
	build func(context.Context, planet.ProductionRequest, *planet.MiningWitness) (industryplan.PlanetActual, error),
	progress func(industryplan.Progress)) error {
	jobs := make([]freightSiteJob, 0, len(missing))
	for _, p := range plan.Planets {
		additions := missing[p.PlanetID]
		if additions == nil {
			continue
		}
		n := 0
		for _, v := range additions {
			n += v.count()
		}
		job := freightSiteJob{id: p.PlanetID, work: freightRebuildWork(plan.Actuals[p.PlanetID]), reason: "复核实装塔对，隔离远程收货和发货船位"}
		if n != 0 {
			job.reason = fmt.Sprintf("按实测整船需求补 %d 个接收槽", n)
		} else if len(additions) != 0 {
			job.reason = "按最终实收撤回空置中转预约，重验收货和供电"
		}
		job.run = func() freightSiteOutcome {
			before := plan.Actuals[p.PlanetID]
			prior, _ := before.Artifact.(*verifiedConstruction)
			if prior == nil {
				err := fmt.Errorf("星球 %d 缺少原收货凭证", p.PlanetID)
				return freightSiteOutcome{reason: err.Error(), err: err}
			}
			in, err := load(ctx, p)
			if err != nil {
				return freightSiteOutcome{reason: err.Error(), err: err}
			}
			if err := ctx.Err(); err != nil {
				return freightSiteOutcome{err: err}
			}
			prior.searchHints.restore(&in.Plan)
			in.Options.SeparateExportPairs = slices.Clone(prior.separate)
			in.Options.SingleVesselCargo = prior.singleCargo
			in.Options.IsolateInbound = prior.isolated
			in.Options.RequiredMiningOnly = prior.requiredOnly
			in.Options.ArrivalRates = make(map[int][]float64, len(prior.arrivals))
			for item, rates := range prior.arrivals {
				in.Options.ArrivalRates[item] = slices.Clone(rates)
			}
			in.Options.SailingRoutes = slices.Clone(prior.sailings)
			in.Options.ArrivalWarehouses = maps.Clone(prior.warehouses)
			for item, v := range additions {
				if len(v.retire) > 0 {
					if err := retireArrivalRates(in.Options.ArrivalRates, item, v.retire); err != nil {
						return freightSiteOutcome{reason: err.Error(), err: err}
					}
				}
				if len(v.rates) > 0 {
					in.Options.ArrivalRates[item] = append(in.Options.ArrivalRates[item], v.rates...)
				}
				if v.warehouses > 0 {
					if in.Options.ArrivalWarehouses == nil {
						in.Options.ArrivalWarehouses = map[int]int{}
					}
					in.Options.ArrivalWarehouses[item] += v.warehouses
				}
			}
			after, err := build(ctx, in, prior.witness)
			if ctx.Err() != nil {
				return freightSiteOutcome{err: ctx.Err()}
			}
			if err == nil {
				err = checkExportSite(p, before, after, in.Options.SeparateExportPairs)
			}
			if err != nil {
				detail := err.Error()
				if n == 0 {
					err = fmt.Errorf("星球 %d 重新分配收发塔时未通过，%w", p.PlanetID, err)
				} else {
					err = fmt.Errorf("星球 %d 新增 %d 个接收槽时未通过，%w", p.PlanetID, n, err)
				}
				return freightSiteOutcome{reason: detail, err: err}
			}
			return freightSiteOutcome{actual: &after, reason: "集中发运的额外机位、货槽和供电通过复核"}
		}
		jobs = append(jobs, job)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(jobs) != len(missing) {
		return fmt.Errorf("收货星与施工清单不符")
	}
	return rebuildFreightBatch(ctx, plan, jobs, workers, progress)
}
