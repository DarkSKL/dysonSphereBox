package industryplan

// 文件职责：在已有旱星间试分散同货种、同方向的重复制造吞吐。
// 使用：跨档分散制造完成首份报价后。边界：不拆直连组，不以吞吐估计代替塔位、机位或电力核验。

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"DysonSphereBox/helper/quant"
)

// dryFreightLoad 分开记录每种货物的进料和出料，避免本星上下游互相抵消后掩盖重复带口。
type dryFreightLoad struct {
	units int
	power float64
	rates map[int]float64 // 正键为出料，负键为进料。
}

func (w *dryFreightLoad) addRow(row quant.Production) {
	w.units += row.MachineCount
	if row.Capacity != nil {
		w.power += row.Capacity.PowerMW
	} else {
		w.power += row.PowerMW
	}
	for _, x := range row.Inputs {
		w.rates[-x.ItemID] += x.RatePerMinute
	}
	for _, x := range row.Outputs {
		w.rates[x.ItemID] += x.RatePerMinute
	}
}

// dryFreightLoads 计算每星制造功率和同向吞吐平方和。仅作报价前后比较，实际配送距离仍由施工决定。
func dryFreightLoads(book Result) (map[int64]dryFreightLoad, float64, float64) {
	loads := make(map[int64]dryFreightLoad)
	var peak, pressure float64
	for _, site := range book.Planets {
		if len(site.Plan.Productions) == 0 {
			continue
		}
		w := dryFreightLoad{rates: map[int]float64{}}
		for _, row := range site.Plan.Productions {
			w.addRow(row)
		}
		loads[site.PlanetID] = w
		peak = max(peak, w.power)
		for _, k := range slices.Sorted(maps.Keys(w.rates)) {
			pressure += w.rates[k] * w.rates[k]
		}
	}
	return loads, peak, pressure
}

// spreadDryFactoryFreight 尝试把峰值重复带口所在的整组工序迁到同向吞吐较低的在用旱星。
// 每星只参与一笔，避免连环迁移。只保留重新结清燃料后仍降低集中度且不提高制造峰值的报价。
func spreadDryFactoryFreight(ctx context.Context, seed evaluated, planets map[int64]Planet, price func(assignment) Result) (evaluated, bool) {
	book, policy := seed.result, seed.policy
	if ctx.Err() != nil || len(policy.dryFactoryHosts) < 2 || len(policy.changed) != 0 || len(policy.surveyedMining) == 0 {
		return seed, false
	}
	loads, peakMW, pressure := dryFreightLoads(book)
	peak := peakFactoryUnits(book)
	type move struct {
		from, to int64
		blocks   []string
		gain     float64
	}
	var options []move
	for _, site := range book.Planets {
		from := site.PlanetID
		if len(site.BlockIDs) != len(site.Plan.Productions) || ctx.Err() != nil {
			return seed, false
		}
		for _, group := range factoryClusters(site.Plan) {
			w := dryFreightLoad{rates: map[int]float64{}}
			blocks := make([]string, 0, len(group))
			for _, i := range group {
				w.addRow(site.Plan.Productions[i])
				blocks = append(blocks, site.BlockIDs[i])
			}
			if w.units <= 0 || w.units >= loads[from].units {
				continue
			}
			keys := slices.Sorted(maps.Keys(w.rates))
			for _, to := range policy.dryFactoryHosts {
				host, ok := loads[to]
				if !ok || to == from || policy.fullFactories[to] || !planets[to].Buildable ||
					float64(host.units+w.units) > float64(peak)*policy.factoryLand[to] || host.power+w.power > peakMW {
					continue
				}
				// 迁出量 g 后，同向吞吐平方和下降 2g*(原星剩余量-承接星原量)。
				var gain float64
				for _, k := range keys {
					gain += w.rates[k] * (loads[from].rates[k] - w.rates[k] - host.rates[k])
				}
				if gain > quant.FlowTolerance(pressure, pressure) {
					options = append(options, move{from, to, blocks, gain})
				}
			}
		}
	}
	if len(options) == 0 || ctx.Err() != nil {
		return seed, false
	}
	slices.SortStableFunc(options, func(a, b move) int {
		if v := cmp.Compare(b.gain, a.gain); v != 0 {
			return v
		}
		return cmp.Compare(distance(planets[a.from], planets[a.to]), distance(planets[b.from], planets[b.to]))
	})
	policy.moves = policy.fixedBlockMoves(book)
	used := map[int64]bool{}
	for _, option := range options {
		if used[option.from] || used[option.to] {
			continue
		}
		for _, id := range option.blocks {
			policy.moves[id] = option.to
		}
		used[option.from], used[option.to] = true, true
	}
	next := price(policy)
	if ctx.Err() != nil || !acceptableDryConstruction(book, next, 0) || !retainsByproductOutput(book.Plan, next.Plan) ||
		peakFactoryUnits(next) > peak {
		return seed, false
	}
	oldRate := unmeasuredMineRate(book, policy.surveyedMining)
	newRate := unmeasuredMineRate(next, policy.surveyedMining)
	if newRate > oldRate+quant.FlowTolerance(oldRate, newRate) {
		return seed, false
	}
	after, power, score := dryFreightLoads(next)
	for id := range after {
		if _, ok := loads[id]; !ok {
			return seed, false
		}
	}
	if power > peakMW+quant.FlowTolerance(power, peakMW) || !(score < pressure-quant.FlowTolerance(score, pressure)) {
		return seed, false
	}
	return evaluated{result: next, policy: policy}, true
}
