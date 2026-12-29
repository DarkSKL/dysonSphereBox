package build

// 文件职责：锁定逐规则的输入投影与复制身份。使用：覆盖常规规则、特殊策略和级联交付。边界：不减少规则集合，不依赖后续筛选。
import (
	"math/big"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestRuleSpecificInputs 职责：用非空计划验证验收规则各自可见的字段。使用：对照常规及特殊策略。边界：证据不全时保留保守输入。
func TestRuleSpecificInputs(t *testing.T) {
	req := Request{Mode: 3, Plan: quant.Result{PlanID: "source", Dataset: "Vanilla"}, productions: []productionLine{{}}}
	e := &finalizationEvidence{policy: &assemblyPolicy{}, flowGraph: &quant.FlowGraph{}}
	check := func(kind RuleKind, plan, lines bool) {
		t.Helper()
		input := ruleRequestInput(req, kind, e)
		if input.Mode != req.Mode || input.Plan.Dataset != req.Plan.Dataset || (input.Plan.PlanID != "") != plan || (input.productions != nil) != lines {
			t.Fatalf("规则 %v 的请求投影不符", kind)
		}
	}
	check(RuleMachines, false, true)
	check(RuleTransportTopology, false, false)
	check(RuleMonitors, false, false)
	check(RuleByproductPriority, false, false)
	e.flowGraph.Edges = []quant.FlowEdge{{ConsumptionTier: 1}}
	check(RuleByproductPriority, true, true)
	e.flowGraph.Edges = nil
	req.Plan.DeliverItemIDs = []int{1001}
	check(RuleByproductPriority, true, true)
	e.policy.logistics.periodicJoined = true
	check(RuleTransportTopology, false, true)
	e.policy.directFoundry = true
	check(RuleTransportTopology, true, true)
	check(RuleMachines, true, true)
	e.policy.directFoundry = false
	e.policy.stripCasimir = true
	check(RuleTransportTopology, true, true)
	check(RuleMachines, true, true)
	if !reflect.DeepEqual(ruleRequestInput(req, RuleMachines, nil), req) {
		t.Fatal("无证据时不应删掉原计划")
	}
}

// TestClonerTypedNumbers 职责：检查相同引用复用、相同数值不同引用隔离及深拷贝。使用：数量与分数两类高频指针。边界：不得跨快照共享可变对象。
func TestClonerTypedNumbers(t *testing.T) {
	c := newFinalizationCloner()
	rate := big.NewRat(13, 17)
	n := &quant.ExactNumber{Numerator: "5", Denominator: "1", Decimal: "5"}
	x, y := c.cloneRate(rate), c.quantExactNumber(n)
	size := c.bytes
	if x == rate || y == n || c.cloneRate(rate) != x || c.quantExactNumber(n) != y || size != c.bytes || size <= 0 {
		t.Fatal("副本身份或重复计量错误")
	}
	other := *n
	if x == c.cloneRate(big.NewRat(13, 17)) || c.quantExactNumber(&other) == y || c.cloneRate(nil) != nil || c.quantExactNumber(nil) != nil {
		t.Fatal("不同源引用或空指针未隔离")
	}
	x.Add(x, big.NewRat(1, 2))
	y.Numerator = "9"
	if rate.Cmp(big.NewRat(13, 17)) != 0 || n.Numerator != "5" {
		t.Fatal("共享了可变输入")
	}
}

// TestRuleViewIsolation 职责：核对机器和运输检查共用实体时的写入边界。使用：同一冻结定稿创建两类视图，模拟检查报告追加和配送重绑。
// 边界：报告、警告和交付标记由规则独占。特殊工艺和未知策略不得借用原图实体。
func TestRuleViewIsolation(t *testing.T) {
	one, two := &placed{}, &placed{}
	one.output, two.input = two, one
	edge := [2]*placed{one, two}
	evidence := &finalizationEvidence{
		all:             []*placed{one, two},
		mode1Deliveries: &mode1DeliveryPlan{edges: map[[2]*placed]bool{edge: true}},
		logistics:       &LogisticsSummary{Checks: []LogisticsCheck{{RuleID: "before", Status: "passed"}}},
		policy:          &assemblyPolicy{records: recordConnected},
	}
	g := GeometrySnapshot{data: &finalizedGeometry{evidence: evidence, warnings: []string{"base"}}}
	for _, kind := range []RuleKind{RuleMachines, RuleTransportTopology} {
		for _, strategy := range []recordStrategy{recordConnected, recordFly, recordStation, recordFlyBlackbox, recordStationBlackbox} {
			evidence.policy.records = strategy
			e := ruleEnvironment{kind: kind, ctx: t.Context(), geometry: g, cloner: newFinalizationCloner()}
			b := e.entityView()
			if b.all[0] != one || b.all[1] != two || b.logistics == evidence.logistics || b.mode1Deliveries == evidence.mode1Deliveries {
				t.Fatal("实体只读视图或报告所有权错误")
			}
			b.logistics.Checks[0].Status = "failed"
			b.mode1Deliveries.edges[edge] = false
			b.warnings[0] = "changed"
			if evidence.logistics.Checks[0].Status != "passed" || !evidence.mode1Deliveries.edges[edge] || g.data.warnings[0] != "base" {
				t.Fatal("终检写入污染原快照")
			}
			prepared := &LogisticsSummary{Checks: []LogisticsCheck{{RuleID: "owned"}}}
			next := ruleEnvironment{kind: kind, ctx: t.Context(), geometry: g, cloner: newFinalizationCloner(), logistics: &ruleLogisticsState{summary: prepared}}
			if next.entityView().logistics != prepared {
				t.Fatal("没有使用规则已独立复制的报告")
			}
		}
		evidence.policy.packedCollider = true
		e := ruleEnvironment{kind: kind, ctx: t.Context(), geometry: g, cloner: newFinalizationCloner()}
		if e.entityView().all[0] == one || e.entityView().all[0].output != e.entityView().all[1] {
			t.Fatal("专项策略没有完整复制实体和引用")
		}
		evidence.policy.packedCollider = false
	}
	if canInspectFrozenEntities(nil) || canInspectFrozenEntities(&assemblyPolicy{records: recordStrategy(99)}) {
		t.Fatal("未知策略不应共享实体")
	}
}
