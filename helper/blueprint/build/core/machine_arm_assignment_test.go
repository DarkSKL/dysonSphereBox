package build

// 文件职责：对照显式六槽穷举算法，检查精确分配和余量边界。
// 使用：固定种子覆盖单臂、并联、堆叠和无解；边界：测试预期使用原端口装配器独立建立。

import (
	"math"
	"math/rand"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// exhaustiveArmAssignment 职责：按原次序穷举端口和同侧空槽；使用：只用于对照；边界：每个排列重新进行精确分数除法，不依赖优化后的容量表。
func exhaustiveArmAssignment(base machineInserterPlan, rates []materialRate, level, layers int) (machineInserterPlan, bool) {
	var best machineInserterPlan
	bestScore := math.MaxInt
	order := make([]int, len(rates))
	used := make([]bool, len(rates))
	var visit func(int)
	visit = func(depth int) {
		if depth != len(order) {
			for i := range order {
				if !used[i] {
					used[i] = true
					order[depth] = i
					visit(depth + 1)
					used[i] = false
				}
			}
			return
		}
		for bottom := max(0, len(order)-3); bottom <= min(3, len(order)); bottom++ {
			p := orderedMachineInserters(len(base.inputs), len(base.outputs), layers, bottom, order)
			if !allocateMachineInserterSlots(&p, rates, level) {
				continue
			}
			score := 0
			for k, q := range [][]machineInserterPort{p.inputs, p.outputs} {
				ref := base.inputs
				if k == 1 {
					ref = base.outputs
				}
				for j, v := range q {
					score += 100*(len(v.slots)-1) + absInt(v.reach-ref[j].reach)
					if v.top != ref[j].top {
						score += 10
					}
				}
			}
			if score < bestScore {
				best, bestScore = p, score
			}
		}
	}
	visit(0)
	return best, bestScore != math.MaxInt
}

// TestMachineArmSearchMatchesExhaustive 职责：确保无软目标时得到相同的最优排列与真实槽位；使用：分子含临界差异，覆盖 1 至 6 端口和全部等级；边界：无解仍保留失败，平局不改变方向。
func TestMachineArmSearchMatchesExhaustive(t *testing.T) {
	rng := rand.New(rand.NewSource(7557))
	for n := 1; n <= 6; n++ {
		for j := range 48 {
			a := rng.Intn(n)
			base := defaultMachineInserters(quant.Recipe{Items: make([]int, a), Results: make([]int, n-a)}, 1)
			rates := make([]materialRate, n)
			level, layers := j%4+1, rng.Intn(4)+1
			for i := range rates {
				if j < 20 {
					rates[i] = exact.Frac(int64(1+rng.Intn(360)), int64(1+rng.Intn(15)))
				} else {
					cap := inserterCapacityPerMinute(level, rng.Intn(3)+1)
					rates[i] = exact.Add(exact.MustQuo(cap, exact.Int(int64(layers))), exact.Frac(int64(rng.Intn(3)-1), 100000000))
				}
			}
			want, yes := exhaustiveArmAssignment(base, rates, level, layers)
			got, ok := selectMachineArmAssignment(rates, level, base, layers, nil)
			if yes != ok || !reflect.DeepEqual(got, want) {
				t.Fatalf("端口%d 级%d 层%d 费率%v，实际%+v，预期%+v", n, level, layers, rates, got, want)
			}
		}
	}
}

// TestMachineArmRiskScope 职责：识别同侧可换轨、恰好保留余量和无空槽场景；使用：保持设备档位与满负荷要求；边界：取整已留足时不多装臂。
func TestMachineArmRiskScope(t *testing.T) {
	base := defaultMachineInserters(quant.Recipe{Items: []int{10, 11}, Results: []int{20}}, 1)
	p := productionLine{Production: quant.Production{MachineCount: 2}, facts: &quant.ProductionFacts{ExactMachineCount: exact.Int(2)}}
	rates := []materialRate{exact.Int(24), exact.Int(45), exact.Int(40)}
	result := balanceMachineArms(p, 1, rates, base)
	if result.inputs[1].reach != 1 || result.inputs[0].reach != 2 || len(result.inputs[1].slots) != 1 || base.inputs[1].reach != 2 {
		t.Fatal("高流量材料未优先匹配短跨，或基准被回写")
	}
	p.facts.ExactMachineCount = exact.Frac(19, 10)
	if !reflect.DeepEqual(balanceMachineArms(p, 1, rates, base), base) {
		t.Fatal("已有 5% 余量时改变了布局")
	}
	p.facts.ExactMachineCount = exact.Int(2)
	rates = []materialRate{exact.Int(60), exact.Int(45), exact.Int(40)}
	result = balanceMachineArms(p, 1, rates, base)
	if !reflect.DeepEqual(result.inputs[1].slots, []int{1, 2}) {
		t.Fatalf("未使用同侧剩余槽 %+v", result.inputs)
	}
	full := defaultMachineInserters(quant.Recipe{Items: []int{10, 11, 12}, Results: []int{20}}, 1)
	rates = []materialRate{exact.Int(90), exact.Int(45), exact.Int(30), exact.Int(5)}
	if !reflect.DeepEqual(balanceMachineArms(p, 1, rates, full), full) {
		t.Fatal("槽满后借用了不可用槽位")
	}
}

// BenchmarkMachineArmAssignment 职责：比较固定六端口在相同算术和约束下的分配代价；使用：容量不足触发重排；边界：不含后续路由和几何验收。
func BenchmarkMachineArmAssignment(b *testing.B) {
	base := defaultMachineInserters(quant.Recipe{Items: []int{10, 11, 12, 13}, Results: []int{14, 15}}, 1)
	rates := []materialRate{exact.Int(16), exact.Int(48), exact.Int(20), exact.Int(37), exact.Int(60), exact.Int(21)}
	for _, name := range []string{"full", "table"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var ok bool
				if name == "full" {
					_, ok = exhaustiveArmAssignment(base, rates, 1, 1)
				} else {
					_, ok = selectMachineArmAssignment(rates, 1, base, 1, nil)
				}
				if !ok {
					b.Fatal("预期有解")
				}
			}
		})
	}
}

// TestDirectShortArmPreference 职责：对照外轨、短轴单排与三轨回退的作用域；使用：只有同级实际臂有余量时才换轨；边界：保留独立备用候选、非直连与缺失事实的布局。
func TestDirectShortArmPreference(t *testing.T) {
	s := Setting{InserterLv: 1}
	r := quant.Recipe{Items: []int{10}, Results: []int{20}}
	p := productionLine{Production: quant.Production{MachineCount: 4, MachineType: 2, MachineID: 2303}, facts: &quant.ProductionFacts{ExactMachineCount: exact.Int(4), SingleMachineRecipeInputs: map[int]materialRate{10: exact.Int(45)}, SingleMachineGrossOutputs: map[int]materialRate{20: exact.Int(20)}}}
	policy := &assemblyPolicy{mode: 1, density: densityStandard, sharedSupply: true, neighborPacking: true}
	base, ok := planStandardSharedTracks(p, r, s)
	if !ok || base.outerFeed {
		t.Fatal("基础普通两轨被改变")
	}
	selected, ok := planStandardRowTracks(p, r, s, false, false, policy)
	if !ok || !selected.outerFeed {
		t.Fatal("45/min 满载跨二没有切换到一格臂")
	}
	p.facts.ExactMachineCount = exact.Frac(19, 5)
	selected, ok = planStandardRowTracks(p, r, s, false, false, policy)
	if !ok || selected.outerFeed {
		t.Fatal("恰好保留余量时不应增加外供轨")
	}
	p.facts.ExactMachineCount = exact.Int(4)
	for _, other := range []*assemblyPolicy{nil, {mode: 2}, {mode: 1, separateBelts: true}} {
		selected, ok = planStandardRowTracks(p, r, s, false, false, other)
		if !ok || selected.outerFeed {
			t.Fatal("非直连主选封装被改变")
		}
	}
	for _, other := range []Setting{{EnableFlowMonitor: true}, {EnableIntermediateBuffer: true}, {UseMixed: true}} {
		if preferDirectHeadroom(policy, other, p) {
			t.Fatal("特殊物流不得改动")
		}
	}
	p.MachineID, p.MachineType = 2308, 4
	paired, ok := planShortMachineRack(p, r, s, &assemblyPolicy{mode: 2, density: densityStandard, sharedSupply: true, neighborPacking: true})
	if !ok || !paired.paired {
		t.Fatal("应保留基础短轴对排")
	}
	single, ok := planShortMachineRack(p, r, s, policy)
	if !ok || single.paired || !reflect.DeepEqual(single.rails, []int{0, 1}) {
		t.Fatal("应保留设备与端口数量退到最短单排")
	}
	p.MachineID, p.MachineType = 2303, 2
	r.Items = append(r.Items, 11)
	p.facts.SingleMachineRecipeInputs[10] = exact.Int(30)
	p.facts.SingleMachineRecipeInputs[11] = exact.Int(24)
	if _, ok = planStandardSharedTracks(p, r, s); !ok {
		t.Fatal("原三轨理论可行")
	}
	if _, ok = planStandardRowTracks(p, r, s, false, false, policy); ok {
		t.Fatal("未退回能够保留余量的普通行")
	}
	p.facts.SingleMachineRecipeInputs[11] = exact.Int(45)
	p.facts.SingleMachineRecipeInputs[10] = exact.Int(30)
	p.facts.SingleMachineGrossOutputs[20] = exact.Int(30)
	if !armReserveTight(p, p.facts.SingleMachineGrossOutputs[20], 1, 3) || armReserveTight(p, nil, 1, 3) {
		t.Fatal("余量边界或缺失事实错误")
	}
	original := defaultMachineInserters(r, 1)
	if !reflect.DeepEqual(original, balanceMachineArms(p, 1, []materialRate{exact.Int(30), exact.Int(45), nil}, original)) {
		t.Fatal("不完整需求不得自动补臂")
	}
}
