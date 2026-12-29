package build

// 文件职责：复核配送闭合块在几何草稿、终检和局部重建之间的证据身份。
// 使用：以真实配送箱和取放端点组成最小关联图。边界：独立检查合法回收、跨块误连和冻结后更改，不以蓝图外观替代实体证据。

import (
	"testing"
	"unsafe"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// TestFrozenFlyBlocks 职责：验证配送闭合块能到达剩余边终检。使用：从同一份不可变证据分别构造只读视图、可写副本及二次冻结。边界：缺失锚点、跨块或不同物品优先级不能借复制过程通过。
func TestFrozenFlyBlocks(t *testing.T) {
	anchor, box, delivery := &placed{}, &placed{a: vector{y: 5}}, &placed{}
	anchor.record.ItemID, box.record.ItemID, delivery.record.ItemID = 2101, 2101, 2107
	first, second := &placed{}, &placed{}
	first.record.ItemID, second.record.ItemID = 2001, 2001
	input := &flyTransportEndpoint{owner: 1, item: 1114, box: anchor, link: first, input: true}
	output := &flyTransportEndpoint{owner: 1, item: 1114, box: box, link: second, delivery: delivery, flowEdgeID: "recovery", leftoverAnchor: anchor, leftoverAnchorMatched: true, belts: []*placed{first, second}}
	route := &transportRoute{edge: quant.FlowEdge{FlowKind: "leftover", ID: "recovery", ItemID: 1114}, rate: exact.Int(30), boundary: delivery}
	source := &builder{denseSpatial: true, all: []*placed{anchor, first, second, box, delivery}, flyEndpoints: []*flyTransportEndpoint{input, output}, transportRoutes: []*transportRoute{route}, policy: &assemblyPolicy{mode: 2, records: recordFly}}
	empty := newFinalizationCloner()
	_ = captureFinalizationEvidence(source, empty)
	source.flyLayoutBlocks = []surfaceBlockRange{{begin: 0, end: len(source.all)}}
	c := newFinalizationCloner()
	evidence := captureFinalizationEvidence(source, c)
	if c.bytes-empty.bytes < int64(unsafe.Sizeof(surfaceBlockRange{})) {
		t.Fatal("闭合块未计入冻结图预算")
	}
	source.flyLayoutBlocks[0].begin = 2
	inspect := func(view *builder, valid bool) {
		t.Helper()
		check, _, err := view.flyLeftoverBoundaryCheck(2, view.transportRoutes)
		if valid && (err != nil || check == nil || check.Status != "passed") || !valid && err == nil {
			t.Fatalf("核验期望 %v，得到 %+v %v", valid, check, err)
		}
	}
	freeze := func(facts *finalizationEvidence, valid bool) GeometrySnapshot {
		t.Helper()
		draft := &geometryDraftData{assembly: AssemblySnapshot{data: &assemblySnapshotData{evidence: facts}}, bytes: c.retainedBytes(0)}
		g, err := freezeFinalGeometry(t.Context(), draft, blueprint.Document{})
		if err != nil {
			t.Fatal(err)
		}
		if g.EstimatedBytes() < draft.bytes {
			t.Fatal("定稿没有计入关联证据")
		}
		env := ruleEnvironment{ctx: t.Context(), kind: RuleLeftovers, geometry: g, cloner: newFinalizationCloner()}
		inspect(env.entityView(), valid)
		return g
	}
	inspect(source, false)
	frozen := freeze(evidence, true)
	other := freeze(captureFinalizationEvidence(source, newFinalizationCloner()), false)
	// 文档相同也要独立检查闭合关系。规则证明的候选身份不能随着文档指纹复用。
	if frozen.Fingerprint() != other.Fingerprint() || frozen.data.proofIdentity == nil || frozen.data.proofIdentity == other.data.proofIdentity {
		t.Fatal("独立定稿的证明身份被混用")
	}
	copy := evidence.validationView(newFinalizationCloner())
	inspect(copy, true)
	copy.flyLayoutBlocks[0].begin = 2
	inspect(copy, false)
	copy.flyLayoutBlocks[0].begin = 0
	copy.flyEndpoints[1].leftoverAnchorMatched = false
	inspect(copy, false)
	copy.flyEndpoints[1].leftoverAnchor = nil
	inspect(copy, false)
	freeze(evidence, true)
	freeze(captureFinalizationEvidence(evidence.cloneSource(), newFinalizationCloner()), true)
}
