package factory

// 文件职责：核验蓝图理论反算 Inspect 以精确有理数产出无损 Exact 字段。
// 使用：由 go test ./helper/factory 运行；边界：使用内存编码的最小合法单机蓝图，不依赖磁盘文件。

import (
	"testing"

	"DysonSphereBox/helper/blueprint"
	contract "DysonSphereBox/helper/factory/contract"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// TestInspectExactRates 职责：核验电弧熔炉与制造台 Mk.I 理论反算输出无损精确有理数（如制造台 Mk.I 0.75 倍速下的 45/min）。
func TestInspectExactRates(t *testing.T) {
	doc := blueprint.Document{
		EnvelopeVersion:  1,
		BinaryVersion:    1,
		CursorOffset:     blueprint.PointInt{X: 0, Y: 0},
		CursorTargetArea: 0,
		DragBoxSize:      blueprint.PointInt{X: 1, Y: 1},
		PrimaryAreaIndex: 0,
		Areas: []blueprint.Area{
			{Index: 0, ParentIndex: -1, TropicAnchor: 0, AreaSegments: 200, AnchorLocalOffsetX: 0, AnchorLocalOffsetY: 0, Width: 10, Height: 10},
		},
		Buildings: []blueprint.Building{
			// 制造台 Mk.I (2303, speed=0.75) 制作齿轮 (recipe 5, 1 铁块 -> 1 齿轮, timeSpend=60) => 45/min。
			{RecordLayout: "v2", Index: 0, AreaIndex: 0, ItemID: 2303, ModelIndex: 65, RecipeID: 5, InputObjIdx: -1, OutputObjIdx: -1},
		},
	}
	encoded, err := blueprint.Encode(doc, 1)
	if err != nil {
		t.Fatalf("blueprint.Encode: %v", err)
	}
	insp, err := Inspect(contract.InspectRequest{Blueprint: encoded.Blueprint, Dataset: "Vanilla"})
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if len(insp.Machines) != 1 || len(insp.Outputs) != 1 || insp.Outputs[0].Exact == nil {
		t.Fatalf("unexpected inspection result: %+v", insp)
	}
	got, err := quant.ParseExactNumberWithFloat(insp.Outputs[0].Exact, insp.Outputs[0].RatePerMinute)
	if err != nil || !exact.Equal(got, exact.Int(45)) {
		t.Fatalf("Inspect gear rate = %v (err=%v), want 45/1", got, err)
	}
}
