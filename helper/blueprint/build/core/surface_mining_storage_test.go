package build

// 文件职责：验证只有直接相连的采集带能送入独立仓储槽，普通产线仍按原供给规则校验。

import (
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestMiningStoragePort 逐项破坏原型、带路、物流模式与容量，确认入库例外不掩盖错误的站口。
func TestMiningStoragePort(t *testing.T) {
	records := []blueprint.Building{
		{Index: 0, ItemID: 2301, InputObjIdx: -1, OutputObjIdx: -1},
		{Index: 1, ItemID: 2104, InputObjIdx: -1, OutputObjIdx: -1, Parameters: make([]int32, 2048)},
		{Index: 2, ItemID: 2001, InputObjIdx: 0, OutputObjIdx: 3},
		{Index: 3, ItemID: 2001, InputObjIdx: -1, OutputObjIdx: 1, OutputToSlot: 4, Parameters: []int32{1001, 0}},
	}
	slots := records[1].Parameters
	slots[0], slots[3], slots[192+4*4] = 1001, 10000, 2
	if err := validateStationPorts(t.Context(), records, 0); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		name   string
		field  *int32
		change int32
	}{
		{"带路中断", &records[2].OutputObjIdx, -1}, {"空容量", &slots[3], 0}, {"远程需求", &slots[2], 2}, {"本地需求", &slots[1], 2}, {"错物品", &slots[0], 1002},
	} {
		old := *bad.field
		*bad.field = bad.change
		if err := validateStationPorts(t.Context(), records, 0); err == nil {
			t.Errorf("接受了%s", bad.name)
		}
		*bad.field = old
	}
	records[0].ItemID = 2302
	if err := validateStationPorts(t.Context(), records, 0); err == nil {
		t.Fatal("制造带不能冒充额外矿路")
	}
	slots[1] = 1
	if err := validateStationPorts(t.Context(), records, 0); err != nil {
		t.Fatalf("正常供给被拦截：%v", err)
	}
}
