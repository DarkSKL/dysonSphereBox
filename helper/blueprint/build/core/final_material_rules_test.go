package build

// 文件职责：验证索引化的最终物料核验仍拒绝断链、错误过滤、歧义槽和毛流超载。
// 使用：go test ./helper/blueprint/build/core -run TestFinalMaterialRules -v。
// 边界：构造可追溯的小型实体图隔离校验，不运行布局搜索。

import (
	"errors"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// TestFinalMaterialRules 职责：逐项改变真实实体关系或带容量；使用：物料检查回归；边界：先验收同图基准，再验证对应硬失败。
func TestFinalMaterialRules(t *testing.T) {
	check := func(t *testing.T, err error, code string) {
		t.Helper()
		var failure *blueprint.Error
		if !errors.As(err, &failure) || failure.Code != code {
			t.Fatalf("预期 %s，得到 %v", code, err)
		}
	}
	t.Run("spray", func(t *testing.T) {
		first := &placed{record: blueprint.Building{ItemID: 2001}, a: vector{x: -0.0000001, z: 1}}
		second := &placed{record: blueprint.Building{ItemID: 2001}, a: vector{x: 2, z: 1}}
		arm := &placed{record: blueprint.Building{ItemID: 2011, FilterID: 1141}, input: first, output: second}
		c1 := &placed{record: blueprint.Building{ItemID: 2313, Yaw: 90}, a: vector{x: 1}}
		c2 := &placed{record: blueprint.Building{ItemID: 2313, Yaw: 90}, a: vector{x: 3}}
		line := &line{info: quant.Production{IncreaseLv: 1, IncreasePoints: 1}, coaters: []*placed{c1, c2}, coaterInput: first}
		entities := []*placed{first, second, arm, c1, c2}
		verify := func() error { return validateFinalLineCoaters(line, entities, finalMachineMaterialGraph(entities)) }
		if err := verify(); err != nil {
			t.Fatal(err)
		}
		arm.record.FilterID++
		check(t, verify(), "GEN_E_SPRAY_ORDER")
		arm.record.FilterID--
		arm.output = nil
		check(t, verify(), "GEN_E_SPRAY_ORDER")
		arm.output = second
		alias := *first
		entities = append(entities, &alias)
		check(t, verify(), "GEN_E_SPRAY_ORDER")
	})
	t.Run("shared_raw_belt", func(t *testing.T) {
		p := quant.Production{MachineCount: 1, Capacity: &quant.ProductionCapacity{
			Basis:           quant.ProductionCapacityBasisConfiguredFullLoad,
			CyclesPerMinute: 50,
			GrossInputs:     []quant.ItemRate{{ItemID: 1001, RatePerMinute: 50}},
		}}
		recipe := quant.Recipe{Items: []int{1001}, ItemCounts: []float64{1}}
		rows := []*transportRow{{count: 1, info: p, recipe: recipe, line: &line{}}, {count: 1, info: p, recipe: recipe, line: &line{}}}
		first := &placed{record: blueprint.Building{ItemID: 2001, OutputToSlot: 1}}
		second := &placed{record: blueprint.Building{ItemID: 2001}}
		first.output = second
		group := &denseMaterialNetwork{item: 1001, rows: rows, planned: []float64{1, 1}, configured: []float64{50, 50},
			entries: []*placed{first, second}, exits: []*placed{first, second}, tracks: [][]*placed{{first}, {second}},
			joins: []*transportRoute{{path: []*placed{first, second}}}, supplyHead: first}
		edge := quant.FlowEdge{ItemID: 1001, FlowKind: "external-input"}
		routes := []*transportRoute{{edge: edge, to: rows[0], end: first, rate: 1, path: []*placed{first}},
			{edge: edge, to: rows[1], end: second, rate: 1, path: []*placed{first, second}}}
		source := &transportRoute{edge: edge, rate: 2, path: []*placed{first}}
		b := &builder{all: []*placed{first, second}, logistics: &LogisticsSummary{BeltCapacityPerMinute: 120}, transportRoutes: routes,
			denseMaterialNetworks: &denseMaterialNetworkPlan{canonical: routes, committed: true, groups: []*denseMaterialNetwork{group},
				bindings: map[*transportRoute]denseMaterialNetworkBinding{routes[0]: {group: group}, routes[1]: {group: group, target: 1}},
				members:  map[*transportRoute][]*transportRoute{source: routes}}}
		if err := b.validateDenseMaterialNetworks(); err != nil {
			t.Fatal(err)
		}
		b.logistics.BeltCapacityPerMinute = 75
		check(t, b.validateDenseMaterialNetworks(), "GEN_E_PORT_CAPACITY")
		b.logistics.BeltCapacityPerMinute = 120
		b.all = append(b.all, &placed{record: blueprint.Building{ItemID: 2001}, output: second})
		check(t, b.validateDenseMaterialNetworks(), "GEN_E_CONNECTIVITY")
	})
}
