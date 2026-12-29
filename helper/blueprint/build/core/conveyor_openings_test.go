package build

// 文件职责：核对多路外供的入口保护范围。使用：仅触发短段预留，不直接生成运输设施。边界：路由完整性由端到端用例验证。
import "testing"

// TestRepeatedDeliveryEntries 职责：验证计数按实物排而非流量边。使用：分流端、外供和厂内转递。边界：单排和少量原料不参与预留。
func TestRepeatedDeliveryEntries(t *testing.T) {
	one := &transportRow{inputs: map[int]*placed{1: {}, 2: {}, 3: {}, 4: {}}}
	two := &transportRow{inputs: map[int]*placed{1: {}, 2: {}, 3: {}}}
	routes := []*transportRoute{{to: one}, {to: one}, {to: two}}
	if repeatedDeliveryEntries(routes) {
		t.Fatal("同一排有多个物料端口，不是多排竞争")
	}
	two.inputs[4] = &placed{}
	if !repeatedDeliveryEntries(routes) {
		t.Fatal("第二排已需四个外供入口")
	}
	routes[2].from = one
	if repeatedDeliveryEntries(routes) {
		t.Fatal("厂内转递不是额外厂外送料排")
	}
}
