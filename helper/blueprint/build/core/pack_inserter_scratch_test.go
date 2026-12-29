package build

// 文件职责：核对失败轮廓的清理和成品建议的副本隔离。使用：运行核心测试及竞态检查。
// 边界：允许内存池丢弃记录，不要求复用同一地址，只要求所有借出的记录干净。

import (
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// TestContourMeasurementIsolation 职责：交错测试成功与半途失败的编号。使用：反复缩短、扩展临时区域。
// 边界：编号失败不公布部分实体，脏索引和长度不匹配直接拒绝。
func TestContourMeasurementIsolation(t *testing.T) {
	for n := 0; n < 64; n++ {
		a := &placed{record: blueprint.Building{ModelIndex: 35, ItemID: 2001, Parameters: []int32{1, 2}}}
		b := &placed{record: blueprint.Building{ModelIndex: 35, ItemID: 2001}, input: a}
		a.output = b
		block := builder{all: []*placed{a, b}}
		if n%3 == 0 {
			b.input = &placed{}
		}
		tmp := measureContour(len(block.all))
		if len(tmp.indices) != 0 || !reflect.DeepEqual(tmp.records, make([]blueprint.Building, 2)) {
			t.Fatal("残留上一轮实体或引用")
		}
		if _, _, err := block.numberedRecordsInto(tmp.records[:1], tmp.indices); err == nil {
			t.Fatal("接受了长度不匹配的存储")
		}
		v, m, err := block.numberedRecordsInto(tmp.records, tmp.indices)
		if n%3 == 0 {
			if err == nil || v != nil || m != nil || tmp.records[0].Parameters == nil {
				t.Fatal("局部失败不得发布半份结果")
			}
		} else if err != nil || v[0].OutputObjIdx != 1 || v[1].InputObjIdx != 0 || m[b] != 1 {
			t.Fatal("局部编号或引用不匹配")
		}
		if _, _, err = block.numberedRecordsInto(tmp.records, tmp.indices); err == nil {
			t.Fatal("接受了上一轮的索引")
		}
		tmp.release()
		measureContour(n % 5).release()
	}
}

// TestSupplySummarySnapshot 职责：验证成品均分说明与原口各自冻结。使用：修改消费者持有的副本。
// 边界：原图字段不能随副本改写，空说明不转成新的外供约束。
func TestSupplySummarySnapshot(t *testing.T) {
	v := LogisticsSummary{InputShares: []InputShare{{ItemID: 1001, PortCount: 2, RatePerMinuteExact: quant.ExactNumber{Numerator: "1", Denominator: "3"}}}, ExternalPorts: []BoundaryPort{{ItemID: 1001}}}
	c := newFinalizationCloner().buildLogisticsSummary(v)
	c.InputShares[0].RatePerMinuteExact.Numerator = "9"
	c.ExternalPorts[0].ItemID = 0
	if v.InputShares[0].RatePerMinuteExact.Numerator != "1" || v.ExternalPorts[0].ItemID != 1001 || newFinalizationCloner().buildLogisticsSummary(LogisticsSummary{}).InputShares != nil {
		t.Fatal("副本影响原接线或空结果")
	}
}
