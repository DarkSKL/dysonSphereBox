package throughput

// 文件职责：以两条分别受取料和出货限制的产线核对负荷重分配。使用：独立流图与实际成图说明。
// 边界：只检查静态守恒，不推断实际机器调度。
import (
	"math/big"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// parallelLines 职责：构造同一方向上两条约束不同的独立产线。使用：两台机器各承担部分生产。边界：外口总量不变。
func parallelLines(a, b int) ([]blueprint.Building, quant.Result, []Line, []Port) {
	x, p, l, r := sampleLine(120, 2)
	y, q, m, s := sampleLine(120, 2)
	x[3].Parameters[0] = int32(1 + a)
	x[6].Parameters[0] = int32(2 - a)
	q.Productions[0].Outputs[0].RatePerMinute = 100
	s[1].Rate = big.NewRat(100, 1)
	y[3].ItemID = 2012
	y[6].ItemID = 2012
	y[7].Parameters[0] = int32(1 + b)
	y[4].Parameters[0] = int32(2 - b)
	for i := range y {
		y[i].Index += int32(len(x))
		if y[i].InputObjIdx >= 0 {
			y[i].InputObjIdx += int32(len(x))
		}
		if y[i].OutputObjIdx >= 0 {
			y[i].OutputObjIdx += int32(len(x))
		}
	}
	for i := range s {
		s[i].Index += len(x)
	}
	for i := range m[0].Machines {
		m[0].Machines[i] += len(x)
	}
	m[0].Production = 1
	p.Productions = append(p.Productions, q.Productions...)
	p.MachineCount += 2
	return append(x, y...), p, append(l, m...), append(r, s...)
}

// TestSplitByBottleneck 职责：第一条线受二跨取料爪限制，第二条线受二跨出货爪限制。使用：核对不同方向上的分担比例。
// 边界：将受限出口改成两侧都不足时，不能靠库存、另一条线或修改计划填平缺口。
func TestSplitByBottleneck(t *testing.T) {
	dataset, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	for a := range 2 {
		x, p, l, r := parallelLines(a, 1)
		l[0], l[1] = l[1], l[0]
		check := ReportCapacity(t.Context(), x, p, l, r, 95, dataset)
		if !check.Feasible || check.SplitLines != 2 || check.Production < 0 || check.Production > 1 || check.Light == check.Heavy || check.Minimum <= 0 || check.Minimum >= check.Maximum || check.Maximum > 1 {
			t.Fatalf("未得到完整的非均匀负荷示例 %+v", check)
		}
		if !Fits(t.Context(), x, p, l, r, 95, nil) {
			t.Fatal("运力复核不可重复")
		}
		x[12].Parameters[0] = 2
		if got := ReportCapacity(t.Context(), x, p, l, r, 95, dataset); got != (CapacityReport{}) {
			t.Fatal("不应给出超过原档位的建议", got)
		}
		if r[0].Rate.Cmp(big.NewRat(120, 1)) != 0 || r[3].Rate.Cmp(big.NewRat(100, 1)) != 0 {
			t.Fatal("外口发生变化")
		}
	}
}
