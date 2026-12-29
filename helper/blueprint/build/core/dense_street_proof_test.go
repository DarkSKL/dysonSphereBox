package build

// 文件职责：复核街道路由提交时的只读索引、供剂校验和断路错误。
// 使用：同一批次依次提交不含喷涂与缺失供剂的行。边界：未登记的实体或失效带端不可凭共享索引通过。

import (
	"errors"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// TestDenseStreetProofScope 职责：确保无喷涂时不构造全厂供剂证明，有喷涂时仍检查缺失供剂。
// 使用：两个成品带节点、一个缺失节点和一条独立街道。边界：缺失节点即使与现有节点同型也必须拒绝，首次失败保留原错误。
func TestDenseStreetProofScope(t *testing.T) {
	belt := blueprint.Building{ItemID: 2001, ModelIndex: 35}
	a, d, missing := &placed{record: belt}, &placed{record: belt}, &placed{record: belt}
	machine := &placed{record: blueprint.Building{ItemID: 2303}}
	coater := &placed{record: blueprint.Building{ItemID: 2313}}
	a.output = d
	d.output = missing
	b := builder{all: []*placed{a, d, machine, coater}}
	makeAssembly := func(c ...*placed) *denseStreetAssembly {
		l := &line{machines: []*placed{machine}, all: []*placed{machine}, info: productionLine{facts: &quant.ProductionFacts{}}, coaters: c}
		return &denseStreetAssembly{street: &denseStreet{groups: []*line{l}}, links: []*denseStreetAccessoryLink{{start: a, end: d, path: []*placed{a, d}}}}
	}
	var proof denseStreetProof
	first := makeAssembly()
	if err := b.commitDenseStreetAccessories(&proof, first); err != nil || !first.committed || proof.graph != nil || proof.belts != nil {
		t.Fatalf("普通行不应登记供剂图 %v", err)
	}
	var failure *blueprint.Error
	if err := b.commitDenseStreetAccessories(&proof, first); !errors.As(err, &failure) || failure.Code != "GEN_E_DENSITY_PORT" {
		t.Fatalf("重复提交 %v", err)
	}
	broken := makeAssembly(coater)
	broken.links[0] = &denseStreetAccessoryLink{start: d, end: missing, path: []*placed{d, missing}}
	if err := b.commitDenseStreetAccessories(&proof, broken); !errors.As(err, &failure) || failure.Code != "GEN_E_CONNECTIVITY" || proof.graph != nil {
		t.Fatalf("断路错误顺序变化 %v", err)
	}
	sprayed := makeAssembly(coater)
	if err := b.commitDenseStreetAccessories(&proof, sprayed); !errors.As(err, &failure) || failure.Code != "GEN_E_SPRAY_ORDER" || sprayed.committed {
		t.Fatalf("缺少供剂入口 %v", err)
	}
	if len(proof.graph[a]) != 1 || proof.graph[a][0].target != d || len(proof.graph[d]) != 0 || proof.belts == nil {
		t.Fatal("供剂图未按存活实物构建")
	}
}
