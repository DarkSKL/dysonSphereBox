package build

// 文件职责：验证联产共同组距由下游真实消费行决定。
// 使用：以同一条规范边、两个消费行和一项带余料输出做正反例。边界：不把分流压力视为最终达产证明。

import (
	"context"
	"errors"
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// coProductDemandFixture 职责：建立联产的实物行份额。使用：比较四个长排与六个短排。边界：物品编号只在该夹具内标识不同物料。
func coProductDemandFixture(width int) (coProductRows, *quant.FlowGraph, []*transportRow, []transportRowAllocation) {
	group := coProductRows{end: 24 / width, groups: []int{12, 12}}
	graph := &quant.FlowGraph{Edges: []quant.FlowEdge{{ItemID: 1, FlowKind: "leftover"}, {ItemID: 1, FlowKind: "internal"}, {ItemID: 2, FlowKind: "internal"}}}
	full := map[int]materialRate{1: exact.Int(720), 2: exact.Int(360)}
	producer := productionLine{Production: quant.Production{MachineCount: 24, Outputs: []quant.ItemRate{{ItemID: 1}, {ItemID: 2}}},
		facts: &quant.ProductionFacts{ConfiguredGrossOutputs: full}, netOutputs: full}
	rows := make([]*transportRow, group.end)
	for i := range rows {
		rows[i] = &transportRow{info: producer, count: width}
	}
	for _, rate := range []int64{120, 45, 30} {
		rows = append(rows, &transportRow{count: 1, info: productionLine{Production: quant.Production{MachineCount: 1}, netInputs: map[int]materialRate{1: exact.Int(rate)}}})
	}
	consumer := productionLine{Production: quant.Production{MachineCount: 3}, netInputs: map[int]materialRate{2: exact.Int(360)}}
	rows = append(rows, &transportRow{count: 2, info: consumer}, &transportRow{count: 1, info: consumer})
	var parts []transportRowAllocation
	// 第一种物料允许余料。第二种仅有一条规范内需边，按实际消费行分成两份。
	for item, loads := range [][]int{{525, 120, 45, 30}, {240, 120}} {
		n := width * (30 / (item + 1))
		i, remaining := 0, n
		for j, demand := range loads {
			edge, to := 1, group.end+j-1
			if item == 1 {
				edge, to = 2, group.end+3+j
			} else if j == 0 {
				edge, to = 0, -1
			}
			for demand > 0 {
				take := min(demand, remaining)
				parts = append(parts, transportRowAllocation{edge: edge, from: i, to: to, rate: exact.Int(int64(take)), role: recipeInputRole})
				demand -= take
				remaining -= take
				if remaining == 0 {
					i++
					remaining = n
				}
			}
		}
	}
	return group, graph, rows, parts
}

// TestConveyorCoProductDemandDivisor 职责：校验共同组距和余料端分流压力的精确变化。使用：标准分配前后各独立复算。边界：不按总内需边或机器品类推断行数。
func TestConveyorCoProductDemandDivisor(t *testing.T) {
	for _, width := range []int{4, 6, 12} {
		c, g, rows, parts := coProductDemandFixture(width)
		fit, err := c.demandDivisor(context.Background(), g, rows, parts)
		// 原容量组各 12 台，两行实物需求分别需要 16 台和 8 台，故共同组距为 4。
		want := exact.Frac(1, 4)
		if width == 6 {
			want = exact.Frac(3, 2)
		} else if width == 12 {
			want = exact.Frac(1, 2)
		}
		if err != nil || fit.size != 4 || fit.surplus != 1 || fit.split != (width != 4) || fit.unequal != fit.split || !exact.Equal(fit.imbalance, want) {
			t.Fatal(width, fit, err)
		}
	}
}

// TestConveyorCoProductDemandGuards 职责：拒绝无完整整机证明的重排。使用：逐一改变守恒、来源和精度。边界：取消必须按上下文原样中止。
func TestConveyorCoProductDemandGuards(t *testing.T) {
	for name, modify := range map[string]func(*coProductRows, []*transportRow, []transportRowAllocation){
		"缺少原容量组": func(c *coProductRows, _ []*transportRow, _ []transportRowAllocation) { c.groups = []int{12, 8} },
		"额定毛产量不足": func(_ *coProductRows, r []*transportRow, _ []transportRowAllocation) {
			r[0].info.facts.ConfiguredGrossOutputs = map[int]materialRate{1: exact.Int(719), 2: exact.Int(360)}
		},
		"消费端另有来源": func(_ *coProductRows, r []*transportRow, _ []transportRowAllocation) {
			r[len(r)-1].info.netInputs[2] = exact.Int(361)
		},
		"非工艺需求": func(_ *coProductRows, _ []*transportRow, p []transportRowAllocation) {
			p[len(p)-1].role = sprayInputRole
		},
		"输出不守恒": func(_ *coProductRows, _ []*transportRow, p []transportRowAllocation) {
			p[0].rate = exact.Add(p[0].rate, exact.Frac(1, 1000000000))
		},
	} {
		c, g, rows, parts := coProductDemandFixture(6)
		modify(&c, rows, parts)
		if got, err := c.demandDivisor(context.Background(), g, rows, parts); err != nil || got.size != 0 {
			t.Fatalf("%s 仍允许重排 %v，错误 %v", name, got, err)
		}
	}
	c, g, rows, parts := coProductDemandFixture(6)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.demandDivisor(ctx, g, rows, parts); !errors.Is(err, context.Canceled) {
		t.Fatal("未中止", err)
	}
}

// TestConveyorCoProductEqualReceivers 职责：对等分的接收行和等分的出料支路分别做保护测试。
// 使用：三组供两行，先保持接收行相等，再只改变接收行需求。边界：拆为多条规范边不能改变对同一物理接头的结论。
func TestConveyorCoProductEqualReceivers(t *testing.T) {
	c, g, rows, p := coProductDemandFixture(8)
	var oil []transportRowAllocation
	for _, part := range p {
		if part.edge != 2 {
			oil = append(oil, part)
		}
	}
	first := len(rows) - 2
	for _, v := range []struct {
		left, share int
		want        bool
	}{{180, 60, false}, {180, 30, false}, {240, 60, false}, {240, 90, true}} {
		for i, n := range []int{v.left, 360 - v.left} {
			rows[first+i].count = 1
			rows[first+i].info.MachineCount = 1
			rows[first+i].info.netInputs = map[int]materialRate{2: exact.Int(int64(n))}
		}
		parts := append([]transportRowAllocation(nil), oil...)
		add := func(from, to, amount int) {
			if amount > 0 {
				parts = append(parts, transportRowAllocation{edge: 2, from: from, to: first + to, role: recipeInputRole, rate: exact.Int(int64(amount))})
			}
		}
		add(0, 0, 120)
		add(1, 0, v.share/2)
		add(1, 0, v.share-v.share/2)
		add(1, 1, 120-v.share)
		add(2, 0, v.left-120-v.share)
		add(2, 1, 240-v.left+v.share)
		got, err := c.demandDivisor(context.Background(), g, rows, parts)
		if err != nil || !got.split || got.unequal != v.want {
			t.Fatalf("需求 %d 分支 %d 判定 %v，错误 %v", v.left, v.share, got, err)
		}
	}
}

// TestLimitedCoProductDeliveries 职责：验证新增限坡候选的单带边界和消费行身份。
// 使用：真实容量刚好等于需求时可整分。边界：少于额定、跨多个工序、多于两行或没有精确证据都不启用限坡重排。
func TestLimitedCoProductDeliveries(t *testing.T) {
	for _, width := range []int{12, 6, 4} {
		c, g, rows, parts := coProductDemandFixture(width)
		c.gradeLimit = exact.Int(360)
		fit, err := c.demandDivisor(context.Background(), g, rows, parts)
		if err != nil || fit.size != 4 || fit.unequal != (width != 4) {
			t.Fatal(width, fit, err)
		}
		c.gradeLimit = exact.Sub(exact.Int(360), exact.Frac(1, 1000000000))
		if v, err := c.demandDivisor(context.Background(), g, rows, parts); err != nil || v.size != 0 {
			t.Fatal("单带容量不足", v, err)
		}
		c.gradeLimit = exact.Int(360)
		rows[len(rows)-1].owner = 1
		if v, err := c.demandDivisor(context.Background(), g, rows, parts); err != nil || v.size != 0 {
			t.Fatal("非同一工序", v, err)
		}
		c.gradeLimit = nil
		if v, err := c.demandDivisor(context.Background(), g, rows, parts); err != nil || v.size != 4 {
			t.Fatal("原密铺直连受影响", v, err)
		}
	}
	c, g, rows, parts := coProductDemandFixture(4)
	c.gradeLimit = exact.Int(360)
	first := len(rows) - 2
	rows[first].count = 1
	second := *rows[first]
	rows = append(rows, &second)
	remaining := exact.Int(120)
	for i := range parts {
		part := &parts[i]
		if part.to != first {
			continue
		}
		if !exact.IsPositive(remaining) {
			part.to = len(rows) - 1
			continue
		}
		remaining = exact.Sub(remaining, part.rate)
	}
	if v, err := c.demandDivisor(context.Background(), g, rows, parts); err != nil || v.size != 0 {
		t.Fatal("跨三行", v, err)
	}
	c.gradeLimit = nil
	if v, err := c.demandDivisor(context.Background(), g, rows, parts); err != nil || v.size == 0 {
		t.Fatal("原密铺直连三行受影响", v, err)
	}
}
