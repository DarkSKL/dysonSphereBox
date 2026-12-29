package throughput

// 文件职责：验证均分建议来自整图联合可行流。使用：两个独立带口和不同跨距。边界：不能以合计运力替代逐口限流。

import (
	"DysonSphereBox/helper/blueprint"
	"math/big"
	"testing"
)

// TestEqualInputs 职责：验证精确均分及 95% 安全边界。使用：第二条线的二跨爪原额定 45/min，目标负荷下只能承担 42.75/min。
// 边界：拒绝重复口、空料口和仅有一口的输入。不得回写计划。
func TestEqualInputs(t *testing.T) {
	for _, tc := range []struct {
		load       float64
		percentage int
		allowed    bool
	}{
		{60, 95, true}, {85.5, 95, true}, {85.500001, 95, false}, {90, 100, true}, {90, 95, false},
	} {
		b, p, l, x := sampleLine(tc.load, 2)
		b = append(b, blueprint.Building{ItemID: 2001, Index: 8, InputObjIdx: -1, OutputObjIdx: -1})
		b[6].InputObjIdx = 8
		if groups, has := EqualInputs(t.Context(), b, p, l, x, tc.percentage); has || groups != nil {
			t.Fatalf("单口被误识别为多路")
		}
		before := new(big.Rat).Set(x[0].Rate)
		x[0].Rate = new(big.Rat).Sub(x[0].Rate, big.NewRat(25, 1))
		x = append(x, Port{Index: 8, Item: 1001, Supply: true, Rate: big.NewRat(25, 1)})
		groups, has := EqualInputs(t.Context(), b, p, l, x, tc.percentage)
		if !has || tc.allowed != (len(groups) == 1) {
			t.Fatalf("均分超限判断错误 %+v, %+v", tc, groups)
		}
		if tc.allowed {
			g := groups[0]
			if g.Item != 1001 || g.Count != 2 || new(big.Rat).Mul(g.Rate, big.NewRat(2, 1)).Cmp(before) != 0 {
				t.Fatalf("均分总量不符 %+v", g)
			}
		}
		if x[2].Rate.Cmp(big.NewRat(25, 1)) != 0 || new(big.Rat).Add(x[0].Rate, x[2].Rate).Cmp(before) != 0 {
			t.Fatal("改写了原输入")
		}
		x[2].Index = 0
		if s, valid := EqualInputs(t.Context(), b, p, l, x, tc.percentage); valid || len(s) > 0 {
			t.Fatal("重复入口被当成两条带")
		}
	}
}

// TestSharedPhysicalSupply 职责：核对多笔计划流量共用端带时的物理入口数。使用：两笔共用一口，第三笔独立接入。
// 边界：各物料总量与真实口数同时守恒，同一个带口不能用来输送两种原料。
func TestSharedPhysicalSupply(t *testing.T) {
	b, p, l, x := sampleLine(60, 2)
	b = append(b, blueprint.Building{ItemID: 2001, Index: 8, InputObjIdx: -1, OutputObjIdx: -1})
	b[6].InputObjIdx = 8
	x[0].Rate = big.NewRat(25, 1)
	x = append(x, Port{Index: 0, Item: 1001, Supply: true, Rate: big.NewRat(10, 1)},
		Port{Index: 8, Item: 1001, Supply: true, Rate: big.NewRat(25, 1)})
	g, ok := EqualInputs(t.Context(), b, p, l, x, 95)
	if !ok || len(g) != 1 || g[0].Count != 2 || g[0].Rate.Cmp(big.NewRat(30, 1)) != 0 || x[0].Rate.Cmp(big.NewRat(25, 1)) != 0 {
		t.Fatalf("同带两笔被误认为两个入口：%+v", g)
	}
	x[2].Item = 1002
	if g, ok = EqualInputs(t.Context(), b, p, l, x, 95); ok || g != nil {
		t.Fatal("混料口不能给出独立均分")
	}
}
