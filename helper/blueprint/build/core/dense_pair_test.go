package build

// 文件职责：复现双排星际塔单元的地面原料回弯与过滤支路争用。
// 使用：局部机排回归测试；边界：原始量化输入的全厂路由另行回放。

import (
	"context"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestInterstellarPairedFilteredOutlet 职责：验证过滤口跨过原料回弯并维持各路物料；使用：星际塔多去向出货回归；边界：单去向沿用原直出带。
func TestInterstellarPairedFilteredOutlet(t *testing.T) {
	for _, tt := range []struct {
		name   string
		routes int
	}{{"direct", 1}, {"filtered", 2}} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), denseCollisionKey{}, true)
			power := false
			b := &builder{generationCtx: ctx, denseSpatial: true, policy: &assemblyPolicy{mode: 4, density: densityDense},
				setting: Setting{BeltLv: 3, InserterLv: 4, NeedPower: &power}, models: map[int]int16{2003: 37, 2014: 483, 2302: 62}}
			raw := b.byPath([]vector{{-2, -1, 0}, {-2, 0, 0}, {-2, 1, 0}, {-2, 2, 0}})
			product := b.straight(0, 0, 4, 2)
			reverse(product)
			machine := b.make(2302, 2, -2, 0)
			shipper := b.make(2014, 2, -1, 0)
			shipper.input, shipper.output = machine, product[2]
			l := &line{densePaired: true, all: b.all, inputs: [][]*placed{raw}, output: product,
				outputs: [][]*placed{product}, machines: []*placed{machine}, recipe: quant.Recipe{Items: []int{1001}, Results: []int{1101}}}
			row := &transportRow{line: l, recipe: l.recipe, inputs: map[int]*placed{1001: raw[0]}}
			for i := 0; i < tt.routes; i++ {
				row.outputs = append(row.outputs, &transportRoute{edge: quant.FlowEdge{ItemID: 1101}, from: row, rate: 240})
			}
			if err := b.attachFilteredOutputs(row); err != nil {
				t.Fatal(err)
			}
			for i := 1; i < len(raw); i++ {
				if raw[i-1].output != raw[i] {
					t.Fatal("原料回弯断开")
				}
			}
			records, _, _, err := b.records()
			if err != nil {
				t.Fatal(err)
			}
			if err := newPlanarRuleEncoding().validateDenseBeltNodes(ctx, records); err != nil {
				t.Fatal(err)
			}
			first := row.outputs[0]
			if tt.routes == 1 {
				if first.start != product[0] || len(first.filters) != 0 {
					t.Fatal("单去向丢失原出货端")
				}
				return
			}
			if len(first.filters) != 1 || first.filters[0].record.FilterID != 1101 || first.filters[0].output != first.path[0] || first.start.a.x >= raw[0].a.x || first.start.a.z != 0 {
				t.Fatal("铁块过滤支路未从回弯外侧的地面独立出货")
			}
			if err := b.validateOutputTrunkContinuation(row.outputs[1]); err != nil {
				t.Fatal(err)
			}
		})
	}
}
