package build

// 文件职责：对大型专用蓝图模板直接运行准入与材料证明。使用：共享末端、铸造、集装和晶体条带的数值回归。边界：模板失败不能由其它候选的成功掩盖。
import (
	"context"
	"math/big"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint/build/shared/stationlayout"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// templateInput 职责：按原型 ID 选择本地制造与外购物料。使用：建立专项模板的真实规范计划。边界：建筑下标从数据集查得，不假设配方切片次序。
func templateInput(t *testing.T, item int, rate string, schemes map[int]quant.RecipeScheme, external ...int) *PreparedInput {
	t.Helper()
	d, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	scheme := quant.Scheme{SchemeForRecipe: make([]quant.RecipeScheme, len(d.Recipes)), ItemRecipeChoices: map[string]int{}}
	for recipe, settings := range schemes {
		i := d.RecipeByID[recipe]
		scheme.SchemeForRecipe[i] = settings
		for _, id := range d.Recipes[i].Results {
			if id == 1120 {
				continue
			}
			name := d.ByID[id].Name
			index := slices.Index(d.Choices[name], i)
			if index >= 0 {
				scheme.ItemRecipeChoices[name] = index + 1
			}
		}
	}
	mineral := map[string]bool{}
	for _, id := range external {
		mineral[d.ByID[id].Name] = true
	}
	_, plan, lines := solveLines(t, quant.Request{Scheme: scheme, Targets: []quant.Target{{ItemID: item, RateExact: rate}}, Settings: quant.Settings{MineralizeList: mineral}})
	setting, err := normalizeSetting(Setting{BeltLv: 3, InserterLv: 4, NeedCoaterNet: true, MaxMachineInALine: 48, ColliderMaxCount: 32, SmelterMaxCount: 36, WorkbenchMaxCount: 36})
	if err != nil {
		t.Fatal(err)
	}
	search := DefaultLayoutSearchPolicy()
	shape := DefaultLayoutShapePolicy()
	policy, err := newAssemblyPolicy(4, "standard", &shape, &search)
	if err != nil {
		t.Fatal(err)
	}
	return &PreparedInput{request: Request{Plan: plan, productions: lines, Mode: 4, Density: "standard", Setting: setting, search: &search, shape: &shape}, policy: policy, graph: plan.FlowGraph, dataset: d}
}

// TestDedicatedTemplateMaterialProofs 职责：逐个命中专项模板，验证满负荷与独立的下游计量。使用：比较同一浮点投影下的不同请求或不同边。边界：不会通过候选回退完成断言。
func TestDedicatedTemplateMaterialProofs(t *testing.T) {
	fastFurnace := quant.RecipeScheme{Building: 2, IncreasePoints: 4, ProductionMode: 1}
	fast := quant.RecipeScheme{IncreasePoints: 4, ProductionMode: 1}
	t.Run("集装对撞机", func(t *testing.T) {
		input := templateInput(t, 1127, "360", map[int]quant.RecipeScheme{1: fastFurnace, 104: fast}, 1206, 1121, 1143)
		plan, ok := planPackedColliders(input)
		if !ok {
			t.Fatalf("集装原型未命中，设备 %d", input.request.Plan.MachineCount)
		}
		requireFraction(t, plan.collider.facts.RowConfiguredGrossInput(1121, 12), "1800")
		verifyTemplateRecords(t, input, "packed")
		full := plan.collider.facts.ConfiguredGrossInputs[1121]
		full.Add(full, big.NewRat(1, 1000000000000))
		if _, ok = planPackedColliders(input); ok {
			t.Fatal("模板忽略了配置毛流偏差")
		}
	})
	t.Run("共享铸造", func(t *testing.T) {
		input := templateInput(t, 1131, "2400", map[int]quant.RecipeScheme{1: fastFurnace, 63: fastFurnace, 4: fastFurnace, 112: {Building: 3}}, 1143)
		plan, ok := directFoundryPlanFor(input)
		if !ok {
			t.Fatalf("铸造模板未命中，设备 %d", input.request.Plan.MachineCount)
		}
		requireFraction(t, plan.unitProduct, "600")
		q, err := planStationQuadrants(input)
		if err != nil {
			t.Fatal(err)
		}
		sum := new(big.Rat)
		for _, cell := range q.terminalRates {
			for _, r := range cell {
				sum.Add(sum, r)
			}
		}
		requireFraction(t, sum, "2400")
		verifyTemplateRecords(t, input, "foundry")
	})
	t.Run("卡西米尔条带", func(t *testing.T) {
		input := templateInput(t, 1126, "450", map[int]quant.RecipeScheme{65: fast, 32: fast, 26: fast, 28: {ProductionMode: 2, IncreasePoints: 4}}, 1117, 1120, 1143, 1011)
		plan, regions, ok := planStripFactory(input)
		if !ok || regions != 2 {
			t.Fatalf("晶体条带未命中，设备 %d", input.request.Plan.MachineCount)
		}
		rates, err := terminalStripRates(input, plan)
		if err != nil {
			t.Fatal(err)
		}
		requireFraction(t, rates.product, "225")
		proof := &stripCasimirProof{edges: map[stripProofEdge]quant.FlowEdge{}}
		if err := proof.readPlan(context.Background(), input.request); err != nil {
			t.Fatal(err)
		}
		for _, stage := range proof.stages {
			requireFraction(t, stage.dose, "1/60")
		}
		verifyTemplateRecords(t, input, "strip")
	})
}

// TestMachineDirectRawRailGrouping 职责：核对独立消费行才能合并到同一原料轨。使用：单机直轨候选回归。边界：重复行使整组失效，带宽恰满仍可接入。
func TestMachineDirectRawRailGrouping(t *testing.T) {
	const ore = 1001
	terminal := func(row int, full *big.Rat) machineDirectTerminal {
		facts := &quant.ProductionFacts{ConfiguredGrossInputs: map[int]*big.Rat{ore: full}}
		to := &transportRow{owner: row, count: 1, info: productionLine{facts: facts}}
		route := &transportRoute{edge: quant.FlowEdge{ItemID: ore}, to: to, rate: full}
		return machineDirectTerminal{row: row, route: route, rate: full}
	}
	half := big.NewRat(180, 1)
	over := new(big.Rat).Add(big.NewRat(360, 1), big.NewRat(1, 1000000000000))
	for _, tc := range []struct {
		name      string
		terminals []machineDirectTerminal
		wantGroup bool
	}{
		{"独立行恰满", []machineDirectTerminal{terminal(0, half), terminal(1, half)}, true},
		{"重复行", []machineDirectTerminal{terminal(0, half), terminal(0, half)}, false},
		{"重复行前缀已超载", []machineDirectTerminal{terminal(0, over), terminal(0, half)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groups := machineDirectRailGroups(tc.terminals, nil, big.NewRat(360, 1))
			if tc.wantGroup {
				if len(groups) != 1 || len(groups[0].terminals) != len(tc.terminals) {
					t.Fatal("两条独立消费行未按精确带宽分组")
				}
			} else if len(groups) != 0 {
				t.Fatalf("重复消费行仍生成了包含 %d 个端口的候选轨道", len(groups[0].terminals))
			}
		})
	}
}

// TestDenseBucketFractions 职责：核对跨桶的配置满流与恰满边界。使用：超密度输入切片。边界：任意正尾量都参与总账。
func TestDenseBucketFractions(t *testing.T) {
	parts := []materialRate{big.NewRat(2, 3), big.NewRat(2, 3), big.NewRat(2, 3)}
	buckets := denseInputCapacityBuckets(parts, exact.One(), 2)
	if len(buckets) != 2 {
		t.Fatal(len(buckets))
	}
	totals := make([]materialRate, len(parts))
	for _, bucket := range buckets {
		sum := new(big.Rat)
		for _, item := range bucket {
			totals[item.target] = exact.Add(totals[item.target], item.configured)
			sum.Add(sum, item.configured)
		}
		requireFraction(t, sum, "1")
	}
	for _, sum := range totals {
		requireFraction(t, sum, "2/3")
	}
}

// verifyTemplateRecords 职责：按指定模板装配、编号并从真实记录重算物流。使用：拒绝被其它布局的成功遮盖。边界：平面基准与球面几何测试独立。
func verifyTemplateRecords(t *testing.T, input *PreparedInput, kind string) {
	t.Helper()
	ctx := context.Background()
	b, err := input.newAssembly(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := stationlayout.Configuration(2104, 0)
	if err != nil {
		t.Fatal(err)
	}
	switch kind {
	case "packed":
		err = b.assemblePackedColliders(ctx, input, cfg, false)
	case "foundry":
		err = b.assembleDirectFoundry(ctx, input, cfg)
	case "strip":
		err = b.assembleStripFactory(ctx, input, cfg)
	}
	if err != nil {
		t.Fatal(err)
	}
	records, _, _, err := b.records()
	if err != nil {
		t.Fatal(err)
	}
	frame := newPlanarRuleEncoding()
	switch kind {
	case "packed":
		err = b.reportPackedColliderTransport(ctx, records, frame)
	case "foundry":
		err = b.reportDirectFoundry(ctx, records, frame, input.request.Plan)
	case "strip":
		var proof *stripCasimirProof
		proof, err = proveStripCasimir(ctx, records, frame, input.request)
		if err == nil {
			err = proof.report(b)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = checkReportedLogisticsConservation(b); err != nil {
		t.Fatal(err)
	}
	if err = transferLogistics(b.logistics, false); err != nil {
		t.Fatal(err)
	}
	if len(b.logistics.PacketBelts) == 0 {
		t.Fatal("缺少实体逐带负载")
	}
}
