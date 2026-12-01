package build

// 文件职责：沿真实取放顺序核销配置毛流，按逐份额的来源和去向重算单件带负载。

import "context"

type stripProofLot struct {
	from, owner, coater int
	rate                float64
}

type stripProofStock struct {
	local, external         []stripProofLot
	localRate, externalRate float64
	present, dirty          bool
}

type stripProofShare struct {
	edge     stripProofEdge
	from, to int
	rate     float64
}

func (s *stripProofStock) add(added stripProofStock) {
	s.present = s.present || added.present
	s.dirty = s.dirty || added.dirty
	s.local = append(s.local, added.local...)
	s.external = append(s.external, added.external...)
	s.localRate += added.localRate
	s.externalRate += added.externalRate
}

func (s *stripProofStock) coat(coater int) {
	s.dirty = false
	for _, lots := range [][]stripProofLot{s.local, s.external} {
		for i := range lots {
			if lots[i].coater < 0 {
				lots[i].coater = coater
			}
		}
	}
}

func (s *stripProofStock) capExternal(allowed float64) {
	for len(s.external) != 0 && s.externalRate > allowed+stripProofEpsilon {
		last := len(s.external) - 1
		removed := min(s.external[last].rate, s.externalRate-allowed)
		s.external[last].rate -= removed
		s.externalRate -= removed
		if s.external[last].rate <= stripProofEpsilon {
			s.external = s.external[:last]
		}
	}
}

func (p *stripCasimirProof) measure(ctx context.Context, dose bool) error {
	stock := make([]stripProofStock, len(p.nodes))
	for _, id := range p.order {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := p.nodes[id]
		item := p.material[n.building]
		if (item == p.doseItem) != dose {
			continue
		}
		s := &stock[id]
		switch n.kind {
		case stripProofImport:
			s.present, s.dirty = true, !dose
			s.external = append(s.external, stripProofLot{id, stripProofBoundary, -1, p.capacity})
			s.externalRate += p.capacity
		case stripProofDeposit:
			s.present, s.dirty = true, true
			s.local = append(s.local, stripProofLot{id, n.owner, -1, n.rate})
			s.localRate += n.rate
		case stripProofCoat:
			if !s.present {
				return stripCasimirError("喷涂机 %d 没有先到的真实物料", n.entity)
			}
			s.coat(n.entity)
		case stripProofDraw:
			if s.dirty {
				return stripCasimirError("取料臂 %d 的物料 %d 存在未走真实喷涂的前向来源", n.entity, item)
			}
			if err := p.allocateDraw(id, n.owner, n.rate, s); err != nil {
				return err
			}
		case stripProofDoseDraw:
			if !s.present {
				return stripCasimirError("喷涂机 %d 的供剂宿主不在实际塔口下游", n.entity)
			}
			for owner := range p.stages {
				if err := p.allocateDraw(id, owner, p.doseUse[n.entity][owner], s); err != nil {
					return err
				}
			}
		case stripProofProductSink:
			if s.localRate <= stripProofEpsilon || s.externalRate > stripProofEpsilon {
				return stripCasimirError("塔收货带 %d 未收到工厂自产成品", n.building)
			}
			if err := p.allocateDraw(id, stripProofBoundary, s.localRate, s); err != nil {
				return err
			}
		}
		if s.localRate > p.capacity+stripProofEpsilon {
			return stripCasimirError("实体 %d 的物料 %d 自产毛流 %.6g 超过单件容量 %.6g", n.building, item, s.localRate, p.capacity)
		}
		s.capExternal(max(0, p.capacity-s.localRate))
		if n.next >= 0 {
			if !stock[n.next].present && len(stock[n.next].local) == 0 && len(stock[n.next].external) == 0 {
				stock[n.next] = *s
			} else {
				stock[n.next].add(*s)
			}
		} else if s.localRate > stripProofEpsilon {
			return stripCasimirError("带 %d 末端有 %.6g/min 自产物料 %d 没有真实去向", n.building, s.localRate, item)
		}
		*s = stripProofStock{}
	}
	return nil
}

func (p *stripCasimirProof) allocateDraw(id, owner int, want float64, stock *stripProofStock) error {
	if want <= stripProofEpsilon {
		return nil
	}
	n := p.nodes[id]
	item := p.material[n.building]
	if stock.localRate+stock.externalRate+stripProofEpsilon < want {
		return stripCasimirError("实体 %d 在带 %d 的物料 %d 需 %.6g/min，实际前缀最多 %.6g/min", n.entity, n.building, item, want, stock.localRate+stock.externalRate)
	}
	// 优先门输入已由 verifyHydrogen 证明。没有混源的轨上，此次顺序不会改变货物物理来源。
	for _, side := range []struct {
		lots *[]stripProofLot
		rate *float64
	}{{&stock.local, &stock.localRate}, {&stock.external, &stock.externalRate}} {
		for want > stripProofEpsilon && len(*side.lots) > 0 {
			lot := &(*side.lots)[0]
			draw := min(want, lot.rate)
			edge := stripProofEdge{item, lot.owner, owner}
			if _, ok := p.edges[edge]; !ok {
				return stripCasimirError("实体 %d 消费了没有对应规范边的物料 %d", n.entity, item)
			}
			p.shares = append(p.shares, stripProofShare{edge, lot.from, id, draw})
			if n.kind == stripProofDraw {
				if lot.coater < 0 {
					return stripCasimirError("取料臂 %d 分得未喷物料 %d", n.entity, item)
				}
				if p.doseUse[lot.coater] == nil {
					p.doseUse[lot.coater] = map[int]float64{}
				}
				p.doseUse[lot.coater][owner] += draw * p.stages[owner].dose
			}
			lot.rate -= draw
			*side.rate -= draw
			want -= draw
			if lot.rate <= stripProofEpsilon {
				*side.lots = (*side.lots)[1:]
			}
		}
	}
	if want > stripProofEpsilon {
		return stripCasimirError("实体 %d 缺少 %.6g/min 实物份额", n.entity, want)
	}
	return nil
}

func (p *stripCasimirProof) verifyShares(ctx context.Context) error {
	// 只累加已核销的份额。塔口能力预算中的未使用部分不算入带负载。
	in, out := make([]float64, len(p.nodes)), make([]float64, len(p.nodes))
	totals := make(map[stripProofEdge]float64, len(p.edges))
	for _, share := range p.shares {
		totals[share.edge] += share.rate
		in[share.from] += share.rate
		out[share.to] += share.rate
	}
	for key, edge := range p.edges {
		if !stripSameRate(totals[key], edge.RatePerMinute) {
			return transportAllocationError(edge, totals[key], "实际塔口、取放臂与供剂份额不守恒")
		}
	}
	for _, id := range p.order {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := p.nodes[id]
		flow := in[id]
		limit := p.capacity
		if flow > limit+stripProofEpsilon || out[id] > flow+stripProofEpsilon {
			return stripCasimirError("实体 %d 物料 %d 逐份额实带峰值 %.6g/min、取用 %.6g/min 与单件上限不符", n.building, p.material[n.building], flow, out[id])
		}
		p.peak[n.building] = max(p.peak[n.building], flow)
		flow -= out[id]
		if n.next >= 0 {
			in[n.next] += flow
		} else if !stripSameRate(flow, 0) {
			return stripCasimirError("带 %d 末端仍有未核销真实份额 %.6g/min", n.building, flow)
		}
		if (n.kind == stripProofImport || n.kind == stripProofProductSink) && p.peak[n.building] <= stripProofEpsilon {
			return stripCasimirError("塔 %d 的带口 %d 缺少实际生产份额", n.entity, n.building)
		}
	}
	return nil
}
